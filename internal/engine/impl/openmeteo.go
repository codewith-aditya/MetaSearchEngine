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

// openmeteo geocodes a place name through Open-Meteo's geocoding API, the same
// dataset its weather service uses (GeoNames). One GET returns up to ten
// candidates with their coordinates, the administrative hierarchy, the IANA
// time zone and the population — enough for a map category hit without a second
// call.
//
// Every result links to OpenStreetMap at the reported coordinates: the payload
// is about places, and a pin on a map is the page that answers "where". The
// service this engine talks to only serves the search, not the place.
type openmeteo struct{ *engine.Base }

const (
	// openmeteoSearchURL is the geocoding endpoint.
	openmeteoSearchURL = "https://geocoding-api.open-meteo.com/v1/search"
	// openmeteoCount is the number of candidates requested.
	openmeteoCount = 10
	// openmeteoSnippetRunes is the display budget, ellipsis included.
	openmeteoSnippetRunes = 300
	// openmeteoMapURL renders the coordinate permalink. A city fills the frame
	// at zoom 12; the geocoder also answers villages and districts, where a
	// tighter zoom would show a single street.
	openmeteoMapURL = "https://www.openstreetmap.org/?mlat=%s&mlon=%s#map=12/%s/%s"
)

func init() {
	engine.Register("openmeteo", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newOpenmeteoEngine(cfg), nil
	})
}

// newOpenmeteoEngine builds the engine with its default metadata. The test
// calls it directly, so it asserts the same Info the registry serves.
func newOpenmeteoEngine(cfg config.EngineConfig) *openmeteo {
	return &openmeteo{Base: engine.NewBase(cfg, engine.Info{
		Name:       "openmeteo",
		Key:        "openmeteo",
		Shortcut:   "meteo",
		Categories: engine.JoinCategories(models.CategoryMap),
		Paging:     false,
		Weight:     1.0,
	})}
}

// openmeteoAnswer is the envelope. results is absent when nothing matched, so
// an empty search is a decode of zero fields, not an error.
type openmeteoAnswer struct {
	Results []openmeteoPlace `json:"results"`
}

// openmeteoPlace is one candidate. Only the fields the snippet shows are
// decoded; ids of the parent divisions are dropped on purpose.
type openmeteoPlace struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
	Elevation   float64 `json:"elevation"`
	FeatureCode string  `json:"feature_code"`
	CountryCode string  `json:"country_code"`
	Timezone    string  `json:"timezone"`
	Population  int64   `json:"population"`
	Country     string  `json:"country"`
	Admin1      string  `json:"admin1"`
	Admin2      string  `json:"admin2"`
}

func (o *openmeteo) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > 1 {
		return nil, nil
	}

	name := engine.CleanSpace(q.Query)
	if name == "" {
		return nil, nil
	}

	args := url.Values{}
	args.Set("name", name)
	args.Set("count", strconv.Itoa(openmeteoCount))

	req := netx.NewRequest(http.MethodGet, openmeteoSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (o *openmeteo) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer openmeteoAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("openmeteo: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, place := range answer.Results {
		name := engine.CleanSpace(place.Name)
		if name == "" {
			continue
		}
		out.Add(o.Info().Name, models.Result{
			URL:     openmeteoLink(place),
			Title:   openmeteoTitle(place, name),
			Content: openmeteoContent(place, name),
		})
	}

	return out, nil
}

// openmeteoLink is the OSM permalink for the coordinates. The marker query
// parameters put a pin there; the fragment sets the zoom.
func openmeteoLink(place openmeteoPlace) string {
	lat := strconv.FormatFloat(place.Latitude, 'f', 5, 64)
	lon := strconv.FormatFloat(place.Longitude, 'f', 5, 64)
	return fmt.Sprintf(openmeteoMapURL, lat, lon, lat, lon)
}

// openmeteoTitle is the place with the country it sits in, which is what tells
// the ten candidates apart ("Berlin, Germany" and "Berlin, United States").
func openmeteoTitle(place openmeteoPlace, name string) string {
	country := engine.CleanSpace(place.Country)
	if country == "" || strings.EqualFold(country, name) {
		return name
	}
	return name + ", " + country
}

// openmeteoContent describes where the place is and what it is: the parent
// divisions, the GeoNames class, the coordinates, the time zone and the
// population, in that order, deduplicated and clipped to the display budget.
func openmeteoContent(place openmeteoPlace, name string) string {
	parts := make([]string, 0, 7)
	seen := make(map[string]struct{}, 7)
	add := func(value string) {
		value = engine.CleanSpace(value)
		if value == "" || strings.EqualFold(value, name) {
			return
		}
		key := strings.ToLower(value)
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		parts = append(parts, value)
	}

	add(place.Admin2)
	// admin1 of a city-state is usually "State of <city>": a line that repeats
	// the name is no information, so it is dropped instead of prefixed away.
	if !strings.Contains(strings.ToLower(engine.CleanSpace(place.Admin1)), strings.ToLower(name)) {
		add(place.Admin1)
	}
	add(place.Country)
	add(openmeteoFeature(place.FeatureCode))
	add(fmt.Sprintf("%.5f, %.5f", place.Latitude, place.Longitude))
	add(place.Timezone)
	if place.Population > 0 {
		add("population " + openmeteoThousands(place.Population))
	}

	return openmeteoClip(strings.Join(parts, " · "), openmeteoSnippetRunes)
}

// openmeteoFeature names the GeoNames feature class the candidate belongs to.
// The full code list is long; these are the classes a city search returns.
func openmeteoFeature(code string) string {
	code = strings.ToUpper(engine.CleanSpace(code))
	switch {
	case code == "PPLC":
		return "capital"
	case strings.HasPrefix(code, "PPLA"):
		return "administrative seat"
	case strings.HasPrefix(code, "PPL"):
		return "populated place"
	case strings.HasPrefix(code, "ADM1"):
		return "first-order administrative division"
	case strings.HasPrefix(code, "ADM2"):
		return "second-order administrative division"
	case strings.HasPrefix(code, "ADM"):
		return "administrative division"
	}
	return ""
}

// openmeteoThousands writes a population with the separators a reader expects
// ("3426354" → "3,426,354").
func openmeteoThousands(value int64) string {
	digits := strconv.FormatInt(value, 10)
	var out strings.Builder
	out.Grow(len(digits) + len(digits)/3)
	for i, digit := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteRune(digit)
	}
	return out.String()
}

// openmeteoClip truncates s to at most max runes, marking the cut.
func openmeteoClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
