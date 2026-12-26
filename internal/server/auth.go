package server

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// TokenEnv names the environment variable holding the API token.
const TokenEnv = "SMELT_API_TOKEN"

// minTokenLen rejects tokens short enough to guess over the network.
const minTokenLen = 16

// CheckExposure validates the token and refuses to serve an API that can run
// programs to the network without one, unless noAuth says that is intended.
func CheckExposure(addr, token string, noAuth bool) error {
	if token == "" {
		if isLoopbackAddr(addr) || noAuth {
			return nil
		}
		return fmt.Errorf("refusing to listen on %s without a token: anyone who can reach it could run programs; set %s or --token-file (or pass --no-auth behind an authenticating proxy)", addr, TokenEnv)
	}
	if noAuth {
		return errors.New("--no-auth and an API token are mutually exclusive")
	}
	if len(token) < minTokenLen {
		return fmt.Errorf("the API token must be at least %d characters (try: openssl rand -hex 32)", minTokenLen)
	}
	if strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return errors.New("the API token must be printable ASCII without spaces")
	}
	return nil
}

// requireToken demands "Authorization: Bearer <token>" on every /api/ route
// except the health check. The docs, the spec and the dashboard's static files
// stay open: they hold no data, and the dashboard needs them to ask for the
// token. Tokens travel in a header, never a cookie, so a cross-site page has
// nothing to ride on.
func requireToken(next http.Handler, token string) http.Handler {
	if token == "" {
		return next
	}
	want := sha256.Sum256([]byte(token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api/health" {
			next.ServeHTTP(w, r)
			return
		}
		scheme, got, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		sum := sha256.Sum256([]byte(got))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], want[:]) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="smelt"`)
			writeError(w, http.StatusUnauthorized, "missing or invalid API token")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// withoutToken drops the API token and the webhook address from an
// environment, so that scripts and the ffmpeg processes they start never see them.
func withoutToken(env []string) []string {
	out := make([]string, 0, len(env))
	for _, kv := range env {
		if !strings.HasPrefix(kv, TokenEnv+"=") && !strings.HasPrefix(kv, NotifyEnv+"=") {
			out = append(out, kv)
		}
	}
	return out
}
