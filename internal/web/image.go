package web

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"metasucherengine/internal/imgproxy"
	"metasucherengine/internal/netx"
)

// The proxy belongs in a field of Server, but that type lives in the shared
// server.go, so the cache is keyed by the server instance instead. A process
// runs exactly one Server; the small bound exists because the tests build
// several, and dropping an entry only costs one rebuild — never correctness,
// since a caller keeps the *imgproxy.Proxy it was handed.
var (
	imageProxiesMu sync.Mutex
	imageProxies   = map[*Server]*imageProxySlot{}
)

// imageProxyRegistryLimit bounds how many servers keep a proxy alive.
const imageProxyRegistryLimit = 16

// imageProxySlot builds one proxy exactly once, even under concurrent use.
type imageProxySlot struct {
	once  sync.Once
	proxy *imgproxy.Proxy
}

// imageProxy returns the proxy of this server, building it on first use from
// the configuration the rest of the HTTP layer works from.
func (srv *Server) imageProxy() *imgproxy.Proxy {
	imageProxiesMu.Lock()
	slot, ok := imageProxies[srv]
	if !ok {
		if len(imageProxies) >= imageProxyRegistryLimit {
			imageProxies = map[*Server]*imageProxySlot{}
		}
		slot = &imageProxySlot{}
		imageProxies[srv] = slot
	}
	imageProxiesMu.Unlock()

	slot.once.Do(func() {
		// Options{} is the deployment configuration: public hosts only, 5 MiB
		// and 5s per image, 64 cached entries. The outgoing client is passed
		// for symmetry with the engine pool; imgproxy dials through its own
		// transport because the SSRF checks live there.
		proxy, err := imgproxy.New(netx.NewClient(srv.cfg.Outgoing), imgproxy.Options{})
		if err != nil {
			// Only invalid options can land here, and they must not take the
			// server down: the handler answers 502 instead.
			srv.log.Error("image proxy: build", "error", err)
			return
		}
		slot.proxy = proxy
	})
	return slot.proxy
}

// handleImage serves /image?url=..., the proxy for thumbnails and image
// results. The url parameter is hostile input: imgproxy decides what may be
// fetched, and this handler only turns its verdict into a response.
//
// A proxied image is served with its own content type, a long cache lifetime
// and a CSP that stops an SVG from running script if a browser is persuaded to
// open the URL as a document. No filename from the remote is ever echoed.
func (srv *Server) handleImage(w http.ResponseWriter, r *http.Request) {
	if !srv.cfg.Server.ImageProxy {
		srv.writeImageError(w, r, http.StatusNotFound, "the image proxy is disabled on this instance")
		return
	}

	raw := strings.TrimSpace(r.URL.Query().Get("url"))
	if raw == "" {
		srv.writeImageError(w, r, http.StatusBadRequest, "missing url parameter")
		return
	}
	if problem := imageURLProblem(raw); problem != "" {
		srv.writeImageError(w, r, http.StatusBadRequest, problem)
		return
	}

	proxy := srv.imageProxy()
	if proxy == nil {
		srv.writeImageError(w, r, http.StatusBadGateway, "the image proxy is unavailable")
		return
	}

	// Fetch applies its own deadline; the request context only has to cancel
	// the work when the browser goes away.
	img, err := proxy.Fetch(r.Context(), raw)
	if err != nil {
		if r.Context().Err() != nil {
			// The reader closed the tab or the server is shutting down:
			// there is nobody left to answer.
			srv.log.Debug("image proxy canceled by the client")
			return
		}
		status, message := imageFailure(err)
		if status >= http.StatusInternalServerError {
			srv.log.Warn("image proxy fetch failed", "error", err)
		} else {
			srv.log.Debug("image proxy refused a url", "error", err)
		}
		srv.writeImageError(w, r, status, message)
		return
	}

	header := w.Header()
	header.Set("Content-Type", img.ContentType)
	header.Set("Content-Length", strconv.Itoa(len(img.Body)))
	// The bytes behind a URL rarely change, so the host pays for one fetch and
	// not one per reader.
	header.Set("Cache-Control", "public, max-age=86400")
	header.Set("X-Content-Type-Options", "nosniff")
	// An image can carry script; this is the difference between displaying it
	// and executing it.
	header.Set("Content-Security-Policy", "default-src 'none'")
	// The remote file name stays remote: no filename reaches a save dialogue.
	header.Set("Content-Disposition", "inline")

	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(img.Body); err != nil {
		srv.log.Debug("image proxy: write body", "error", err)
	}
}

// imageURLProblem reports why a URL is unusable as a request, which the handler
// answers with 400. Anything that looks like a request but points somewhere it
// may not go is refused later with 403 by imgproxy: a mistyped parameter is the
// client's mistake, an internal address is an attack.
func imageURLProblem(raw string) string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return "the url is not a valid URL"
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
	default:
		return "the url must be an absolute http or https URL"
	}
	if parsed.Hostname() == "" {
		return "the url has no host"
	}
	if parsed.User != nil {
		return "the url must not carry credentials"
	}
	return ""
}

// imageFailure maps a fetch failure to the status the client sees.
func imageFailure(err error) (int, string) {
	switch {
	case errors.Is(err, imgproxy.ErrTooLarge):
		return http.StatusRequestEntityTooLarge, "the image is too large to proxy"
	case errors.Is(err, imgproxy.ErrNotImage):
		return http.StatusUnsupportedMediaType, "the url does not serve a supported image"
	case errors.Is(err, imgproxy.ErrHostNotAllowed):
		return http.StatusForbidden, "the host is not allowed"
	case errors.Is(err, imgproxy.ErrBlockedURL):
		return http.StatusForbidden, "the url is not allowed"
	default:
		return http.StatusBadGateway, "the image could not be fetched"
	}
}

// writeImageError answers in JSON for API clients and as one plain-text line
// otherwise: an <img> tag cannot render an error page, and a browser shows a
// short message more usefully than markup.
func (srv *Server) writeImageError(w http.ResponseWriter, r *http.Request, status int, message string) {
	accept := strings.ToLower(r.Header.Get("Accept"))
	if strings.Contains(accept, "application/json") || strings.EqualFold(r.URL.Query().Get("format"), "json") {
		srv.writeJSONStatus(w, status, map[string]string{"error": message})
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if _, err := io.WriteString(w, message+"\n"); err != nil {
		srv.log.Debug("image proxy: write error", "error", err)
	}
}
