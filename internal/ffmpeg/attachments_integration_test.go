//go:build integration

package ffmpeg

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmbeddedFontsSurvive(t *testing.T) {
	dir := t.TempDir()
	font := filepath.Join(dir, "a.ttf")
	if err := os.WriteFile(font, []byte("not really a font"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "src.mkv")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x240:r=24:d=24",
		"-c:v", "libx264", "-preset", "ultrafast", "-g", "24",
		"-attach", font, "-metadata:s:t", "mimetype=application/x-truetype-font", src).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	base := EncodeSpec{Codec: "h265", CRF: 35, Preset: "ultrafast"}
	for _, tc := range []struct {
		name, ext, subs string
		chunk           time.Duration
		want            int
	}{
		{"single pass", "mkv", "", 0, 1},
		{"chunked", "mkv", "", 10 * time.Second, 1},
		{"subtitles dropped", "mkv", "drop", 0, 0},
		{"mp4 cannot hold them", "mp4", "", 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spec := base
			spec.Container, spec.SubtitleMode, spec.ChunkDuration = tc.ext, tc.subs, tc.chunk
			dst := filepath.Join(t.TempDir(), "out."+tc.ext)
			if err := Run(t.Context(), src, dst, spec, nil); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "t", "-show_entries", "stream=index", "-of", "csv=p=0", dst).Output()
			if err != nil {
				t.Fatal(err)
			}
			if got := len(strings.Fields(string(out))); got != tc.want {
				t.Errorf("%d attachments, want %d", got, tc.want)
			}
		})
	}
}
