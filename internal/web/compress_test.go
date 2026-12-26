package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

// ---------------------------------------------------------------------------
// helpers
// ---------------------------------------------------------------------------

// compressTestBody returns a deterministic HTML payload of exactly n bytes.
func compressTestBody(n int) string {
	const chunk = "<p>metasucherengine gzip fixture: the quick brown fox jumps over the lazy dog</p>"
	var b strings.Builder
	for b.Len() < n {
		b.WriteString(chunk)
	}
	return b.String()[:n]
}

// compressTestHandler serves a fixed status, content type and body.
func compressTestHandler(status int, contentType, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		w.WriteHeader(status)
		if body != "" {
			_, _ = io.WriteString(w, body)
		}
	})
}

// compressTestRequest serves one request through h and returns the recorder. An
// empty acceptEncoding sends no header at all.
func compressTestRequest(h http.Handler, method, target, acceptEncoding string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// gunzipTestBody decodes a gzip body, failing the test when it is not gzip.
func gunzipTestBody(t *testing.T, raw []byte) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("body is not gzip encoded: %v", err)
	}
	defer func() { _ = zr.Close() }()
	decoded, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("decode gzip body: %v", err)
	}
	return string(decoded)
}

// ---------------------------------------------------------------------------
// compression
// ---------------------------------------------------------------------------

func TestCompressGzipsLargeHTMLBody(t *testing.T) {
	body := compressTestBody(4096)
	h := (&Server{}).compress(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))

	rec := compressTestRequest(h, http.MethodGet, "/search?q=golang", "gzip")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length = %q, want it dropped on an encoded body", got)
	}
	if got := rec.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary = %q, want Accept-Encoding", got)
	}
	if got := rec.Header().Get("Content-Type"); !strings.Contains(got, "text/html") {
		t.Errorf("Content-Type = %q, want text/html", got)
	}
	if rec.Body.Len() >= len(body) {
		t.Errorf("encoded body = %d bytes, want fewer than the %d identity bytes", rec.Body.Len(), len(body))
	}
	if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != body {
		t.Errorf("decoded body = %d bytes, want the original %d bytes", len(decoded), len(body))
	}
}

func TestCompressLeavesSmallBodyAlone(t *testing.T) {
	body := compressTestBody(200)
	h := (&Server{}).compress(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))

	rec := compressTestRequest(h, http.MethodGet, "/", "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("Content-Encoding = %q, want none for a %d byte body", got, len(body))
	}
	if got := rec.Code; got != http.StatusOK {
		t.Errorf("status = %d, want 200", got)
	}
	if rec.Body.String() != body {
		t.Errorf("body differs from the %d bytes the handler wrote", len(body))
	}
	// Vary still belongs here: the same URL is compressed once the body grows.
	if got := rec.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary = %q, want Accept-Encoding", got)
	}
}

func TestCompressNegotiation(t *testing.T) {
	body := compressTestBody(4096)
	h := (&Server{}).compress(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))

	tests := []struct {
		header string
		want   bool
	}{
		{header: "gzip", want: true},
		{header: "GZIP", want: true},
		{header: "gzip;q=1", want: true},
		{header: "gzip; q=0.5", want: true},
		{header: "deflate, gzip;q=0.5", want: true},
		{header: "br, gzip", want: true},
		{header: "*", want: true},
		{header: "gzip;q=0", want: false},
		{header: "gzip;q=0.0", want: false},
		{header: "GZip; q=0", want: false},
		{header: "gzip;q=0, *", want: false},
		{header: "deflate, br", want: false},
		{header: "identity", want: false},
		{header: "", want: false},
	}

	for _, tt := range tests {
		name := tt.header
		if name == "" {
			name = "no header"
		}
		t.Run(name, func(t *testing.T) {
			rec := compressTestRequest(h, http.MethodGet, "/search?q=golang", tt.header)
			compressed := rec.Header().Get("Content-Encoding") == "gzip"
			if compressed != tt.want {
				t.Fatalf("Accept-Encoding %q: compressed = %v, want %v", tt.header, compressed, tt.want)
			}
			if compressed {
				if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != body {
					t.Errorf("decoded body differs from the original")
				}
				return
			}
			if rec.Body.String() != body {
				t.Errorf("identity body differs from the original")
			}
		})
	}
}

func TestCompressThreshold(t *testing.T) {
	tests := []struct {
		name string
		size int
		want bool
	}{
		{name: "one byte below", size: compressMinSize - 1, want: false},
		{name: "exactly at the threshold", size: compressMinSize, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := compressTestBody(tt.size)
			h := (&Server{}).compress(compressTestHandler(http.StatusOK, "application/json", body))
			rec := compressTestRequest(h, http.MethodGet, "/config", "gzip")

			compressed := rec.Header().Get("Content-Encoding") == "gzip"
			if compressed != tt.want {
				t.Fatalf("a %d byte body: compressed = %v, want %v", tt.size, compressed, tt.want)
			}
			if tt.want {
				if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != body {
					t.Errorf("decoded body differs from the original")
				}
				return
			}
			if rec.Body.String() != body {
				t.Errorf("identity body differs from the original")
			}
		})
	}
}

func TestCompressAcrossWrites(t *testing.T) {
	body := compressTestBody(2048)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		for i := 0; i < len(body); i += 700 {
			end := i + 700
			if end > len(body) {
				end = len(body)
			}
			_, _ = io.WriteString(w, body[i:end])
		}
	})
	h := (&Server{}).compress(handler)

	rec := compressTestRequest(h, http.MethodGet, "/", "gzip")
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip once the writes add up", got)
	}
	if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != body {
		t.Errorf("decoded body = %d bytes, want the original %d bytes", len(decoded), len(body))
	}
}

func TestCompressKeepsStatusAndHeaders(t *testing.T) {
	body := compressTestBody(4096)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Vary", "Cookie")
		h.Set("X-Custom", "kept")
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, body)
	})
	h := (&Server{}).compress(handler)

	rec := compressTestRequest(h, http.MethodGet, "/search?q=golang", "gzip")
	if got := rec.Code; got != http.StatusCreated {
		t.Fatalf("status = %d, want 201 to survive", got)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := rec.Header().Get("X-Custom"); got != "kept" {
		t.Errorf("X-Custom = %q, want the handler's header to survive", got)
	}
	if got := rec.Header().Get("Content-Length"); got != "" {
		t.Errorf("Content-Length = %q, want it dropped for the encoded body", got)
	}
	vary := rec.Header().Values("Vary")
	if len(vary) != 1 {
		t.Fatalf("Vary = %v, want a single merged line", vary)
	}
	if !strings.Contains(vary[0], "Cookie") || !strings.Contains(vary[0], "Accept-Encoding") {
		t.Errorf("Vary = %q, want both Cookie and Accept-Encoding", vary[0])
	}
	if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != body {
		t.Errorf("decoded body differs from the original")
	}
}

func TestCompressSkipsOpaqueTypes(t *testing.T) {
	body := compressTestBody(4096)
	for _, contentType := range []string{"image/png", "application/octet-stream", "application/zip"} {
		t.Run(contentType, func(t *testing.T) {
			h := (&Server{}).compress(compressTestHandler(http.StatusOK, contentType, body))
			rec := compressTestRequest(h, http.MethodGet, "/static/logo.png", "gzip")
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("Content-Encoding = %q, want none for %s", got, contentType)
			}
			if rec.Body.String() != body {
				t.Errorf("body differs from the original")
			}
		})
	}
}

func TestCompressSkipsStatusesWithoutBody(t *testing.T) {
	body := compressTestBody(4096)
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{name: "no content", status: http.StatusNoContent},
		{name: "not modified", status: http.StatusNotModified},
		{name: "not found", status: http.StatusNotFound, body: body},
		{name: "server error", status: http.StatusInternalServerError, body: body},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := (&Server{}).compress(compressTestHandler(tt.status, "text/html; charset=utf-8", tt.body))
			rec := compressTestRequest(h, http.MethodGet, "/", "gzip")

			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if got := rec.Header().Get("Content-Encoding"); got != "" {
				t.Errorf("Content-Encoding = %q, want none for a %d", got, tt.status)
			}
			if tt.body != "" && rec.Body.String() != tt.body {
				t.Errorf("body = %d bytes, want the %d identity bytes", rec.Body.Len(), len(tt.body))
			}
		})
	}
}

func TestCompressDoesNotDoubleCompress(t *testing.T) {
	body := compressTestBody(4096)
	for _, encoding := range []string{"gzip", "br"} {
		t.Run(encoding, func(t *testing.T) {
			already := encoding
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Header().Set("Content-Encoding", already)
				_, _ = io.WriteString(w, body)
			})
			rec := compressTestRequest((&Server{}).compress(handler), http.MethodGet, "/", "gzip")

			if got := rec.Header().Get("Content-Encoding"); got != already {
				t.Errorf("Content-Encoding = %q, want the handler's %q untouched", got, already)
			}
			if rec.Body.String() != body {
				t.Errorf("body was encoded a second time")
			}
		})
	}
}

func TestCompressHonoursFlusher(t *testing.T) {
	t.Run("flush before the threshold", func(t *testing.T) {
		first := compressTestBody(64)
		second := compressTestBody(128)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, first)
			flusher, ok := w.(http.Flusher)
			if !ok {
				t.Errorf("the wrapper does not implement http.Flusher")
				return
			}
			flusher.Flush()
			_, _ = io.WriteString(w, second)
		})
		rec := compressTestRequest((&Server{}).compress(handler), http.MethodGet, "/", "gzip")

		if !rec.Flushed {
			t.Errorf("the flush did not reach the writer beneath")
		}
		if got := rec.Header().Get("Content-Encoding"); got != "" {
			t.Errorf("Content-Encoding = %q, want none below the threshold", got)
		}
		if rec.Body.String() != first+second {
			t.Errorf("body = %q, want both writes in order", rec.Body.String())
		}
	})

	t.Run("flush after the threshold", func(t *testing.T) {
		first := compressTestBody(2048)
		second := compressTestBody(512)
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, first)
			flusher, ok := w.(http.Flusher)
			if !ok {
				t.Errorf("the wrapper does not implement http.Flusher")
				return
			}
			flusher.Flush()
			_, _ = io.WriteString(w, second)
		})
		rec := compressTestRequest((&Server{}).compress(handler), http.MethodGet, "/", "gzip")

		if !rec.Flushed {
			t.Errorf("the flush did not reach the writer beneath")
		}
		if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("Content-Encoding = %q, want gzip", got)
		}
		if decoded := gunzipTestBody(t, rec.Body.Bytes()); decoded != first+second {
			t.Errorf("decoded body = %d bytes, want the %d bytes both writes produced", len(decoded), len(first)+len(second))
		}
	})
}

// ---------------------------------------------------------------------------
// cache validation
// ---------------------------------------------------------------------------

func TestCacheHeadersETagStable(t *testing.T) {
	body := "<html><body>" + compressTestBody(512) + "</body></html>"
	h := (&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))

	first := compressTestRequest(h, http.MethodGet, "/search?q=golang", "")
	second := compressTestRequest(h, http.MethodGet, "/search?q=golang", "")

	etag := first.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("no ETag on a rendered page (status %d)", first.Code)
	}
	if !strings.HasPrefix(etag, `W/"`) || !strings.HasSuffix(etag, `"`) {
		t.Errorf("ETag = %q, want a quoted weak validator", etag)
	}
	if got := second.Header().Get("ETag"); got != etag {
		t.Errorf("second ETag = %q, want the same %q", got, etag)
	}
	if first.Body.String() != body || second.Body.String() != body {
		t.Errorf("body differs from what the handler wrote")
	}
	if got := first.Header().Get("Cache-Control"); !strings.Contains(got, "no-cache") {
		t.Errorf("Cache-Control = %q, want no-cache so the ETag is revalidated", got)
	}
	if got := first.Header().Get("Content-Length"); got != strconv.Itoa(len(body)) {
		t.Errorf("Content-Length = %q, want %d", got, len(body))
	}

	// A different body must not reuse the validator.
	other := (&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body+"!"))
	if got := compressTestRequest(other, http.MethodGet, "/search?q=golang", "").Header().Get("ETag"); got == etag {
		t.Errorf("a different body produced the same ETag %q", got)
	}

	// The JSON API is as revalidatable as the page.
	jsonBody := `{"query":"golang","number_of_results":0,"results":[]}`
	jsonHandler := (&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "application/json; charset=utf-8", jsonBody))
	if got := compressTestRequest(jsonHandler, http.MethodGet, "/search?q=golang&format=json", "").Header().Get("ETag"); got == "" {
		t.Errorf("no ETag on a JSON response")
	}
}

func TestCacheHeadersIfNoneMatch(t *testing.T) {
	body := "<html><body>" + compressTestBody(512) + "</body></html>"
	h := (&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))

	etag := compressTestRequest(h, http.MethodGet, "/search?q=golang", "").Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag to revalidate with")
	}

	tests := []struct {
		name  string
		value string
		want  int
	}{
		{name: "the tag itself", value: etag, want: http.StatusNotModified},
		{name: "in a list", value: `"stale", ` + etag, want: http.StatusNotModified},
		{name: "wildcard", value: "*", want: http.StatusNotModified},
		{name: "without the weakness prefix", value: strings.TrimPrefix(etag, "W/"), want: http.StatusNotModified},
		{name: "stale tag", value: `W/"0123456789abcdef0123456789abcdef"`, want: http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/search?q=golang", nil)
			req.Header.Set("If-None-Match", tt.value)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			if rec.Code != tt.want {
				t.Fatalf("status = %d, want %d", rec.Code, tt.want)
			}
			if got := rec.Header().Get("ETag"); got != etag {
				t.Errorf("ETag = %q, want %q", got, etag)
			}
			if tt.want == http.StatusNotModified {
				if rec.Body.Len() != 0 {
					t.Errorf("304 carried %d body bytes, want none", rec.Body.Len())
				}
				if got := rec.Header().Get("Content-Length"); got != "" {
					t.Errorf("304 Content-Length = %q, want it dropped", got)
				}
				return
			}
			if rec.Body.String() != body {
				t.Errorf("200 body differs from what the handler wrote")
			}
		})
	}
}

func TestCacheHeadersNoValidatorOutsidePages(t *testing.T) {
	body := compressTestBody(2048)
	tests := []struct {
		name        string
		method      string
		target      string
		contentType string
		status      int
	}{
		{name: "post", method: http.MethodPost, target: "/search", contentType: "text/html; charset=utf-8", status: http.StatusOK},
		{name: "created", method: http.MethodGet, target: "/search", contentType: "text/html; charset=utf-8", status: http.StatusCreated},
		{name: "csv", method: http.MethodGet, target: "/search?format=csv", contentType: "text/csv; charset=utf-8", status: http.StatusOK},
		{name: "rss", method: http.MethodGet, target: "/search?format=rss", contentType: "application/rss+xml; charset=utf-8", status: http.StatusOK},
		{name: "not found", method: http.MethodGet, target: "/nope", contentType: "text/html; charset=utf-8", status: http.StatusNotFound},
		{name: "server error", method: http.MethodGet, target: "/search", contentType: "text/html; charset=utf-8", status: http.StatusInternalServerError},
		{name: "too many requests", method: http.MethodGet, target: "/search", contentType: "text/html; charset=utf-8", status: http.StatusTooManyRequests},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := (&Server{}).cacheHeaders(compressTestHandler(tt.status, tt.contentType, body))
			rec := compressTestRequest(h, tt.method, tt.target, "")

			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if got := rec.Header().Get("ETag"); got != "" {
				t.Errorf("ETag = %q, want none for a %d %s", got, tt.status, tt.contentType)
			}
			if rec.Body.String() != body {
				t.Errorf("body = %d bytes, want the %d the handler wrote", rec.Body.Len(), len(body))
			}
		})
	}
}

func TestCacheHeadersCacheControl(t *testing.T) {
	staticBody := strings.Repeat("body{color:#333}", 64)
	staticHandler := (&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "text/css; charset=utf-8", staticBody))

	static := compressTestRequest(staticHandler, http.MethodGet, "/static/style.css", "")
	if got := static.Code; got != http.StatusOK {
		t.Fatalf("static status = %d, want 200", got)
	}
	cache := static.Header().Get("Cache-Control")
	if !strings.Contains(cache, "public") || !strings.Contains(cache, "max-age=3600") {
		t.Errorf("Cache-Control = %q, want public, max-age=3600 for /static/", cache)
	}
	if strings.Contains(cache, "no-cache") {
		t.Errorf("Cache-Control = %q, want no no-cache on an embedded asset", cache)
	}
	if static.Body.String() != staticBody {
		t.Errorf("static body differs from what the handler wrote")
	}
	if got := static.Header().Get("ETag"); got != "" {
		t.Errorf("ETag = %q, want the file server to own static validators", got)
	}

	dynamic := compressTestRequest(
		(&Server{}).cacheHeaders(compressTestHandler(http.StatusOK, "text/html; charset=utf-8", "<html></html>")),
		http.MethodGet, "/search?q=golang", "")
	if got := dynamic.Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("Cache-Control = %q, want no-cache for a dynamic page", got)
	}
}

// ---------------------------------------------------------------------------
// both layers, in the order the router should wire them
// ---------------------------------------------------------------------------

func TestCompressWithCacheHeaders(t *testing.T) {
	body := "<html><body>" + compressTestBody(4096) + "</body></html>"
	handler := compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body)
	h := (&Server{}).compress((&Server{}).cacheHeaders(handler))

	encoded := compressTestRequest(h, http.MethodGet, "/search?q=golang", "gzip")
	identity := compressTestRequest(h, http.MethodGet, "/search?q=golang", "")

	if got := encoded.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if decoded := gunzipTestBody(t, encoded.Body.Bytes()); decoded != body {
		t.Errorf("decoded body differs from what the handler wrote")
	}
	if identity.Body.String() != body {
		t.Errorf("identity body differs from what the handler wrote")
	}

	// The validator describes the identity bytes, so both clients see the same
	// one, and Vary keeps a cache from mixing the two representations.
	etag := encoded.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag through the compression layer")
	}
	if got := identity.Header().Get("ETag"); got != etag {
		t.Errorf("identity ETag = %q, want the encoded %q", got, etag)
	}
	if got := encoded.Header().Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
		t.Errorf("Vary = %q, want Accept-Encoding", got)
	}

	req := httptest.NewRequest(http.MethodGet, "/search?q=golang", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", rec.Code)
	}
	if got := rec.Header().Get("ETag"); got != etag {
		t.Errorf("304 ETag = %q, want %q", got, etag)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Errorf("304 Content-Encoding = %q, want none", got)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("304 carried %d body bytes, want none", rec.Body.Len())
	}
}

// TestCompressThroughRealServer exercises both layers against a real
// http.ResponseWriter, where chunking, Content-Length and Flush are decided by
// net/http instead of the recorder.
func TestCompressThroughRealServer(t *testing.T) {
	body := "<html><body>" + compressTestBody(4096) + "</body></html>"
	srv := httptest.NewServer((&Server{}).compress((&Server{}).cacheHeaders(
		compressTestHandler(http.StatusOK, "text/html; charset=utf-8", body))))
	defer srv.Close()

	client := srv.Client()

	// Asking for gzip explicitly keeps the transport from decoding, so the bytes
	// on the wire are the encoded ones.
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/search?q=golang", nil)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("encoded request: %v", err)
	}
	raw, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		t.Fatalf("read encoded body: %v", err)
	}
	if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	// The middleware drops the identity length. net/http may still derive one for
	// the body it actually sends, and then it has to be the encoded length.
	if got := resp.Header.Get("Content-Length"); got != "" {
		if got == strconv.Itoa(len(body)) {
			t.Errorf("Content-Length = %q: the identity length leaked into an encoded response", got)
		}
		if n, err := strconv.Atoi(got); err != nil || n != len(raw) {
			t.Errorf("Content-Length = %q, want the %d encoded bytes", got, len(raw))
		}
	}
	if got := resp.Header.Get("Transfer-Encoding"); got != "chunked" && got != "" {
		t.Errorf("Transfer-Encoding = %q, want chunked or unset", got)
	}
	if decoded := gunzipTestBody(t, raw); decoded != body {
		t.Errorf("decoded body differs from what the handler wrote")
	}
	etag := resp.Header.Get("ETag")
	if etag == "" {
		t.Fatal("no ETag on the wire")
	}

	// The conditional request is answered without a body.
	conditional, err := http.NewRequest(http.MethodGet, srv.URL+"/search?q=golang", nil)
	if err != nil {
		t.Fatalf("build conditional request: %v", err)
	}
	conditional.Header.Set("Accept-Encoding", "gzip")
	conditional.Header.Set("If-None-Match", etag)
	revalidated, err := client.Do(conditional)
	if err != nil {
		t.Fatalf("conditional request: %v", err)
	}
	revalidatedBody, _ := io.ReadAll(revalidated.Body)
	_ = revalidated.Body.Close()
	if revalidated.StatusCode != http.StatusNotModified {
		t.Fatalf("status = %d, want 304", revalidated.StatusCode)
	}
	if got := revalidated.Header.Get("ETag"); got != etag {
		t.Errorf("304 ETag = %q, want %q", got, etag)
	}
	if len(revalidatedBody) != 0 {
		t.Errorf("304 carried %d body bytes, want none", len(revalidatedBody))
	}

	// A default client negotiates gzip and the transport decodes it for us.
	plain, err := client.Get(srv.URL + "/search?q=golang")
	if err != nil {
		t.Fatalf("negotiated request: %v", err)
	}
	plainBody, _ := io.ReadAll(plain.Body)
	_ = plain.Body.Close()
	if plain.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", plain.StatusCode)
	}
	if string(plainBody) != body {
		t.Errorf("decoded body = %d bytes, want the original %d bytes", len(plainBody), len(body))
	}
	if !plain.Uncompressed {
		t.Errorf("the transport did not decode a compressed response")
	}

	// HEAD reports the same validator without a body.
	head, err := client.Head(srv.URL + "/search?q=golang")
	if err != nil {
		t.Fatalf("head request: %v", err)
	}
	_, _ = io.Copy(io.Discard, head.Body)
	_ = head.Body.Close()
	if head.StatusCode != http.StatusOK {
		t.Errorf("HEAD status = %d, want 200", head.StatusCode)
	}
	if got := head.Header.Get("ETag"); got != etag {
		t.Errorf("HEAD ETag = %q, want %q", got, etag)
	}
}
