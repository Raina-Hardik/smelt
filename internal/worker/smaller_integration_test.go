//go:build integration

package worker

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/config"
	"github.com/Raina-Hardik/smelt/internal/db"
	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
	"github.com/Raina-Hardik/smelt/internal/scanner"
)

func libraryClip(t *testing.T, args ...string) (dir string) {
	t.Helper()
	dir = t.TempDir()
	full := append([]string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1280x534:r=24:d=2"}, args...)
	if out, err := exec.Command("ffmpeg", append(full, filepath.Join(dir, "a.mkv"))...).CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg: %v\n%s", err, out)
	}
	return dir
}

func scanOne(t *testing.T, dir string) []scanner.MediaFile {
	t.Helper()
	files, err := scanner.Scan(dir, []string{"mkv"})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func openDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func swConfig(crf int) *config.Config {
	cfg := config.Defaults()
	cfg.Codec, cfg.CRF, cfg.Preset, cfg.HWAccel, cfg.Workers = "h265", crf, "ultrafast", "none", 1
	return cfg
}

func TestOnlyIfSmallerKeepsOriginalAndRemembers(t *testing.T) {
	for _, inplace := range []bool{true, false} {
		dir := libraryClip(t, "-c:v", "libx264", "-crf", "45")
		src := filepath.Join(dir, "a.mkv")
		before, _ := os.ReadFile(src)
		cfg, d := swConfig(1), openDB(t)
		cfg.InPlace, cfg.OnlyIfSmaller = inplace, true

		todo, _, _ := Plan(t.Context(), scanOne(t, dir), cfg, d)
		if len(todo) != 1 {
			t.Fatalf("inplace=%v: planned %d files, want 1", inplace, len(todo))
		}
		if err := d.StartRun("r", "", 1); err != nil {
			t.Fatal(err)
		}
		if err := d.AddJobs("r", []string{src}); err != nil {
			t.Fatal(err)
		}
		var got error
		New(cfg, d).RunTracked(t.Context(), todo, "r", nil, func(_ scanner.MediaFile, err error) { got = err })
		if !KeptOriginal(got) {
			t.Fatalf("inplace=%v: outcome = %v, want kept original", inplace, got)
		}
		after, _ := os.ReadFile(src)
		if string(before) != string(after) {
			t.Errorf("inplace=%v: original changed", inplace)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("inplace=%v: leftover files: %v", inplace, entries)
		}
		if todo, _, _ := Plan(t.Context(), scanOne(t, dir), cfg, d); len(todo) != 0 {
			t.Errorf("inplace=%v: discarded encode was planned again", inplace)
		}
		cfg.Force = true
		if todo, _, _ := Plan(t.Context(), scanOne(t, dir), cfg, d); len(todo) != 1 {
			t.Errorf("inplace=%v: --force should retry", inplace)
		}
	}
}

// A run that writes next to the originals must not make a later in-place run
// believe those originals were already replaced.
func TestInplaceAfterTrialRunStillReplaces(t *testing.T) {
	dir := libraryClip(t, "-c:v", "libx264", "-crf", "5")
	cfg, d := swConfig(35), openDB(t)
	if err := New(cfg, d).Run(context.Background(), scanOne(t, dir)); err != nil {
		t.Fatal(err)
	}
	cfg.InPlace, cfg.OnlyIfSmaller = true, true
	files := []scanner.MediaFile{}
	for _, f := range scanOne(t, dir) {
		if filepath.Base(f.Path) == "a.mkv" {
			files = append(files, f)
		}
	}
	todo, _, _ := Plan(t.Context(), files, cfg, d)
	if len(todo) != 1 {
		t.Fatalf("planned %d files, want the untouched original", len(todo))
	}
	if err := New(cfg, d).Run(context.Background(), todo); err != nil {
		t.Fatal(err)
	}
	if codec, _ := ffmpeg.ProbeVideoCodec(t.Context(), todo[0].Path); codec != "hevc" {
		t.Errorf("codec = %s, want hevc", codec)
	}
}

func TestMaxHeightIntegration(t *testing.T) {
	for _, tc := range []struct {
		name          string
		limit         int
		planned       int
		width, height int64
	}{
		{"taller is downscaled even in the target codec", 360, 1, 862, 360},
		{"shorter is left alone", 1080, 0, 1280, 534},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := libraryClip(t, "-c:v", "libx265", "-x265-params", "log-level=error", "-preset", "ultrafast")
			cfg := swConfig(30)
			cfg.InPlace, cfg.MaxHeight = true, tc.limit
			todo, _, _ := Plan(t.Context(), scanOne(t, dir), cfg, nil)
			if len(todo) != tc.planned {
				t.Fatalf("planned %d, want %d", len(todo), tc.planned)
			}
			if err := New(cfg, nil).Run(context.Background(), todo); err != nil {
				t.Fatal(err)
			}
			a, err := ffmpeg.ProbeAttrs(t.Context(), filepath.Join(dir, "a.mkv"))
			if err != nil {
				t.Fatal(err)
			}
			if a.Width != tc.width || a.Height != tc.height {
				t.Errorf("size = %dx%d, want %dx%d", a.Width, a.Height, tc.width, tc.height)
			}
			if todo, _, _ := Plan(t.Context(), scanOne(t, dir), cfg, nil); len(todo) != 0 {
				t.Error("a second pass should have nothing to do")
			}
		})
	}
}
