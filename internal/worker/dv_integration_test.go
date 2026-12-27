//go:build integration

package worker

import (
	"os"
	"path/filepath"
	"testing"
)

func dvLibrary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"dv-p81.mkv", "dv-rpu-only.mkv"} {
		b, err := os.ReadFile(filepath.Join("..", "ffmpeg", "testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPlanBlocksDolbyVision(t *testing.T) {
	dir := dvLibrary(t)

	cfg := swConfig(23)
	todo, _, blocked := Plan(t.Context(), scanOne(t, dir), cfg, nil)
	if len(todo) != 0 || blocked != 2 {
		t.Errorf("re-encode: planned %d, blocked %d; want 0 and 2", len(todo), blocked)
	}

	cfg.AllowHDRLoss = true
	if todo, _, blocked := Plan(t.Context(), scanOne(t, dir), cfg, nil); len(todo) != 2 || blocked != 0 {
		t.Errorf("--i-know-this-drops-hdr: planned %d, blocked %d; want 2 and 0", len(todo), blocked)
	}

	cfg = swConfig(23)
	cfg.Codec = "copy"
	if todo, _, blocked := Plan(t.Context(), scanOne(t, dir), cfg, nil); blocked != 0 {
		t.Errorf("--codec copy into mkv: planned %d, blocked %d; want none blocked", len(todo), blocked)
	}
}
