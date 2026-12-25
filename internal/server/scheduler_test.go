//go:build !windows

package server

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Raina-Hardik/smelt/api"
)

func TestStartDue(t *testing.T) {
	e := newTestEnv(t)
	e.srv.binary = writeFakeBinary(t, "sleep 60")
	for id, sched := range map[string]string{"due": "0 3 * * *", "later": "0 4 * * *", "manual": "", "broken": "nope"} {
		if err := e.db.CreateProgram(id, "sched-test-"+id, sched, "/src", "mkv", "[]", 1); err != nil {
			t.Fatal(err)
		}
	}
	at := time.Date(2026, 3, 4, 3, 0, 1, 0, time.Local)
	e.srv.startDue(at.Add(-time.Minute))
	if runs, _ := e.db.RecentRuns(10, ""); len(runs) != 0 {
		t.Fatalf("started early: %+v", runs)
	}
	e.srv.startDue(at)
	e.srv.startDue(at) // still running: must not start again
	runs, _ := e.db.RecentRuns(10, "")
	if len(runs) != 1 || runs[0].ProgramID != "due" {
		t.Fatalf("runs = %+v, want one for the due program", runs)
	}
	e.do(http.MethodDelete, "/api/runs/"+runs[0].RunID, nil)
}

func TestProgramScheduleAndWorkersValidated(t *testing.T) {
	e := newTestEnv(t)
	for name, body := range map[string]map[string]any{
		"bad schedule": {"src": "/x", "schedule": "nightly"},
		"zero workers": {"src": "/x", "workers": 0},
		"many workers": {"src": "/x", "workers": 1000},
	} {
		if w := e.do(http.MethodPost, "/api/programs", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", name, w.Code)
		}
	}
	w := e.do(http.MethodPost, "/api/programs", map[string]any{"src": "/x", "schedule": "0 3 * * *", "workers": 3})
	var p api.Program
	decode(t, w, &p)
	if p.Workers != 3 || p.NextRun == nil || !p.NextRun.After(time.Now()) {
		t.Errorf("program = %+v, want 3 workers and a next run", p)
	}
}

func TestPreviewAndStats(t *testing.T) {
	e := newTestEnv(t)
	w := e.do(http.MethodPost, "/api/programs/preview", map[string]any{"src": "/m's", "workers": 2})
	var pv api.ProgramPreview
	decode(t, w, &pv)
	if !strings.Contains(pv.Script, "_smelt_worker 2 &") || !strings.Contains(pv.Script, `'/m'\''s'`) {
		t.Errorf("script = %s", pv.Script)
	}
	if recs, _ := e.db.ListPrograms(); len(recs) != 0 {
		t.Error("preview must not store the program")
	}
	if w := e.do(http.MethodPost, "/api/programs/preview", map[string]any{"src": "a\nb"}); w.Code != http.StatusBadRequest {
		t.Errorf("hostile preview: status = %d, want 400", w.Code)
	}
	var st api.Stats
	decode(t, e.do(http.MethodGet, "/api/stats", nil), &st)
	if st != (api.Stats{}) {
		t.Errorf("stats on an empty history = %+v", st)
	}
}
