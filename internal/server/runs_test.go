//go:build !windows

package server

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/Raina-Hardik/smelt/api"
)

func startRun(t *testing.T, e *testEnv, programID string) string {
	t.Helper()
	w := e.do(http.MethodPost, "/api/programs/"+programID+"/run", nil)
	if w.Code != http.StatusAccepted {
		t.Fatalf("run: status = %d; body=%s", w.Code, w.Body.String())
	}
	var resp api.RunAccepted
	decode(t, w, &resp)
	return resp.RunID
}

func getRun(t *testing.T, e *testEnv, id string) api.RunDetail {
	t.Helper()
	w := e.do(http.MethodGet, "/api/runs/"+id, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("get run: status = %d; body=%s", w.Code, w.Body.String())
	}
	var run api.RunDetail
	decode(t, w, &run)
	return run
}

func TestRunVisibleImmediatelyAndOverlapRefused(t *testing.T) {
	e := newTestEnv(t)
	e.srv.binary = writeFakeBinary(t, "sleep 60")
	prog := createProgram(t, e, "/src", nil)

	id := startRun(t, e, prog)
	defer e.do(http.MethodDelete, "/api/runs/"+id, nil)
	if run := getRun(t, e, id); run.Status != "running" || run.ProgramID != prog {
		t.Errorf("run = %+v, want running for program %s", run, prog)
	}
	w := e.do(http.MethodPost, "/api/programs/"+prog+"/run", nil)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), id) {
		t.Errorf("second run: status = %d body=%s, want 409 naming %s", w.Code, w.Body.String(), id)
	}
}

func TestScriptThatDiesClosesItsRun(t *testing.T) {
	e := newTestEnv(t)
	e.srv.binary = writeFakeBinary(t, "echo boom >&2; exit 1")
	id := startRun(t, e, createProgram(t, e, "/src", nil))

	if !waitFor(t, 5*time.Second, func() bool { return getRun(t, e, id).Status == "failed" }) {
		t.Fatalf("run = %+v, want failed", getRun(t, e, id))
	}
	if getRun(t, e, id).Message == "" {
		t.Error("a run that ended abnormally should say why")
	}
	w := e.do(http.MethodGet, "/api/runs/"+id+"/log", nil)
	var l api.RunLog
	decode(t, w, &l)
	if !strings.Contains(l.Content, "boom") || !l.Complete {
		t.Errorf("log = %+v, want complete content with boom", l)
	}
}

func TestCancelReportsFinalCounts(t *testing.T) {
	e := newTestEnv(t)
	e.srv.binary = writeFakeBinary(t, "sleep 60")
	id := startRun(t, e, createProgram(t, e, "/src", nil))
	if err := e.db.AddJobs(id, []string{"a", "b", "c"}); err != nil {
		t.Fatal(err)
	}
	_ = e.db.FinishJob(id, "a", "done", "")
	_ = e.db.UpdateJob(id, "b", "running", 0.5, "1x")

	if w := e.do(http.MethodDelete, "/api/runs/"+id, nil); w.Code != http.StatusNoContent {
		t.Fatalf("cancel: status = %d", w.Code)
	}
	run := getRun(t, e, id)
	if run.Status != "cancelled" || run.OK != 1 || run.Failed != 0 || run.Skipped != 2 {
		t.Errorf("run = %+v, want cancelled with ok=1 failed=0 skipped=2", run)
	}
}

func TestRecoverRuns(t *testing.T) {
	e := newTestEnv(t)
	for _, id := range []string{"dead", "never-started", "alive"} {
		if err := e.db.CreateRun(id, "prog-"+id, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.db.StartRun("cron", "", 1); err != nil {
		t.Fatal(err)
	}
	// This test's own PID is alive but is not the script: a reused PID.
	_ = e.db.SetRunPID("dead", os.Getpid())

	path := e.srv.scriptPath("alive")
	if err := os.WriteFile(path, []byte("sleep 60\n:\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", path)
	setSysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	_ = e.db.SetRunPID("alive", cmd.Process.Pid)
	defer terminate(cmd.Process.Pid)
	waitFor(t, 2*time.Second, func() bool { return scriptAlive(cmd.Process.Pid, "alive") })

	if err := e.srv.recoverRuns(); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"dead": "failed", "never-started": "failed", "alive": "running", "cron": "running"} {
		if got := string(getRun(t, e, id).Status); got != want {
			t.Errorf("%s: status = %s, want %s", id, got, want)
		}
	}
	if w := e.do(http.MethodDelete, "/api/runs/alive", nil); w.Code != http.StatusNoContent {
		t.Errorf("cancel recovered run: status = %d, want 204", w.Code)
	}
	if got := getRun(t, e, "alive").Status; got != "cancelled" {
		t.Errorf("recovered run after cancel = %s", got)
	}
}

func TestRunLogTailing(t *testing.T) {
	e := newTestEnv(t)
	_ = e.db.CreateRun("r", "p", "")
	write := func(s string) {
		f, err := os.OpenFile(e.srv.scriptPath("r")+".log", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.WriteString(s)
		_ = f.Close()
	}
	read := func(query string) (l api.RunLog) {
		decode(t, e.do(http.MethodGet, "/api/runs/r/log"+query, nil), &l)
		return l
	}

	if w := e.do(http.MethodGet, "/api/runs/r/log", nil); w.Code != http.StatusNotFound {
		t.Errorf("missing log: status = %d, want 404", w.Code)
	}
	write("one\ntw")
	if l := read(""); l.Content != "one\n" || l.NextOffset != 4 || l.Complete {
		t.Errorf("partial line: %+v", l)
	}
	write("o")
	_ = e.db.FailRun("r", "x")
	if l := read("?offset=4"); l.Content != "two" || l.NextOffset != 7 || !l.Complete {
		t.Errorf("final chunk: %+v", l)
	}
	if l := read("?offset=999"); l.Content != "" || l.NextOffset != 999 {
		t.Errorf("past the end: %+v", l)
	}
	if w := e.do(http.MethodGet, "/api/runs/r/log?offset=-1", nil); w.Code != http.StatusBadRequest {
		t.Errorf("negative offset: status = %d, want 400", w.Code)
	}

	write("\n" + strings.Repeat("0123456789abcde\n", 40000))
	var got strings.Builder
	for off, n := int64(0), 0; n < 10; n++ {
		l, err := readLogChunk(e.srv.scriptPath("r")+".log", off, true)
		if err != nil {
			t.Fatal(err)
		}
		got.WriteString(l.Content)
		off = l.NextOffset
		if l.Complete {
			break
		}
	}
	if want, _ := os.ReadFile(e.srv.scriptPath("r") + ".log"); got.String() != string(want) {
		t.Errorf("chunks reassemble to %d bytes, want %d", got.Len(), len(want))
	}
}

func TestRunLogRefusesPathInID(t *testing.T) {
	e := newTestEnv(t)
	_ = e.db.StartRun("../../etc/x", "", 0)
	if w := e.do(http.MethodGet, "/api/runs/..%2F..%2Fetc%2Fx/log", nil); w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
}

func TestListRunsStatusValidation(t *testing.T) {
	e := newTestEnv(t)
	for q, want := range map[string]int{"cancelled": http.StatusOK, "bogus": http.StatusBadRequest} {
		if w := e.do(http.MethodGet, "/api/runs?status="+q, nil); w.Code != want {
			t.Errorf("status=%s: %d, want %d", q, w.Code, want)
		}
	}
}
