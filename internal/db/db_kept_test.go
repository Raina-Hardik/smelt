package db

import (
	"path/filepath"
	"testing"
	"time"
)

func TestKeptOriginalMatchesOnlyDiscardedEncodes(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	for _, r := range []Record{
		{SourcePath: "/m/trial.mkv", SourceMtime: 1, SourceSize: 10, OutputPath: "/m/trial.smelt.mkv", OutputSize: 5},
		{SourcePath: "/m/kept.mkv", SourceMtime: 1, SourceSize: 10, OutputPath: "/m/kept.mkv", OutputSize: 10},
	} {
		r.Status, r.TargetCodec, r.CompletedAt = "done", "h265", time.Now()
		if err := d.Insert(r); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		path  string
		mtime int64
		codec string
		want  bool
	}{
		{"/m/trial.mkv", 1, "h265", false},
		{"/m/kept.mkv", 1, "h265", true},
		{"/m/kept.mkv", 2, "h265", false},
		{"/m/kept.mkv", 1, "av1", false},
	} {
		if got := d.KeptOriginal(tc.path, tc.mtime, tc.codec); got != tc.want {
			t.Errorf("KeptOriginal(%s, %d, %s) = %v, want %v", tc.path, tc.mtime, tc.codec, got, tc.want)
		}
	}
}
