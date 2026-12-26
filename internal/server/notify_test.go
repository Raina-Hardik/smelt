package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Raina-Hardik/smelt/internal/db"
)

func TestNewNotifier(t *testing.T) {
	for _, tc := range []struct {
		url, format, on, want string
		ok                    bool
	}{
		{"", "auto", "failure", "", true},
		{"https://ntfy.sh/topic", "auto", "failure", "ntfy", true},
		{"https://discord.com/api/webhooks/1/s3cret", "auto", "always", "discord", true},
		{"http://hooks.lan/x", "auto", "failure", "json", true},
		{"http://alerts.lan/x", "ntfy", "failure", "ntfy", true},
		{"ftp://host/s3cret", "auto", "failure", "", false},
		{"s3cret", "auto", "failure", "", false},
		{"https://ntfy.sh/t", "xml", "failure", "", false},
		{"https://ntfy.sh/t", "auto", "sometimes", "", false},
	} {
		n, err := NewNotifier(tc.url, tc.format, tc.on)
		if (err == nil) != tc.ok {
			t.Errorf("%+v: err = %v", tc, err)
		}
		if err != nil && strings.Contains(err.Error(), "s3cret") {
			t.Errorf("error leaks the address: %v", err)
		}
		if n != nil && n.format != tc.want {
			t.Errorf("%s: format %s, want %s", tc.url, n.format, tc.want)
		}
	}
}

func TestNotifierWants(t *testing.T) {
	failure, always := &Notifier{}, &Notifier{always: true}
	for _, tc := range []struct {
		status        string
		failed        int
		onFail, onAll bool
	}{
		{"done", 0, false, true},
		{"done", 2, true, true},
		{"failed", 0, true, true},
		{"cancelled", 1, false, false},
	} {
		r := &db.RunRecord{Status: tc.status, Failed: tc.failed}
		if failure.wants(r) != tc.onFail || always.wants(r) != tc.onAll {
			t.Errorf("%s with %d failed: wrong decision", tc.status, tc.failed)
		}
	}
}

func TestNotifySendErrorHidesAddress(t *testing.T) {
	n, err := NewNotifier("http://127.0.0.1:1/s3cret", "json", "failure")
	if err != nil {
		t.Fatal(err)
	}
	if err := n.send(t.Context(), &db.RunRecord{}); err == nil || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("err = %v", err)
	}
}

func TestFailedRunIsNotifiedWithRetry(t *testing.T) {
	old := notifyRetryDelay
	notifyRetryDelay = time.Millisecond
	t.Cleanup(func() { notifyRetryDelay = old })

	got := make(chan map[string]any, 4)
	calls := 0
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Error(err)
		}
		got <- m
	}))
	t.Cleanup(hook.Close)

	d := openTestDB(t)
	srv := New(d, t.TempDir(), writeFakeBinary(t, "exit 1"), "")
	n, err := NewNotifier(hook.URL, "auto", "failure")
	if err != nil {
		t.Fatal(err)
	}
	srv.Notifier = n
	runID, err := srv.startProgram("p1", newTestProgram(t, "/src"))
	if err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-got:
		if m["run_id"] != runID || m["status"] != "failed" {
			t.Errorf("payload = %v", m)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no notification arrived")
	}
}
