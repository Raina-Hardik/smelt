//go:build integration

package worker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Raina-Hardik/smelt/internal/ffmpeg"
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

func TestInplaceKeepsDynamicHDR(t *testing.T) {
	if missing := ffmpeg.MissingTools([]string{"dovi_tool", "hdr10plus_tool", "mkvmerge"}); len(missing) > 0 {
		if os.Getenv("SMELT_REQUIRE_HDR_TOOLS") != "" {
			t.Fatalf("missing %v", missing)
		}
		t.Skipf("missing %v", missing)
	}
	dir := t.TempDir()
	b, err := os.ReadFile(filepath.Join("..", "ffmpeg", "testdata", "dv-hdr10plus.mkv"))
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(dir, "a.mkv")
	if err := os.WriteFile(src, b, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := swConfig(30)
	cfg.InPlace, cfg.Force, cfg.KeepDynamicHDR = true, true, true

	todo, _, blocked := Plan(t.Context(), scanOne(t, dir), cfg, nil)
	if len(todo) != 1 || blocked != 0 {
		t.Fatalf("planned %d, blocked %d; want 1 and 0", len(todo), blocked)
	}
	if err := New(cfg, nil).Run(t.Context(), todo); err != nil {
		t.Fatal(err)
	}
	d, err := ffmpeg.ProbeDynamicHDR(t.Context(), src)
	if err != nil || !d.DolbyVision || !d.HDR10Plus || d.DVProfile != 8 {
		t.Errorf("after the in-place run: %+v, %v; want Dolby Vision profile 8 and HDR10+", d, err)
	}
	if after, _ := os.ReadFile(src); string(after) == string(b) {
		t.Error("the original was not replaced")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("left %d entries in the directory, want only the file", len(entries))
	}
}
