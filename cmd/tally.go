package cmd

import (
	"sync/atomic"

	"github.com/Raina-Hardik/smelt/internal/scanner"
	"github.com/Raina-Hardik/smelt/internal/worker"
)

// tally counts per-file outcomes. Workers report concurrently.
type tally struct{ ok, failed, kept atomic.Int64 }

func (t *tally) add(f scanner.MediaFile, err error) {
	worker.LogOutcome(f, err)
	switch {
	case err == nil:
		t.ok.Add(1)
	case worker.KeptOriginal(err):
		t.kept.Add(1)
	default:
		t.failed.Add(1)
	}
}

func (t *tally) counts() (ok, failed, kept int) {
	return int(t.ok.Load()), int(t.failed.Load()), int(t.kept.Load())
}
