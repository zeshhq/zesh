package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAHandler_ServesStaticAssetsAndFallback(t *testing.T) {
	dist := fstest.MapFS{
		"index.html":          {Data: []byte("<html><body>zesh-spa</body></html>")},
		"assets/app-123.js":   {Data: []byte("console.log('zesh');")},
		"assets/style-123.css": {Data: []byte("body{color:#fff}")},
		"favicon.svg":         {Data: []byte("<svg></svg>")},
	}

	h := newSPAHandler(dist)

	t.Run("serves root index.html", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}
		if ct := rr.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
			t.Fatalf("expected text/html content-type, got %q", ct)
		}
		if !strings.Contains(rr.Body.String(), "zesh-spa") {
			t.Fatalf("expected index.html body, got %q", rr.Body.String())
		}
	})

	t.Run("serves hashed assets with immutable cache header", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/assets/app-123.js", nil))

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK, got %d", rr.Code)
		}
		if cc := rr.Header().Get("Cache-Control"); !strings.Contains(cc, "immutable") {
			t.Fatalf("expected immutable cache-control on asset, got %q", cc)
		}
		if !strings.Contains(rr.Body.String(), "console.log") {
			t.Fatalf("unexpected asset body: %q", rr.Body.String())
		}
	})

	t.Run("falls back to index.html for client routes", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/executions/123e4567-e89b-12d3-a456-426614174000", nil))

		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for client route, got %d", rr.Code)
		}
		if !strings.Contains(rr.Body.String(), "zesh-spa") {
			t.Fatalf("expected SPA fallback index.html, got %q", rr.Body.String())
		}
	})

	t.Run("returns JSON 404 for unknown api routes", func(t *testing.T) {
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/does-not-exist", nil))

		if rr.Code != http.StatusNotFound {
			t.Fatalf("expected 404 Not Found for /api route, got %d", rr.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
			t.Fatalf("expected JSON error body, got %v", err)
		}
		if body["error"] == nil {
			t.Fatalf("expected error object in JSON response")
		}
	})
}
