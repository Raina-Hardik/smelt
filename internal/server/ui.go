package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/Raina-Hardik/smelt/ui"
)

// uiCSP keeps the dashboard to its own origin, so injected markup could
// neither load code nor send the stored API token elsewhere. Inline styles are
// needed by the component library.
const uiCSP = "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

type uiFile struct {
	body []byte
	etag string
}

// registerUI serves the embedded dashboard. Paths that name no file get
// index.html, because the dashboard does its own routing.
func registerUI(mux *http.ServeMux) {
	files := map[string]uiFile{}
	// Reading an embedded file system cannot fail at run time.
	_ = fs.WalkDir(ui.Dist, "dist", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := ui.Dist.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		files[strings.TrimPrefix(p, "dist/")] = uiFile{b, `"` + hex.EncodeToString(sum[:8]) + `"`}
		return nil
	})

	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		f, ok := files[name]
		switch {
		case ok:
		case strings.HasPrefix(name, "api/"):
			writeError(w, http.StatusNotFound, "no such endpoint")
			return
		case strings.HasPrefix(name, "assets/"):
			http.NotFound(w, r)
			return
		default:
			name = "index.html"
			f = files[name]
		}
		h := w.Header()
		h.Set("Content-Security-Policy", uiCSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache") // names are fixed, so revalidate by ETag
		h.Set("ETag", f.etag)
		if path.Ext(name) == ".woff2" {
			h.Set("Content-Type", "font/woff2")
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(f.body))
	})
}
