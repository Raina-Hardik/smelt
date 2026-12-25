//go:build !windows

package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testToken = "0123456789abcdef0123"

func TestRequireToken(t *testing.T) {
	e := newTestEnv(t)
	h := requireToken(e.h, testToken)
	for _, tc := range []struct {
		name, method, path, auth string
		want                     int
	}{
		{"missing", "GET", "/api/runs", "", 401},
		{"wrong", "GET", "/api/runs", "Bearer nope", 401},
		{"prefix of the token", "GET", "/api/runs", "Bearer " + testToken[:10], 401},
		{"wrong scheme", "GET", "/api/runs", "Basic " + testToken, 401},
		{"bare token", "GET", "/api/runs", testToken, 401},
		{"write without token", "POST", "/api/programs", "", 401},
		{"valid", "GET", "/api/runs", "Bearer " + testToken, 200},
		{"scheme is case-insensitive", "GET", "/api/runs", "bearer " + testToken, 200},
		{"health is open", "GET", "/api/health", "", 200},
		{"spec is open", "GET", "/openapi.yaml", "", 200},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s: status = %d, want %d", tc.name, w.Code, tc.want)
		}
		if tc.want == 401 && w.Header().Get("WWW-Authenticate") == "" {
			t.Errorf("%s: no WWW-Authenticate header", tc.name)
		}
	}

	// Paths the mux would clean up must not slip past the prefix check.
	for _, p := range []string{"//api/runs", "/x/../api/runs", "/./api/runs", "/%61pi/runs"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "http://x/", nil)
		req.URL.Path, req.URL.RawPath = strings.ReplaceAll(p, "%61", "a"), ""
		h.ServeHTTP(w, req)
		if w.Code == http.StatusOK {
			t.Errorf("%s served without a token", p)
		}
	}
}

func TestCheckExposure(t *testing.T) {
	for _, tc := range []struct {
		addr, token string
		noAuth, ok  bool
	}{
		{"127.0.0.1:7700", "", false, true},
		{"0.0.0.0:7700", "", false, false},
		{":7700", "", false, false},
		{"0.0.0.0:7700", "", true, true},
		{"0.0.0.0:7700", testToken, false, true},
		{"127.0.0.1:7700", testToken, false, true},
		{"0.0.0.0:7700", testToken, true, false},
		{"0.0.0.0:7700", "short", false, false},
		{"0.0.0.0:7700", testToken + " x", false, false},
	} {
		if err := CheckExposure(tc.addr, tc.token, tc.noAuth); (err == nil) != tc.ok {
			t.Errorf("CheckExposure(%q, %q, %v) = %v, want ok=%v", tc.addr, tc.token, tc.noAuth, err, tc.ok)
		}
	}
}

func TestScriptsNeverSeeTheToken(t *testing.T) {
	t.Setenv(TokenEnv, testToken)
	e := newTestEnv(t)
	out := filepath.Join(t.TempDir(), "env")
	e.srv.binary = writeFakeBinary(t, "env >> '"+out+"'")
	startRun(t, e, createProgram(t, e, "/src", nil))
	if !waitFor(t, 5*time.Second, func() bool { b, _ := os.ReadFile(out); return strings.Contains(string(b), "SMELT_RUN_ID=") }) {
		t.Fatal("script did not run")
	}
	if b, _ := os.ReadFile(out); strings.Contains(string(b), testToken) {
		t.Error("the API token leaked into the script's environment")
	}
}
