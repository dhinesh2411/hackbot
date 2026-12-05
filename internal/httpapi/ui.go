package httpapi

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/dhinesh2411/hackbot/web"
)

// spa serves the Next.js static export at the site root. API paths are never
// swallowed by the SPA fallback.
func (s *Server) spa(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/api" {
		s.notFound(w, r)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	dist := web.Dist()
	serve := func(name string) bool {
		if !fs.ValidPath(name) || strings.Contains(name, "..") {
			return false
		}
		data, err := fs.ReadFile(dist, name)
		if err != nil {
			return false
		}
		if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
			w.Header().Set("Content-Type", ct)
		}
		if strings.Contains(name, "_next/static/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else if strings.HasSuffix(name, ".html") {
			w.Header().Set("Cache-Control", "no-store")
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; object-src 'none'; base-uri 'self'")
		_, _ = w.Write(data)
		return true
	}
	if serve(p) {
		return
	}
	// Next static export route: /tasks/detail -> tasks/detail/index.html
	if serve(path.Join(p, "index.html")) {
		return
	}
	// SPA fallback for client-side links.
	if serve("index.html") {
		return
	}
	http.Error(w, "UI is not built; run `make web`", http.StatusServiceUnavailable)
}

func (s *Server) uiRedirect(w http.ResponseWriter, r *http.Request) {
	http.Redirect(w, r, "/", http.StatusTemporaryRedirect)
}

func (s *Server) legacyTaskRedirect(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	http.Redirect(w, r, "/tasks/detail?id="+id, http.StatusTemporaryRedirect)
}
