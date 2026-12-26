package web

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"
)

// compressMinSize is the smallest body worth the gzip framing: below it the
// eighteen header bytes and eight trailer bytes cost more than the compression
// saves, so the payload is buffered and passed through untouched.
const compressMinSize = 1024

// staticCacheControl is the policy for the embedded assets. Their names change
// when their content changes and they ship inside the binary, so a shared cache
// may keep them for an hour without ever going stale for long.
const staticCacheControl = "public, max-age=3600"

// compress answers with gzip when the client asked for it and the response is
// worth compressing. The decision needs the finished header block and the first
// kilobyte of the body, so responses are buffered up to compressMinSize before
// anything is committed; a handler that flushes forces the decision and keeps
// streaming.
func (srv *Server) compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !acceptsGzipEncoding(r.Header.Get("Accept-Encoding")) {
			// Nothing to negotiate: pass the original writer through so no
			// body is held back on behalf of a client that cannot decode it.
			next.ServeHTTP(w, r)
			return
		}
		cw := &compressWriter{ResponseWriter: w, status: http.StatusOK}
		defer cw.close()
		next.ServeHTTP(cw, r)
	})
}

// cacheHeaders adds validators and cache policies: dynamic pages must be
// revalidated, but they carry a weak ETag so revalidation costs one round trip
// instead of a render, and the embedded static assets may be kept for a while.
func (srv *Server) cacheHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()

		if strings.HasPrefix(r.URL.Path, "/static/") {
			// The file server owns Last-Modified and If-Modified-Since; it never
			// sets Cache-Control, so this survives.
			h.Set("Cache-Control", staticCacheControl)
			next.ServeHTTP(w, r)
			return
		}

		// Dynamic pages must be revalidated, otherwise a stale result list is
		// served after the engine set or the query changed. A handler that knows
		// better overwrites this with Set (the autocompleter does).
		h.Set("Cache-Control", "no-cache")

		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// Only safe, repeatable requests get a validator; a POST answer is
			// the response to an action, not a representation.
			next.ServeHTTP(w, r)
			return
		}

		ew := &etagWriter{ResponseWriter: w}
		defer ew.finish(r)
		next.ServeHTTP(ew, r)
	})
}

// ---------------------------------------------------------------------------
// negotiation and classification
// ---------------------------------------------------------------------------

// acceptsGzipEncoding reports whether Accept-Encoding admits gzip. An explicit
// entry wins over the wildcard, so "gzip;q=0, *" means no gzip, the coding names
// compare case-insensitively, and q defaults to 1 when it is missing.
func acceptsGzipEncoding(header string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}

	explicit, gzipOK, wildcardOK := false, false, false
	for _, entry := range strings.Split(header, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		fields := strings.Split(entry, ";")
		name := strings.ToLower(strings.TrimSpace(fields[0]))
		quality := 1.0
		for _, param := range fields[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(param), "=")
			if !ok || !strings.EqualFold(strings.TrimSpace(key), "q") {
				continue
			}
			if q, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
				quality = q
			}
		}
		switch name {
		case "gzip", "x-gzip":
			explicit = true
			if quality > 0 {
				gzipOK = true
			}
		case "*":
			if quality > 0 {
				wildcardOK = true
			}
		}
	}

	if explicit {
		return gzipOK
	}
	return wildcardOK
}

// splitMediaType lowercases a Content-Type and drops its parameters, so
// "text/html; charset=utf-8" compares as "text/html".
func splitMediaType(contentType string) string {
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = contentType[:i]
	}
	return strings.ToLower(strings.TrimSpace(contentType))
}

// compressibleTypes are the non-text media types that gain from gzip without
// turning into an opaque blob for the client.
var compressibleTypes = map[string]bool{
	"application/json":                      true,
	"application/javascript":                true,
	"application/xml":                       true,
	"image/svg+xml":                         true,
	"application/rss+xml":                   true,
	"application/opensearchdescription+xml": true,
}

// bodyAllowed reports whether a status may carry a payload this middleware is
// willing to encode. Informational responses, 204 and 304 have no representation
// at all, and error pages are left alone: they are small, and a proxy that
// replaces them with its own document should never inherit an encoding.
func bodyAllowed(status int) bool {
	switch {
	case status < http.StatusOK:
		return false
	case status == http.StatusNoContent, status == http.StatusNotModified:
		return false
	case status >= http.StatusBadRequest:
		return false
	}
	return true
}

// isCompressibleType reports whether a Content-Type is worth gzipping.
func isCompressibleType(contentType string) bool {
	mediaType := splitMediaType(contentType)
	if mediaType == "" {
		return false
	}
	return strings.HasPrefix(mediaType, "text/") || compressibleTypes[mediaType]
}

// isHTMLOrJSON reports whether a Content-Type is a rendered page or an API
// payload: the two formats whose bodies are rendered whole anyway, so hashing
// them is cheap and the validator saves a lot.
func isHTMLOrJSON(contentType string) bool {
	mediaType := splitMediaType(contentType)
	switch {
	case mediaType == "text/html", mediaType == "application/xhtml+xml":
		return true
	case mediaType == "application/json", strings.HasSuffix(mediaType, "+json"):
		return true
	}
	return false
}

// appendVaryToken merges token into Vary. The existing values are folded into a
// single comma separated line because Header.Get only returns the first line
// while caches read all of them, and "Vary: *" is left untouched — it already
// means "everything".
func appendVaryToken(h http.Header, token string) {
	values := h.Values("Vary")
	parts := make([]string, 0, len(values)+1)
	present := false
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if part == "*" {
				return
			}
			if strings.EqualFold(part, token) {
				present = true
			}
			parts = append(parts, part)
		}
	}
	if present {
		return
	}
	parts = append(parts, token)
	h.Set("Vary", strings.Join(parts, ", "))
}

// ---------------------------------------------------------------------------
// gzip
// ---------------------------------------------------------------------------

// compressWriter is the threshold buffer in front of the client. It holds the
// status and the first compressMinSize bytes, then either starts a gzip stream
// or forwards everything unchanged. Buffering is what makes rewriting the
// headers safe: Content-Encoding and Content-Length are only knowable once the
// size of the body is.
type compressWriter struct {
	http.ResponseWriter

	buf        bytes.Buffer
	status     int
	headerSent bool // the handler called WriteHeader
	committed  bool // headers are on their way; later writes go straight out
	gz         *gzip.Writer
}

var _ http.Flusher = (*compressWriter)(nil)

func (w *compressWriter) WriteHeader(code int) {
	if code < http.StatusOK {
		// Informational responses (100 Continue, 103 Early Hints) are not
		// representations: hand them over as they arrive and keep buffering.
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.headerSent || w.committed {
		return
	}
	w.status = code
	w.headerSent = true
	if w.skipBuffering(code) {
		w.committed = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *compressWriter) Write(p []byte) (int, error) {
	if w.committed {
		return w.writeThrough(p)
	}
	if !w.headerSent && w.skipBuffering(http.StatusOK) {
		// The implicit 200 is already classified as something gzip must not
		// touch, so the body does not need to be held back.
		w.committed = true
		w.ResponseWriter.WriteHeader(http.StatusOK)
		if err := w.drain(); err != nil {
			return 0, err
		}
		return w.writeThrough(p)
	}

	w.buf.Write(p) // bytes.Buffer.Write never fails
	if w.buf.Len() >= compressMinSize {
		if err := w.commit(true); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

// Flush keeps a streaming handler streaming. A flush before the threshold forces
// the decision: the body is probably not worth an encoding that has to be
// announced in headers which are about to leave, so it goes out as it is. Once a
// gzip stream is running, the flush reaches both the compressor and the socket.
func (w *compressWriter) Flush() {
	if !w.committed {
		_ = w.commit(false)
	}
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap exposes the writer beneath, so http.ResponseController and any other
// unwrapping middleware can still reach the connection.
func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// close finishes the response: a body that never reached the threshold is sent
// exactly as it was buffered, and an open gzip stream is closed so its trailer
// reaches the client instead of being truncated.
func (w *compressWriter) close() {
	if !w.committed {
		_ = w.commit(false)
	}
	if w.gz != nil {
		_ = w.gz.Close()
		w.gz = nil
	}
}

// commit freezes the headers. encode reports whether the body is eligible for
// gzip; it is false when the end of the handler or an explicit flush forced the
// decision before the threshold was known.
func (w *compressWriter) commit(encode bool) error {
	if w.committed {
		return nil
	}
	w.committed = true

	h := w.ResponseWriter.Header()
	contentType := w.contentType()
	if contentType != "" && h.Get("Content-Type") == "" {
		// The client will see gzip bytes, so the type net/http would have
		// sniffed from the identity body has to be stated explicitly.
		h.Set("Content-Type", contentType)
	}

	if encode && w.mayCompress() {
		h.Del("Content-Length") // the encoded length differs; the body is chunked
		h.Set("Content-Encoding", "gzip")
		appendVaryToken(h, "Accept-Encoding")
		w.ResponseWriter.WriteHeader(w.status)

		w.gz = gzip.NewWriter(w.ResponseWriter)
		if _, err := w.gz.Write(w.buf.Bytes()); err != nil {
			return err
		}
		w.buf.Reset()
		return nil
	}

	if isCompressibleType(contentType) {
		// A bigger body or a different client could be answered compressed, so
		// say this response depends on Accept-Encoding even when this copy goes
		// out untouched.
		appendVaryToken(h, "Accept-Encoding")
	}
	w.ResponseWriter.WriteHeader(w.status)
	if err := w.drain(); err != nil {
		return err
	}
	return nil
}

// drain hands the buffered bytes to the writer beneath and empties the buffer.
func (w *compressWriter) drain() error {
	if w.buf.Len() == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(w.buf.Bytes())
	w.buf.Reset()
	return err
}

// writeThrough forwards a body once the encoding decision is made.
func (w *compressWriter) writeThrough(p []byte) (int, error) {
	if w.gz != nil {
		return w.gz.Write(p)
	}
	return w.ResponseWriter.Write(p)
}

// skipBuffering reports whether a response can already be classified as one that
// will not be compressed, so it can stream straight through instead of being
// held for a threshold it will never reach.
func (w *compressWriter) skipBuffering(status int) bool {
	if !bodyAllowed(status) {
		return true
	}
	if w.ResponseWriter.Header().Get("Content-Encoding") != "" {
		return true // already encoded by the handler or another layer
	}
	if ct := w.ResponseWriter.Header().Get("Content-Type"); ct != "" && !isCompressibleType(ct) {
		return true
	}
	return false
}

// mayCompress reports whether the finished response is a representation gzip may
// touch.
func (w *compressWriter) mayCompress() bool {
	if !bodyAllowed(w.status) {
		return false
	}
	if w.ResponseWriter.Header().Get("Content-Encoding") != "" {
		return false // never double-compress
	}
	return isCompressibleType(w.contentType())
}

// contentType returns the type the response will be served with, sniffing the
// buffered body when the handler set none — net/http would do the same, only too
// late for the encoding decision.
func (w *compressWriter) contentType() string {
	if ct := w.ResponseWriter.Header().Get("Content-Type"); ct != "" {
		return ct
	}
	if w.buf.Len() == 0 {
		return ""
	}
	return http.DetectContentType(w.buf.Bytes())
}

// ---------------------------------------------------------------------------
// validators
// ---------------------------------------------------------------------------

// etagWriter buffers a GET/HEAD response so the validator can be derived from the
// finished body. Pages and JSON payloads are rendered whole before they are
// written, so the buffer only delays the flush by the length of a render.
type etagWriter struct {
	http.ResponseWriter

	buf        bytes.Buffer
	status     int
	headerSent bool
	forwarded  bool // headers are out; nothing here can become a 304 any more
}

var _ http.Flusher = (*etagWriter)(nil)

func (w *etagWriter) WriteHeader(code int) {
	if code < http.StatusOK {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.headerSent || w.forwarded {
		return
	}
	w.status = code
	w.headerSent = true
	if w.skipBuffering(code) {
		w.forwarded = true
		w.ResponseWriter.WriteHeader(code)
	}
}

func (w *etagWriter) Write(p []byte) (int, error) {
	if w.forwarded {
		return w.ResponseWriter.Write(p)
	}
	if !w.headerSent && w.skipBuffering(http.StatusOK) {
		w.forwarded = true
		w.ResponseWriter.WriteHeader(http.StatusOK)
		if err := w.drain(); err != nil {
			return 0, err
		}
		return w.ResponseWriter.Write(p)
	}
	return w.buf.Write(p)
}

// Flush keeps a streaming handler streaming: the bytes written so far go out and
// the response gives up its validator, because half a body has no stable hash.
func (w *etagWriter) Flush() {
	if !w.forwarded {
		w.flushBuffered()
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap exposes the writer beneath to http.ResponseController.
func (w *etagWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// finish writes the response once the body is known: with a validator when it is
// a 200 page or payload, as a 304 when the client already has those bytes, and
// unchanged otherwise.
func (w *etagWriter) finish(r *http.Request) {
	if w.forwarded {
		return
	}
	w.forwarded = true

	h := w.ResponseWriter.Header()
	status := w.status
	if !w.headerSent {
		status = http.StatusOK
	}
	body := w.buf.Bytes()

	// 429, 404 and 500 must not be cached with a validator: a client that
	// revalidated one would keep a failure alive after the instance recovered.
	if status == http.StatusOK && isHTMLOrJSON(w.contentType()) {
		etag := weakETagOf(body)
		h.Set("ETag", etag)
		if matchesETagList(r.Header.Get("If-None-Match"), etag) {
			// The client's copy is current: headers only, no representation.
			h.Del("Content-Length")
			w.ResponseWriter.WriteHeader(http.StatusNotModified)
			return
		}
		h.Set("Content-Length", strconv.Itoa(len(body)))
	}

	w.ResponseWriter.WriteHeader(status)
	_ = w.drain()
}

// skipBuffering reports whether the response is already known to be something
// that never gets a validator, so buffering it would only cost memory.
func (w *etagWriter) skipBuffering(status int) bool {
	if status != http.StatusOK {
		return true
	}
	if ct := w.ResponseWriter.Header().Get("Content-Type"); ct != "" && !isHTMLOrJSON(ct) {
		return true // CSV, RSS, plain text: nothing to validate
	}
	return false
}

// flushBuffered sends what has been buffered so far, without a validator.
func (w *etagWriter) flushBuffered() {
	w.forwarded = true
	status := w.status
	if !w.headerSent {
		status = http.StatusOK
	}
	w.ResponseWriter.WriteHeader(status)
	_ = w.drain()
}

// drain hands the buffered bytes to the writer beneath and empties the buffer.
func (w *etagWriter) drain() error {
	if w.buf.Len() == 0 {
		return nil
	}
	_, err := w.ResponseWriter.Write(w.buf.Bytes())
	w.buf.Reset()
	return err
}

// contentType returns the type the response will be served with, sniffing the
// buffered body when the handler set none.
func (w *etagWriter) contentType() string {
	if ct := w.ResponseWriter.Header().Get("Content-Type"); ct != "" {
		return ct
	}
	if w.buf.Len() == 0 {
		return ""
	}
	return http.DetectContentType(w.buf.Bytes())
}

// weakETagOf derives a validator from the finished body: sha256 truncated to
// sixteen bytes, hex encoded, quoted and marked weak. Weak is the honest choice
// here — the same bytes are also served gzipped, so the tag can only claim
// semantic equivalence, not byte equality.
func weakETagOf(body []byte) string {
	sum := sha256.Sum256(body)
	return `W/"` + hex.EncodeToString(sum[:16]) + `"`
}

// matchesETagList reports whether If-None-Match already holds the validator. The
// comparison is the weak one RFC 9110 asks for, so a client that dropped the W/
// prefix still gets its 304, and "*" matches whatever the current representation
// is.
func matchesETagList(header, etag string) bool {
	if strings.TrimSpace(header) == "" {
		return false
	}
	want := etagOpaque(etag)
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" {
			continue
		}
		if candidate == "*" {
			return true
		}
		if strings.EqualFold(etagOpaque(candidate), want) {
			return true
		}
	}
	return false
}

// etagOpaque drops the weakness prefix so two validators can be compared weakly.
func etagOpaque(tag string) string {
	if len(tag) >= 2 && (tag[0] == 'W' || tag[0] == 'w') && tag[1] == '/' {
		return tag[2:]
	}
	return tag
}
