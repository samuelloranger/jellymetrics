package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"dist/index.html":              {Data: []byte("<!doctype html><title>JellyMetrics</title>")},
		"dist/offline.html":            {Data: []byte("offline")},
		"dist/sw.js":                   {Data: []byte("self.addEventListener('fetch',()=>{})")},
		"dist/manifest.webmanifest":    {Data: []byte(`{"name":"JellyMetrics"}`)},
		"dist/icons/icon-192.png":      {Data: []byte("png")},
		"dist/assets/index-abc123.js":  {Data: []byte("console.log(1)")},
		"dist/assets/index-abc123.css": {Data: []byte("body{background:#000}")},
	}
}

func serve(t *testing.T, h *Handler, path, accept string) *http.Response {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	if accept != "" {
		request.Header.Set("Accept", accept)
	}
	recorder := httptest.NewRecorder()
	h.ServeHTTP(recorder, request)
	return recorder.Result()
}

func TestServesAssetsWithImmutableCache(t *testing.T) {
	h := New(testFS())
	if !h.Built() {
		t.Fatal("handler reports not built")
	}
	response := serve(t, h, "/assets/index-abc123.js", "*/*")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.StatusCode)
	}
	if got := response.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("cache-control = %q", got)
	}
	if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("content-type = %q", got)
	}
}

func TestShellFilesRevalidate(t *testing.T) {
	h := New(testFS())
	for _, path := range []string{"/sw.js", "/index.html", "/manifest.webmanifest"} {
		response := serve(t, h, path, "*/*")
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d", path, response.StatusCode)
		}
		if got := response.Header.Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s cache-control = %q, want no-cache", path, got)
		}
	}
}

func TestDeepLinkGetsShell(t *testing.T) {
	h := New(testFS())
	for _, c := range []struct{ path, accept string }{
		{"/activity", "text/html,application/xhtml+xml"},
		{"/insights", ""},
		{"/", "text/html"},
	} {
		response := serve(t, h, c.path, c.accept)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s status = %d, want 200", c.path, response.StatusCode)
		}
		body := readBody(t, response)
		if !strings.Contains(body, "JellyMetrics") {
			t.Errorf("%s did not return the shell: %q", c.path, body)
		}
	}
}

func TestMissingAssetIs404NotShell(t *testing.T) {
	h := New(testFS())
	response := serve(t, h, "/assets/index-missing.js", "*/*")
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", response.StatusCode)
	}
	if body := readBody(t, response); strings.Contains(body, "<!doctype html>") {
		t.Error("missing asset returned the HTML shell")
	}
}

func TestNoIndexReportsHonestly(t *testing.T) {
	h := New(fstest.MapFS{"dist/.gitkeep": {Data: nil}})
	if h.Built() {
		t.Fatal("handler claims to be built without index.html")
	}
	response := serve(t, h, "/", "text/html")
	if response.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", response.StatusCode)
	}
}

func readBody(t *testing.T, response *http.Response) string {
	t.Helper()
	defer func() { _ = response.Body.Close() }()
	var builder strings.Builder
	buffer := make([]byte, 4096)
	for {
		n, err := response.Body.Read(buffer)
		builder.Write(buffer[:n])
		if err != nil {
			break
		}
	}
	return builder.String()
}
