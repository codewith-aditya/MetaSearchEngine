package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// openstreetmap geocodes through Nominatim, the OpenStreetMap search API. Every
// hit is a place with a display name, an administrative type and a coordinate
// pair, so the engine lands in the map category with a link to the OSM object.
//
// Nominatim's usage policy requires a descriptive User-Agent: the browser
// identities netx rotates are answered with a Varnish 629 page or "Access
// denied" (both observed live), while the agent below is served normally.
type openstreetmap struct{ *engine.Base }

func init() {
	engine.Register("openstreetmap", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &openstreetmap{Base: engine.NewBase(cfg, engine.Info{
			Name:       "openstreetmap",
			Key:        "openstreetmap",
			Shortcut:   "osm",
			Categories: engine.JoinCategories("map"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

// osmUA identifies the client as Nominatim's policy asks.
const osmUA = "metasucherengine/1.0 (+https://github.com/metasucherengine; metasearch engine; geocoder)"

// nominatimPlace is one entry of format=jsonv2&addressdetails=1. lat/lon are
// strings in that format, osm_id is a number.
type nominatimPlace struct {
	PlaceID     int64  `json:"place_id"`
	OSMType     string `json:"osm_type"`
	OSMID       int64  `json:"osm_id"`
	Lat         string `json:"lat"`
	Lon         string `json:"lon"`
	Category    string `json:"category"`
	Type        string `json:"type"`
	DisplayName string `json:"display_name"`
}

func (o *openstreetmap) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("format", "jsonv2")
	args.Set("addressdetails", "1")
	args.Set("limit", "10")

	req := netx.NewRequest(http.MethodGet, "https://nominatim.openstreetmap.org/search?"+args.Encode())
	req.SetHeader("User-Agent", osmUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// nominatimTitle shortens "Victoria, Australia" to "Victoria"; the full
// display name stays in the snippet.
func nominatimTitle(displayName string) string {
	name := engine.CleanSpace(displayName)
	if idx := strings.Index(name, ","); idx > 0 {
		return strings.TrimSpace(name[:idx])
	}
	return name
}

// nominatimURL points at the browsable object page. openstreetmap.org accepts
// only the spelled out form (relation/way/node); /R/62422 is a 404.
func nominatimURL(osmType string, osmID int64) string {
	if osmID == 0 {
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(osmType)) {
	case "node", "way", "relation":
		return "https://www.openstreetmap.org/" + strings.ToLower(strings.TrimSpace(osmType)) + "/" + strconv.FormatInt(osmID, 10)
	}
	return ""
}

func (o *openstreetmap) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := strings.TrimSpace(resp.Text())
	if body == "" {
		return nil, fmt.Errorf("openstreetmap: empty response")
	}
	// The endpoint answers policy rejections with plain text on a 200 in some
	// edge caches; report that instead of a JSON syntax error.
	if strings.HasPrefix(body, "Access denied") {
		return nil, fmt.Errorf("openstreetmap: access denied")
	}

	var places []nominatimPlace
	if err := json.Unmarshal([]byte(body), &places); err != nil {
		return nil, fmt.Errorf("openstreetmap: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, place := range places {
		link := nominatimURL(place.OSMType, place.OSMID)
		title := nominatimTitle(place.DisplayName)
		if link == "" || title == "" {
			continue
		}

		content := engine.CleanSpace(place.DisplayName)
		if kind := engine.FirstNonEmpty(place.Type, place.Category); kind != "" {
			content = strings.TrimSpace(content + " · " + kind)
		}
		if place.Lat != "" && place.Lon != "" {
			content = strings.TrimSpace(content + " · " + place.Lat + ", " + place.Lon)
		}

		out.Add(o.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: content,
		})
	}
	return out, nil
}
