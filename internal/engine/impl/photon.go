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

// photon queries photon.komoot.io, an OpenStreetMap geocoder that answers with
// GeoJSON: features[] carrying geometry.coordinates as [lon, lat] and a flat
// bag of address properties. It is a map category engine, so every hit links
// back to the OSM object it came from.
type photon struct{ *engine.Base }

func init() {
	engine.Register("photon", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &photon{Base: engine.NewBase(cfg, engine.Info{
			Name:       "photon",
			Key:        "photon",
			Shortcut:   "ph",
			Categories: engine.JoinCategories("map"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

// photonProps is the properties object of a photon feature. osm_type is the
// one letter OSM class and osm_id the object id; both are absent for
// interpolated addresses.
type photonProps struct {
	OSMType     string `json:"osm_type"`
	OSMID       int64  `json:"osm_id"`
	Name        string `json:"name"`
	HouseNumber string `json:"housenumber"`
	Street      string `json:"street"`
	Locality    string `json:"locality"`
	District    string `json:"district"`
	City        string `json:"city"`
	County      string `json:"county"`
	State       string `json:"state"`
	Postcode    string `json:"postcode"`
	Country     string `json:"country"`
	Type        string `json:"type"`
	OSMValue    string `json:"osm_value"`
}

// photonAPI is the GeoJSON envelope.
type photonAPI struct {
	Features []struct {
		Geometry struct {
			Type        string    `json:"type"`
			Coordinates []float64 `json:"coordinates"`
		} `json:"geometry"`
		Properties photonProps `json:"properties"`
	} `json:"features"`
}

func (p *photon) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("limit", "10")

	req := netx.NewRequest(http.MethodGet, "https://photon.komoot.io/api/?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// photonTitle prefers the object name and falls back through the address parts
// so a result always has a heading.
func photonTitle(props photonProps) string {
	if name := engine.CleanSpace(props.Name); name != "" {
		return name
	}
	if street := engine.CleanSpace(props.HouseNumber + " " + props.Street); street != "" {
		return street
	}
	for _, candidate := range []string{props.City, props.Locality, props.District, props.Country, props.Type, props.OSMValue} {
		if value := engine.CleanSpace(candidate); value != "" {
			return value
		}
	}
	return ""
}

// photonURL builds the browsable OSM object page. Photon reports osm_type as
// R/W/N and openstreetmap.org only accepts the spelled out form (/R/62422 is a
// 404, /relation/62422 is 200), so the letter is expanded. Features without an
// OSM id fall back to a coordinate permalink.
func photonURL(props photonProps, lat, lon float64, hasCoords bool) string {
	id := strconv.FormatInt(props.OSMID, 10)
	if props.OSMID > 0 {
		switch strings.ToUpper(strings.TrimSpace(props.OSMType)) {
		case "N", "NODE":
			return "https://www.openstreetmap.org/node/" + id
		case "W", "WAY":
			return "https://www.openstreetmap.org/way/" + id
		case "R", "RELATION":
			return "https://www.openstreetmap.org/relation/" + id
		}
	}
	if hasCoords {
		return fmt.Sprintf("https://www.openstreetmap.org/#map=17/%.5f/%.5f", lat, lon)
	}
	return ""
}

// photonContent describes where the place is: address parts first, then the
// coordinate pair, which is what makes a map result useful in a text list.
func photonContent(props photonProps, lat, lon float64, hasCoords bool) string {
	parts := make([]string, 0, 9)
	seen := make(map[string]struct{}, 9)
	add := func(value string) {
		value = engine.CleanSpace(value)
		if value == "" {
			return
		}
		key := strings.ToLower(value)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		parts = append(parts, value)
	}

	add(props.HouseNumber + " " + props.Street)
	add(props.Locality)
	add(props.District)
	add(props.City)
	add(props.County)
	add(props.State)
	add(props.Postcode)
	add(props.Country)
	if len(parts) == 0 {
		add(props.Type)
		add(props.OSMValue)
	}
	if hasCoords {
		add(fmt.Sprintf("%.5f, %.5f", lat, lon))
	}
	return strings.Join(parts, " · ")
}

func (p *photon) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api photonAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("photon: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, feature := range api.Features {
		props := feature.Properties
		// coordinates are [lon, lat] per GeoJSON.
		lon, lat, hasCoords := 0.0, 0.0, len(feature.Geometry.Coordinates) >= 2
		if hasCoords {
			lon = feature.Geometry.Coordinates[0]
			lat = feature.Geometry.Coordinates[1]
		}

		link := photonURL(props, lat, lon, hasCoords)
		title := photonTitle(props)
		if link == "" || title == "" {
			continue
		}

		out.Add(p.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: photonContent(props, lat, lon, hasCoords),
		})
	}
	return out, nil
}
