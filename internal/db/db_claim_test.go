package db

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestClaimJobHandsOutEachFileOnce(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "h.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	var paths []string
	for i := range 60 {
		paths = append(paths, fmt.Sprintf("/m/%02d.mkv", i))
	}
	_ = d.StartRun("r", "", len(paths))
	if err := d.AddJobs("r", paths); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for w := range 6 {
		wg.Go(func() {
			for {
				p, left, err := d.ClaimJob("r", fmt.Sprint(w), 0)
				if err != nil {
					t.Error(err)
					return
				}
				if p == "" {
					if left {
						t.Error("left without a limit")
					}
					return
				}
				mu.Lock()
				seen[p]++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	if len(seen) != len(paths) {
		t.Errorf("claimed %d files, want %d", len(seen), len(paths))
	}
	for p, n := range seen {
		if n != 1 {
			t.Errorf("%s claimed %d times", p, n)
		}
	}
}

func TestClaimJobLimitSpansRuns(t *testing.T) {
	d := openMemory(t)
	d.db.SetMaxOpenConns(1)
	for _, r := range []string{"a", "b"} {
		_ = d.StartRun(r, "", 2)
		_ = d.AddJobs(r, []string{"1", "2"})
	}
	if p, _, _ := d.ClaimJob("a", "1", 1); p != "1" {
		t.Fatalf("first claim = %q", p)
	}
	if p, left, _ := d.ClaimJob("b", "1", 1); p != "" || !left {
		t.Errorf("over the limit: path=%q left=%v, want to wait", p, left)
	}
	_ = d.FinishJob("a", "1", "done", "")
	if p, _, _ := d.ClaimJob("b", "1", 1); p != "1" {
		t.Errorf("after a slot frees: %q", p)
	}
	// A cancelled run must not keep holding its slots.
	_ = d.CancelRun("b")
	if p, _, _ := d.ClaimJob("a", "1", 1); p != "2" {
		t.Errorf("after cancel: %q", p)
	}
	_ = d.ReleaseClaim("a", "1")
	jobs, _ := d.LiveJobs("a")
	if jobs[1].Status != "skipped" || jobs[1].Message == "" {
		t.Errorf("released job = %+v", jobs[1])
	}
}
