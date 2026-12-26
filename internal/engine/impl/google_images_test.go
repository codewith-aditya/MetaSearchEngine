package impl

import (
	"context"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newGoogleImages builds the engine through the registry, so the test also
// proves the settings key resolves.
func newGoogleImages(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "google images",
		Engine:     "google_images",
		Shortcut:   "goi",
		Categories: []string{"images"},
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	return eng
}

func TestGoogleImagesRequest(t *testing.T) {
	eng := newGoogleImages(t)
	// Info.Paging is false, so a requested page must not leak into the URL.
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil, nil")
	}
	if !strings.HasPrefix(req.URL, "https://www.google.com/search?") {
		t.Errorf("unexpected endpoint: %s", req.URL)
	}
	for _, want := range []string{"q=golang", "tbm=isch", "sca_esv=1", "ie=utf-8", "oe=utf-8", "hl=en"} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("URL %q is missing %q", req.URL, want)
		}
	}
	if strings.Contains(req.URL, "ijn=") {
		t.Errorf("URL %q must not page while Info.Paging is false", req.URL)
	}
	if got := req.Header.Get("User-Agent"); got != googleImagesUA {
		t.Errorf("User-Agent = %q, want the device identity Google renders results for", got)
	}
}

func TestGoogleImagesResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/google_images.html")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	eng := newGoogleImages(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://www.google.com/search?hl=en&q=golang&tbm=isch&ie=utf-8&oe=utf-8&sca_esv=1",
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want >= 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if r.URL == "" {
			t.Errorf("result %d has no URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL %q does not start with http", i, r.URL)
		}
		if !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("result %d ImgSrc %q does not start with http", i, r.ImgSrc)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "http") {
			t.Errorf("result %d ThumbnailSrc %q does not start with http", i, r.ThumbnailSrc)
		}
		if r.Engine != "google images" {
			t.Errorf("result %d engine = %q", i, r.Engine)
		}
	}

	// The fixture's first hit, to pin the field mapping.
	first := res.Results[0]
	if first.URL != "https://levelup.gitconnected.com/what-is-golang-and-how-to-install-it-2275236fe657" {
		t.Errorf("first URL = %q", first.URL)
	}
	if first.ImgSrc != "https://miro.medium.com/1*8bPiDNL1K1ZdK9O_T5IVKw.png" {
		t.Errorf("first ImgSrc = %q", first.ImgSrc)
	}
	// The page has no caption, so the title is the source host.
	if first.Title != "levelup.gitconnected.com" {
		t.Errorf("first title = %q, want the source host", first.Title)
	}
	if first.Content != "1600 x 806" {
		t.Errorf("first content = %q, want the resolution from the /imgres link", first.Content)
	}
}

// A 403 CAPTCHA page is HTML, not an error the parser may choke on.
func TestGoogleImagesCaptcha(t *testing.T) {
	eng := newGoogleImages(t)
	body := []byte(`<html><body>Our systems have detected unusual traffic from your computer network.<a href="/sorry/index">/sorry/</a></body></html>`)
	res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "golang"})
	if err == nil {
		t.Fatalf("expected a CAPTCHA error, got %+v", res)
	}
	if !strings.Contains(err.Error(), "CAPTCHA") {
		t.Errorf("error = %v, want it to name the CAPTCHA", err)
	}
}

func TestGoogleImagesEmptyBody(t *testing.T) {
	eng := newGoogleImages(t)
	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Error("expected an error for an empty body")
	}
}
