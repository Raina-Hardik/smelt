//go:build integration

package cmd

import (
	"context"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/Raina-Hardik/smelt/internal/worker"
	"github.com/spf13/cobra"
)

// multiLang writes a clip with jpn, eng and untagged audio plus eng and fre subtitles.
func multiLang(t *testing.T, name string, video ...string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	args := []string{"-v", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=s=320x240:d=2",
		"-f", "lavfi", "-i", "sine=d=2",
		"-f", "srt", "-i", "pipe:0",
		"-map", "0:v", "-map", "1:a", "-map", "1:a", "-map", "1:a", "-map", "2:s", "-map", "2:s",
		"-metadata:s:a:0", "language=jpn", "-metadata:s:a:1", "language=eng",
		"-metadata:s:s:0", "language=eng", "-metadata:s:s:1", "language=fre",
		"-c:a", "aac", "-c:s", "srt"}
	args = append(append(args, video...), path)
	c := exec.Command("ffmpeg", args...)
	c.Stdin = strings.NewReader("1\n00:00:00,000 --> 00:00:01,000\nhi\n")
	if out, err := c.CombinedOutput(); err != nil {
		t.Skipf("cannot generate test media: %v: %s", err, out)
	}
	return path
}

func TestMatchConditionsIntegration(t *testing.T) {
	sdr := multiLang(t, "sdr.mkv", "-c:v", "libx264")
	hdr := multiLang(t, "hdr.mkv", "-c:v", "libx265", "-pix_fmt", "yuv420p10le", "-x265-params",
		"log-level=error:colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc")

	match := func(path string, args ...string) bool {
		t.Helper()
		fresh := &cobra.Command{}
		registerMatchFlags(fresh)
		fresh.SetContext(t.Context())
		if err := fresh.ParseFlags(args); err != nil {
			t.Fatal(err)
		}
		attrs, err := ffmpeg.ProbeAttrs(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		ok, err := evalMatch(fresh, attrs, "mkv")
		if ok && err == nil {
			ok, err = evalFileMatch(fresh, path)
		}
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	for _, tc := range []struct {
		path string
		args []string
		want bool
	}{
		{sdr, []string{"--hdr-eq", "sdr", "--depth-eq", "8"}, true},
		{sdr, []string{"--hdr-ne", "sdr"}, false},
		{hdr, []string{"--hdr-eq", "hdr10", "--depth-gt", "8"}, true},
		{hdr, []string{"--depth-lt", "10"}, false},
		{sdr, []string{"--audio-lang-eq", "ja", "--sub-lang-eq", "fra"}, true},
		{sdr, []string{"--audio-lang-ne", "eng"}, false},
		{sdr, []string{"--audio-lang-ne", "fre"}, true},
		{sdr, []string{"--size-gt", "1KB", "--size-lt", "1GB"}, true},
		{sdr, []string{"--size-gt", "1GB"}, false},
	} {
		if got := match(tc.path, tc.args...); got != tc.want {
			t.Errorf("%s %v = %v, want %v", filepath.Base(tc.path), tc.args, got, tc.want)
		}
	}
}

func TestTrackSelectionIntegration(t *testing.T) {
	src := multiLang(t, "a.mkv", "-c:v", "libx264")
	for _, tc := range []struct {
		name        string
		audio, subs []string
		want        ffmpeg.Tracks
	}{
		{"english only", []string{"en"}, []string{"en"}, ffmpeg.Tracks{Audio: []string{"eng", ""}, Subs: []string{"eng"}}},
		{"no audio match keeps all", []string{"kor"}, nil, ffmpeg.Tracks{Audio: []string{"jpn", "eng", ""}, Subs: []string{"eng", "fra"}}},
		{"no subtitle match drops all", nil, []string{"kor"}, ffmpeg.Tracks{Audio: []string{"jpn", "eng", ""}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Defaults()
			cfg.Codec, cfg.CRF, cfg.Preset, cfg.HWAccel = "h264", 30, "ultrafast", "none"
			cfg.OutputDir = t.TempDir()
			cfg.AudioLangs, cfg.SubLangs = tc.audio, tc.subs
			f := scanner.MediaFile{Path: src, RelPath: "a.mkv", Ext: ".mkv"}
			if err := worker.New(cfg, nil).Run(context.Background(), []scanner.MediaFile{f}); err != nil {
				t.Fatal(err)
			}
			got, err := ffmpeg.ProbeTracks(t.Context(), filepath.Join(cfg.OutputDir, "a.mkv"))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(*got, tc.want) {
				t.Errorf("tracks = %+v, want %+v", *got, tc.want)
			}
		})
	}
}
