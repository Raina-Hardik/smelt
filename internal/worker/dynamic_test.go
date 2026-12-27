package worker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
)

func stubDynamicHDR(t *testing.T, d ffmpeg.DynamicHDR, tools ...string) {
	t.Helper()
	orig, origReinject := probeDynamicHDR, reinject
	t.Cleanup(func() { probeDynamicHDR, reinject = orig, origReinject })
	probeDynamicHDR = func(context.Context, string) (ffmpeg.DynamicHDR, error) { return d, nil }
	bin := t.TempDir()
	for _, name := range tools {
		if runtime.GOOS == "windows" {
			name += ".exe" // LookPath only finds files with an executable extension there
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
}

var allTools = []string{"dovi_tool", "hdr10plus_tool", "mkvmerge"}

func TestBlockReason(t *testing.T) {
	dv := ffmpeg.DynamicHDR{DolbyVision: true, DVProfile: 8, Codec: "hevc", Height: 2160}
	plus := ffmpeg.DynamicHDR{HDR10Plus: true, Codec: "hevc", Height: 2160}
	f := scanner.MediaFile{Path: "/m/a.mkv", RelPath: "a.mkv"}
	for _, c := range []struct {
		name  string
		d     ffmpeg.DynamicHDR
		cfg   config.Config
		tools []string
		want  string // substring of the reason; "" = not blocked
	}{
		{"plain file", ffmpeg.DynamicHDR{Codec: "hevc"}, config.Config{Codec: "h265"}, nil, ""},
		{"dv blocked by default", dv, config.Config{Codec: "h265"}, nil, "--keep-dynamic-hdr"},
		{"dv allowed to lose", dv, config.Config{Codec: "h265", AllowHDRLoss: true}, nil, ""},
		{"hdr10+ not blocked by default", plus, config.Config{Codec: "h265"}, nil, ""},
		{"dv copied into mkv", dv, config.Config{Codec: "copy"}, nil, ""},
		{"dv kept", dv, config.Config{Codec: "h265", KeepDynamicHDR: true}, allTools, ""},
		{"hdr10+ kept", plus, config.Config{Codec: "h265", KeepDynamicHDR: true}, []string{"hdr10plus_tool", "mkvmerge"}, ""},
		{"tool missing", plus, config.Config{Codec: "h265", KeepDynamicHDR: true}, []string{"dovi_tool"}, "needs hdr10plus_tool, mkvmerge on $PATH"},
		{"tool missing but loss allowed", plus, config.Config{Codec: "h265", KeepDynamicHDR: true, AllowHDRLoss: true}, nil, ""},
		{"profile 5", ffmpeg.DynamicHDR{DolbyVision: true, DVProfile: 5, Codec: "hevc"}, config.Config{Codec: "h265", KeepDynamicHDR: true}, allTools, "profile 5"},
		{"av1 source", ffmpeg.DynamicHDR{HDR10Plus: true, Codec: "av1"}, config.Config{Codec: "h265", KeepDynamicHDR: true}, allTools, "av1 source"},
		{"dv downscaled", dv, config.Config{Codec: "h265", KeepDynamicHDR: true, MaxHeight: 1080}, allTools, "--max-height"},
		{"hdr10+ downscaled", plus, config.Config{Codec: "h265", KeepDynamicHDR: true, MaxHeight: 1080}, allTools, ""},
		{"webm output", plus, config.Config{Codec: "h265", KeepDynamicHDR: true, Container: "webm"}, allTools, "webm file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			stubDynamicHDR(t, c.d, c.tools...)
			c.cfg.Suffix = ".smelt"
			got := BlockReason(context.Background(), f, &c.cfg)
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("BlockReason = %q, want %q", got, c.want)
			}
		})
	}
}

func TestTranscodeReinjectsDynamicHDR(t *testing.T) {
	hwDecodeStubs(t)
	stubDynamicHDR(t, ffmpeg.DynamicHDR{DolbyVision: true, DVProfile: 8, Codec: "hevc"}, allTools...)
	var gotSrc, gotEncoded string
	reinject = func(ctx context.Context, src, encoded string, d ffmpeg.DynamicHDR) error {
		gotSrc, gotEncoded = src, encoded
		return nil
	}
	if _, err := transcodeFile(t, &config.Config{Workers: 1, HWDecode: "auto", Codec: "h265", KeepDynamicHDR: true}, func(int, ffmpeg.EncodeSpec) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if filepath.Base(gotSrc) != "in.mkv" || filepath.Base(gotEncoded) != "in.transcoded.mkv" {
		t.Errorf("reinject(%q, %q), want the source and the transient encode", gotSrc, gotEncoded)
	}
}

func TestTranscodeFailsWhenReinjectFails(t *testing.T) {
	hwDecodeStubs(t)
	stubDynamicHDR(t, ffmpeg.DynamicHDR{HDR10Plus: true, Codec: "hevc"}, allTools...)
	reinject = func(context.Context, string, string, ffmpeg.DynamicHDR) error { return errors.New("frames differ") }
	cfg := &config.Config{Workers: 1, HWDecode: "auto", Codec: "h265", KeepDynamicHDR: true}
	_, err := transcodeFile(t, cfg, func(int, ffmpeg.EncodeSpec) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "keep HDR10+ metadata: frames differ") {
		t.Fatalf("err = %v, want the re-insertion failure", err)
	}
	entries, _ := os.ReadDir(cfg.Src)
	if len(entries) != 1 {
		t.Errorf("left %d files behind, want only the source", len(entries))
	}
}

func TestTranscodeSkipsReinjectWithoutTheFlag(t *testing.T) {
	hwDecodeStubs(t)
	stubDynamicHDR(t, ffmpeg.DynamicHDR{HDR10Plus: true, Codec: "hevc"}, allTools...)
	reinject = func(context.Context, string, string, ffmpeg.DynamicHDR) error {
		t.Error("reinject ran without --keep-dynamic-hdr")
		return nil
	}
	if _, err := transcodeFile(t, &config.Config{Workers: 1, HWDecode: "auto", Codec: "h265"}, func(int, ffmpeg.EncodeSpec) error { return nil }); err != nil {
		t.Fatal(err)
	}
}
