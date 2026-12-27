// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wolframAlphaAPI asks the Wolfram|Alpha Full Results API a computational
// question. Unlike a web search engine it does not return links: it returns
// "pods" — Input interpretation, Result, Number line, Unit conversions,
// illustrations — which is what the answer card and the result list are built
// from.
//
// Request shape (SearXNG's searx/engines/wolframalpha_api.py, which queries the
// v2 endpoint and parses the XML answer):
//
//	GET https://api.wolframalpha.com/v2/query?appid=<app_id>&input=<query>
//
// Response shape:
//
//	<queryresult success="true" error="false" numpods="3" ...>
//	  <pod title="Input interpretation" id="Input" primary="false" ...>
//	    <subpod title=""><plaintext>2+2</plaintext>
//	      <img src="https://www6b3.wolframalpha.com/Calculate/MSP/....gif" alt="2+2"/>
//	    </subpod>
//	  </pod>
//	  <pod title="Result" id="Result" primary="true" ...>
//	    <subpod title=""><plaintext>4</plaintext>...</subpod>
//	  </pod>
//	  ...
//	</queryresult>
//
// A bad appid is answered with a *different* root element:
//
//	<error status="401" message="Invalid appid"></error>
//
// and a question Wolfram|Alpha cannot interpret comes back as
// success="false" with no pods. Both are handled explicitly.
//
// Every pod shares the one Wolfram|Alpha page URL for the query, so the search
// layer's URL dedup collapses the pods into a single result card; the full pod
// list survives in the attached infobox.
type wolframAlphaAPI struct {
	*engine.Base

	appID string
}

const (
	// wolframAlphaAPIEndpoint is the v2 full-results endpoint.
	wolframAlphaAPIEndpoint = "https://api.wolframalpha.com/v2/query"
	// wolframAlphaSiteURL is the public page the results link to.
	wolframAlphaSiteURL = "https://www.wolframalpha.com/input"
	// wolframAlphaSnippet caps the text shown under the title.
	wolframAlphaSnippet = 300
)

func init() {
	engine.Register("wolframalpha_api", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWolframAlphaAPI(cfg)
	})
}

// newWolframAlphaAPI validates the settings entry. Without an appid the API
// answers HTTP 401 with an <error> document, so the missing key fails here
// instead of turning every query into a failed engine.
func newWolframAlphaAPI(cfg config.EngineConfig) (*wolframAlphaAPI, error) {
	appID := strings.TrimSpace(cfg.ExtraStr("app_id", ""))
	if appID == "" {
		return nil, fmt.Errorf("wolframalpha_api: option %q is required (Wolfram|Alpha AppID)", "app_id")
	}
	return &wolframAlphaAPI{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "wolframalpha_api",
			Key:        "wolframalpha_api",
			Shortcut:   "waa",
			Categories: engine.JoinCategories(models.CategoryGeneral),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		}),
		appID: appID,
	}, nil
}

// wolframAlphaResult is the XML root of a successful answer. `error` is an
// attribute here ("true"/"false") and a root element for a rejected appid, so
// the element is modelled separately.
type wolframAlphaResult struct {
	XMLName xml.Name             `xml:"queryresult"`
	Success string               `xml:"success,attr"`
	Error   string               `xml:"error,attr"`
	Pods    []wolframAlphaPod    `xml:"pod"`
	Sources *wolframAlphaSources `xml:"sources"`
	// ErrorDoc captures the alternative root <error status="..." message="..."/>.
	ErrorDoc *wolframAlphaErrorDoc `xml:"error"`
}

// wolframAlphaErrorDoc is the rejected-request document.
type wolframAlphaErrorDoc struct {
	Status  string `xml:"status,attr"`
	Message string `xml:"message,attr"`
}

// wolframAlphaPod is one result card of the answer.
type wolframAlphaPod struct {
	Title   string               `xml:"title,attr"`
	ID      string               `xml:"id,attr"`
	Primary string               `xml:"primary,attr"`
	Error   string               `xml:"error,attr"`
	Subpods []wolframAlphaSubpod `xml:"subpod"`
}

// wolframAlphaSubpod is one alternative rendering of a pod: text, an image, or
// both.
type wolframAlphaSubpod struct {
	Plaintext string           `xml:"plaintext"`
	Img       *wolframAlphaImg `xml:"img"`
}

// wolframAlphaImg is the picture Wolfram|Alpha rendered for a pod.
type wolframAlphaImg struct {
	Src    string `xml:"src,attr"`
	Alt    string `xml:"alt,attr"`
	Width  int    `xml:"width,attr"`
	Height int    `xml:"height,attr"`
}

// wolframAlphaSources links the page the answer was derived from.
type wolframAlphaSources struct {
	Source []struct {
		URL  string `xml:"url,attr"`
		Text string `xml:"text,attr"`
	} `xml:"source"`
}

func (w *wolframAlphaAPI) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	if q.PageNo > 1 {
		// An answer has no second page.
		return nil, nil
	}

	args := url.Values{}
	args.Set("appid", w.appID)
	args.Set("input", text)
	// Pod images are the machine readable half of the answer; ask for them so a
	// pod without plaintext is still usable.
	args.Set("format", "plaintext,image")

	req := netx.NewRequest(http.MethodGet, wolframAlphaAPIEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/xml,text/xml")
	// The API docs ask for a Referer naming the query the answer belongs to.
	req.SetHeader("Referer", wolframAlphaInputURL(text))
	return req, nil
}

func (w *wolframAlphaAPI) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := bytes.TrimSpace(resp.Body)
	if len(body) == 0 {
		return nil, fmt.Errorf("wolframalpha_api: empty response")
	}
	// An <error> root is a rejected request, not an answer, and it does not
	// decode into the queryresult fields.
	if root := wolframAlphaRootName(body); root != "queryresult" {
		if root == "error" {
			var doc wolframAlphaErrorDoc
			if err := xml.Unmarshal(body, &doc); err == nil && (doc.Message != "" || doc.Status != "") {
				return nil, fmt.Errorf("wolframalpha_api: API error %s: %s", doc.Status, doc.Message)
			}
			return nil, fmt.Errorf("wolframalpha_api: API error document, no message")
		}
		return nil, fmt.Errorf("wolframalpha_api: unexpected document root %q", root)
	}

	var answer wolframAlphaResult
	if err := xml.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("wolframalpha_api: parse error: %w", err)
	}
	if answer.Error == "true" {
		return nil, fmt.Errorf("wolframalpha_api: request rejected by the API")
	}
	if answer.Success == "false" {
		// Wolfram|Alpha could not interpret the question: an empty answer, not
		// an engine failure (the upstream engine's failure XPath does the same).
		return &engine.Results{}, nil
	}

	out := &engine.Results{}
	query := engine.CleanSpace(q.Query)
	site := wolframAlphaInputURL(query)

	// The pod list is the answer card: every pod becomes a labelled attribute.
	var attrs []models.InfoboxAttr
	for _, pod := range answer.Pods {
		if text := wolframAlphaPodText(pod); text != "" {
			attrs = append(attrs, models.InfoboxAttr{
				Label: engine.CleanSpace(pod.Title),
				Value: wolframAlphaClip(text, wolframAlphaSnippet),
			})
		}
	}
	if len(attrs) > 0 {
		box := models.Infobox{
			Infobox:    "Wolfram|Alpha",
			ID:         site,
			Content:    query,
			Engine:     w.Info().Name,
			Attributes: attrs,
			URLs:       []models.InfoboxURL{{Title: "Wolfram|Alpha", URL: site}},
		}
		out.Infoboxes = append(out.Infoboxes, box)
	}

	// The result list carries the same pods, primary first: after the search
	// layer's URL dedup the leading card is the actual answer.
	for _, pod := range wolframAlphaPodOrder(answer.Pods) {
		text := wolframAlphaPodText(pod)
		if text == "" {
			continue
		}
		title := engine.CleanSpace(pod.Title)
		if title == "" {
			title = "Result"
		}
		res := models.Result{
			URL:     site,
			Title:   fmt.Sprintf("%s — %s", title, query),
			Content: wolframAlphaClip(text, wolframAlphaSnippet),
			Engine:  w.Info().Name,
			Metadata: map[string]string{
				"pod":      title,
				"pod_id":   pod.ID,
				"question": query,
			},
		}
		if img := wolframAlphaPodImage(pod); img != "" {
			res.ImgSrc = img
		}
		out.Add(w.Info().Name, res)
	}

	return out, nil
}

// wolframAlphaRootName returns the local name of the document element, so the
// two possible roots (queryresult and error) can be told apart before decoding.
func wolframAlphaRootName(body []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := dec.Token()
		if err != nil {
			return ""
		}
		if start, ok := token.(xml.StartElement); ok {
			return start.Name.Local
		}
	}
}

// wolframAlphaPodOrder puts the primary pods first (Wolfram|Alpha flags the pod
// that answers the question), then the rest in document order.
func wolframAlphaPodOrder(pods []wolframAlphaPod) []wolframAlphaPod {
	ordered := make([]wolframAlphaPod, 0, len(pods))
	for _, pod := range pods {
		if pod.Primary == "true" {
			ordered = append(ordered, pod)
		}
	}
	for _, pod := range pods {
		if pod.Primary != "true" {
			ordered = append(ordered, pod)
		}
	}
	return ordered
}

// wolframAlphaPodText joins the plaintext of every subpod, falling back to the
// image description for the pods that only carry a picture.
func wolframAlphaPodText(pod wolframAlphaPod) string {
	var parts []string
	for _, sub := range pod.Subpods {
		if text := engine.CleanSpace(sub.Plaintext); text != "" {
			parts = append(parts, text)
			continue
		}
		if sub.Img != nil {
			if alt := engine.CleanSpace(sub.Img.Alt); alt != "" {
				parts = append(parts, alt)
			}
		}
	}
	return strings.Join(parts, " · ")
}

// wolframAlphaPodImage returns the first picture of a pod, which the UI shows
// next to the text.
func wolframAlphaPodImage(pod wolframAlphaPod) string {
	for _, sub := range pod.Subpods {
		if sub.Img != nil && strings.HasPrefix(sub.Img.Src, "http") {
			return sub.Img.Src
		}
	}
	return ""
}

// wolframAlphaInputURL builds the public page for a question.
func wolframAlphaInputURL(query string) string {
	u, err := url.Parse(wolframAlphaSiteURL)
	if err != nil || query == "" {
		return wolframAlphaSiteURL
	}
	u.RawQuery = url.Values{"i": {query}}.Encode()
	return u.String()
}

// wolframAlphaClip truncates on rune boundaries; the ellipsis counts against
// the budget.
func wolframAlphaClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
