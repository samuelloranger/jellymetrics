// Package webui serves the embedded single-page app.
package webui

import (
	"bytes"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// DistDir is the directory inside the embedded filesystem that holds the build.
const DistDir = "dist"

// Handler serves the built app from an fs.FS rooted at the repository, using the
// dist subdirectory. Unknown HTML navigations fall back to index.html so deep
// links work; /api paths never do (the API router answers those first).
type Handler struct {
	fs    fs.FS
	index []byte
	// built is false when no index.html was embedded (frontend not built yet).
	built bool
}

// New returns a handler over root. A missing dist/index.html is not fatal: the
// handler reports it honestly instead of serving a blank 200.
func New(root fs.FS) *Handler {
	h := &Handler{fs: root}
	if dist, err := fs.Sub(root, DistDir); err == nil {
		h.fs = dist
	}
	index, err := fs.ReadFile(h.fs, "index.html")
	if err == nil {
		h.index = index
		h.built = true
	}
	return h
}

// Built reports whether an index.html was found in the embedded filesystem.
func (h *Handler) Built() bool { return h.built }

// ServeHTTP serves one file, an index fallback for navigations, or 404.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		h.serveIndex(w, r)
		return
	}

	data, err := fs.ReadFile(h.fs, name)
	if err == nil {
		h.serve(w, r, name, data)
		return
	}
	if !errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "unreadable asset", http.StatusInternalServerError)
		return
	}

	// Deep links (/activity) and unknown navigations get the shell; anything
	// that looks like an asset request gets a real 404 so a broken build is
	// visible instead of rendering HTML as JavaScript.
	if isNavigation(r) || !looksLikeFile(name) {
		h.serveIndex(w, r)
		return
	}
	http.NotFound(w, r)
}

func (h *Handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	if !h.built {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "JellyMetrics frontend is not built into this binary", http.StatusServiceUnavailable)
		return
	}
	// The shell must be revalidated: it names the hashed assets of this build.
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", itoa(len(h.index)))
		return
	}
	_, _ = w.Write(h.index)
}

func (h *Handler) serve(w http.ResponseWriter, r *http.Request, name string, data []byte) {
	w.Header().Set("Content-Type", contentType(name))
	w.Header().Set("Cache-Control", cacheControl(name))
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Length", itoa(len(data)))
		return
	}
	// ServeContent gives range requests and If-Modified-Since without inventing
	// a mod time, which keeps the service worker's revalidation honest.
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}

// cacheControl keeps hashed assets immutable, while every file whose name is
// stable across builds is revalidated so a new deploy is picked up.
func cacheControl(name string) string {
	switch {
	case name == "sw.js", name == "index.html", name == "offline.html",
		name == "manifest.webmanifest", strings.HasPrefix(name, "icons/"):
		return "no-cache"
	case strings.HasPrefix(name, "assets/"):
		// Vite content-hashes everything here, so the bytes at these URLs never
		// change. The service worker itself is not under assets/.
		return "public, max-age=31536000, immutable"
	default:
		return "public, max-age=3600"
	}
}

func contentType(name string) string {
	switch path.Ext(name) {
	case ".webmanifest":
		return "application/manifest+json"
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// isNavigation reports whether the request is a browser navigation, which is the
// only request that may receive the HTML shell when the path has an extension.
func isNavigation(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Mode") == "navigate" {
		return true
	}
	accept := r.Header.Get("Accept")
	return strings.Contains(accept, "text/html")
}

// looksLikeFile reports whether the last path segment carries an extension.
// Extension-less paths are app routes and fall back to the shell, so a curl to
// /overview behaves like a browser.
func looksLikeFile(name string) bool {
	return strings.Contains(path.Base(name), ".")
}

func itoa(n int) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = digits[n%10]
		n /= 10
	}
	return string(buf[i:])
}
