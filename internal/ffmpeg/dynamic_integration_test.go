//go:build integration

package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// RequireHDRTools makes a missing dovi_tool, hdr10plus_tool or mkvmerge fail
// the re-insertion tests instead of skipping them; CI sets it where it
// installs them.
func requireHDRTools(t *testing.T) {
	t.Helper()
	if missing := MissingTools([]string{"dovi_tool", "hdr10plus_tool", "mkvmerge"}); len(missing) > 0 {
		if os.Getenv("SMELT_REQUIRE_HDR_TOOLS") != "" {
			t.Fatalf("missing %v", missing)
		}
		t.Skipf("missing %v", missing)
	}
}

var dynamicFixtures = map[string]DynamicHDR{
	"dv-p81.mkv":       {DolbyVision: true, DVProfile: 8},
	"dv-rpu-only.mkv":  {DolbyVision: true},
	"hdr10plus.mkv":    {HDR10Plus: true},
	"dv-hdr10plus.mkv": {DolbyVision: true, DVProfile: 8, HDR10Plus: true},
}

func TestProbeDynamicHDRFixtures(t *testing.T) {
	for name, want := range dynamicFixtures {
		got, err := ProbeDynamicHDR(context.Background(), filepath.Join("testdata", name))
		want.Codec, want.Height = "hevc", 180
		if err != nil || got != want {
			t.Errorf("ProbeDynamicHDR(%s) = %+v, %v; want %+v", name, got, err, want)
		}
	}
}

// TestReinject re-encodes each fixture with B-frames, as a real encode has,
// and puts its metadata back into mkv and mp4 outputs.
func TestReinject(t *testing.T) {
	requireHDRTools(t)
	for name := range dynamicFixtures {
		for _, ext := range []string{".mkv", ".mp4"} {
			t.Run(name+ext, func(t *testing.T) {
				src := filepath.Join("testdata", name)
				encoded := filepath.Join(t.TempDir(), "a.transcoded"+ext)
				enc := exec.Command("ffmpeg", "-v", "error", "-i", src, "-map", "0", "-c:v", "libx265",
					"-preset", "ultrafast", "-x265-params", "log-level=error:bframes=3", "-c:a", "copy", encoded)
				if out, err := enc.CombinedOutput(); err != nil {
					t.Fatalf("encode: %v\n%s", err, out)
				}
				if d, _ := ProbeDynamicHDR(context.Background(), encoded); d.Any() {
					t.Fatalf("the plain encode kept %s; the test proves nothing", d.Kinds())
				}

				d, err := ProbeDynamicHDR(context.Background(), src)
				if err != nil {
					t.Fatal(err)
				}
				if err := Reinject(context.Background(), src, encoded, d); err != nil {
					t.Fatal(err)
				}
				got, err := ProbeDynamicHDR(context.Background(), encoded)
				if err != nil {
					t.Fatal(err)
				}
				if got.DolbyVision != d.DolbyVision || got.HDR10Plus != d.HDR10Plus || d.DolbyVision && got.DVProfile != 8 {
					t.Errorf("after Reinject: %+v, want the source's %+v with a profile 8 record", got, d)
				}
				if m, _ := probe(context.Background(), encoded); len(m.Streams) != 2 {
					t.Errorf("result has %d streams, want video and audio", len(m.Streams))
				}
				if entries, _ := os.ReadDir(filepath.Dir(encoded)); len(entries) != 1 {
					t.Errorf("left %d entries in the directory, want only the result", len(entries))
				}
			})
		}
	}
}

func TestReinjectRefusesAFrameMismatch(t *testing.T) {
	requireHDRTools(t)
	src := filepath.Join("testdata", "hdr10plus.mkv")
	encoded := filepath.Join(t.TempDir(), "a.transcoded.mkv")
	enc := exec.Command("ffmpeg", "-v", "error", "-i", src, "-c:v", "libx265", "-preset", "ultrafast",
		"-x265-params", "log-level=error", "-r", "12", encoded)
	if out, err := enc.CombinedOutput(); err != nil {
		t.Fatalf("encode: %v\n%s", err, out)
	}
	before, _ := os.ReadFile(encoded)
	err := Reinject(context.Background(), src, encoded, DynamicHDR{HDR10Plus: true})
	if err == nil {
		t.Fatal("Reinject accepted an encode with half the frames")
	}
	if after, _ := os.ReadFile(encoded); string(after) != string(before) {
		t.Error("the encode was changed although re-insertion failed")
	}
}
