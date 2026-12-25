//go:build !windows

package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDashboardRoutes(t *testing.T) {
	e := newTestEnv(t)
	h := requireToken(e.h, testToken)
	for _, tc := range []struct {
		method, path string
		want         int
		ctype, body  string
	}{
		{"GET", "/", 200, "text/html", `id="root"`},
		{"GET", "/runs/some-id", 200, "text/html", `id="root"`},
		{"GET", "/assets/app.js", 200, "text/javascript", ""},
		{"GET", "/assets/index.css", 200, "text/css", ""},
		{"GET", "/assets/missing.js", 404, "", ""},
		{"GET", "/docs", 200, "text/html", "api-reference"},
		{"GET", "/api/nope", 401, "application/json", ""},
		{"POST", "/", 405, "", ""},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.want || !strings.HasPrefix(w.Header().Get("Content-Type"), tc.ctype) || !strings.Contains(w.Body.String(), tc.body) {
			t.Errorf("%s %s = %d %q, want %d %q containing %q", tc.method, tc.path, w.Code, w.Header().Get("Content-Type"), tc.want, tc.ctype, tc.body)
		}
	}

	w := httptest.NewRecorder()
	e.h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/nope", nil))
	if w.Code != 404 || !strings.Contains(w.Body.String(), `"error"`) {
		t.Errorf("unknown API route = %d %s, want a JSON 404", w.Code, w.Body)
	}

	first := httptest.NewRecorder()
	e.h.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/assets/app.js", nil))
	if first.Header().Get("Content-Security-Policy") == "" {
		t.Error("no Content-Security-Policy")
	}
	req := httptest.NewRequest(http.MethodGet, "/assets/app.js", nil)
	req.Header.Set("If-None-Match", first.Header().Get("ETag"))
	again := httptest.NewRecorder()
	e.h.ServeHTTP(again, req)
	if again.Code != http.StatusNotModified {
		t.Errorf("revalidation = %d, want 304", again.Code)
	}
}
