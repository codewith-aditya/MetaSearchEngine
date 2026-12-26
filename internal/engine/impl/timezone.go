package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// timezone answers "time in tokyo" and "what time is it in berlin": one request
// to wttr.in's JSON endpoint (format=j1) supplies the place, the current
// temperature and the conditions; the local clock comes from the location's
// IANA zone, which the payload does not carry. Queries that do not ask for a
// time in a place opt out in Request, so the engine stays silent otherwise.
type timezone struct{ *engine.Base }

// timezoneEndpoint is the city page; wttr.in accepts a "+"-joined city in the
// path and answers with JSON when format=j1 is set.
const timezoneEndpoint = "https://wttr.in/"

func init() {
	engine.Register("timezone", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &timezone{Base: engine.NewBase(cfg, engine.Info{
			Name:       "timezone",
			Key:        "timezone",
			Shortcut:   "tz",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

// wttrValue is wttr.in's habit of wrapping scalars in {"value": ...}.
type wttrValue struct {
	Value string `json:"value"`
}

// wttrReport is the subset of format=j1 this engine reads.
type wttrReport struct {
	CurrentCondition []struct {
		TempC            string      `json:"temp_C"`
		TempF            string      `json:"temp_F"`
		FeelsLikeC       string      `json:"FeelsLikeC"`
		Humidity         string      `json:"humidity"`
		ObservationTime  string      `json:"observation_time"`
		LocalObsDateTime string      `json:"localObsDateTime"`
		WindSpeedKmph    string      `json:"windspeedKmph"`
		WindDir16Point   string      `json:"winddir16Point"`
		WeatherDesc      []wttrValue `json:"weatherDesc"`
		WeatherIconURL   []wttrValue `json:"weatherIconUrl"`
	} `json:"current_condition"`
	NearestArea []struct {
		AreaName  []wttrValue `json:"areaName"`
		Region    []wttrValue `json:"region"`
		Country   []wttrValue `json:"country"`
		Latitude  string      `json:"latitude"`
		Longitude string      `json:"longitude"`
	} `json:"nearest_area"`
	Weather []struct {
		Date      string `json:"date"`
		MaxTempC  string `json:"maxtempC"`
		MinTempC  string `json:"mintempC"`
		Astronomy []struct {
			Sunrise string `json:"sunrise"`
			Sunset  string `json:"sunset"`
		} `json:"astronomy"`
	} `json:"weather"`
}

// timezoneQuery matches "time in <place>", "what time is it in <place>",
// "what's the local time in <place>", "timezone of <place>". The filler words
// between "time" and the preposition are a closed list on purpose: it keeps
// ordinary searches ("python time in seconds", "time complexity in trees") out.
var timezoneQuery = regexp.MustCompile(`(?i)^\s*(?:(?:what|whats|what's)\s+)?` +
	`(?:is\s+it\s+|is\s+|it\s+is\s+|it's\s+)?(?:(?:the|a)\s+)?(?:(?:current|local|exact|actual)\s+)*` +
	`(?:time\s+zone|timezone|time|clock)` +
	`(?:\s+(?:is\s+it|is|now|there|right\s+now|at\s+the\s+moment))*` +
	`\s+(?:in|at|of|for|near)\s+(.+)$`)

// timezoneStopWords are locations that cannot be answered with a city page.
var timezoneStopWords = map[string]bool{
	"seconds": true, "second": true, "minutes": true, "minute": true,
	"hours": true, "hour": true, "days": true, "day": true, "weeks": true,
	"months": true, "years": true, "milliseconds": true, "ms": true,
	"the world": true, "world": true, "space": true, "the universe": true,
	"the past": true, "the future": true, "history": true, "zone": true,
	"zones": true, "time": true, "the time": true, "utc": true, "gmt": true,
}

// timezoneAliases covers city names whose IANA zone is spelled differently.
var timezoneAliases = map[string]string{
	"new york":         "America/New_York",
	"new york city":    "America/New_York",
	"nyc":              "America/New_York",
	"washington":       "America/New_York",
	"washington dc":    "America/New_York",
	"boston":           "America/New_York",
	"philadelphia":     "America/New_York",
	"atlanta":          "America/New_York",
	"miami":            "America/New_York",
	"los angeles":      "America/Los_Angeles",
	"la":               "America/Los_Angeles",
	"san francisco":    "America/Los_Angeles",
	"sf":               "America/Los_Angeles",
	"seattle":          "America/Los_Angeles",
	"las vegas":        "America/Los_Angeles",
	"san diego":        "America/Los_Angeles",
	"silicon valley":   "America/Los_Angeles",
	"mexico city":      "America/Mexico_City",
	"cdmx":             "America/Mexico_City",
	"sao paulo":        "America/Sao_Paulo",
	"rio de janeiro":   "America/Sao_Paulo",
	"rio":              "America/Sao_Paulo",
	"brasilia":         "America/Sao_Paulo",
	"buenos aires":     "America/Argentina/Buenos_Aires",
	"mumbai":           "Asia/Kolkata",
	"delhi":            "Asia/Kolkata",
	"new delhi":        "Asia/Kolkata",
	"bangalore":        "Asia/Kolkata",
	"bengaluru":        "Asia/Kolkata",
	"hyderabad":        "Asia/Kolkata",
	"chennai":          "Asia/Kolkata",
	"calcutta":         "Asia/Kolkata",
	"beijing":          "Asia/Shanghai",
	"shanghai":         "Asia/Shanghai",
	"shenzhen":         "Asia/Shanghai",
	"guangzhou":        "Asia/Shanghai",
	"osaka":            "Asia/Tokyo",
	"kyoto":            "Asia/Tokyo",
	"yokohama":         "Asia/Tokyo",
	"nagoya":           "Asia/Tokyo",
	"sapporo":          "Asia/Tokyo",
	"tel aviv":         "Asia/Jerusalem",
	"kuala lumpur":     "Asia/Kuala_Lumpur",
	"ho chi minh":      "Asia/Ho_Chi_Minh",
	"ho chi minh city": "Asia/Ho_Chi_Minh",
	"saigon":           "Asia/Ho_Chi_Minh",
	"st petersburg":    "Europe/Moscow",
	"saint petersburg": "Europe/Moscow",
	"munich":           "Europe/Berlin",
	"frankfurt":        "Europe/Berlin",
	"hamburg":          "Europe/Berlin",
	"cologne":          "Europe/Berlin",
	"stuttgart":        "Europe/Berlin",
	"zurich":           "Europe/Zurich",
	"geneva":           "Europe/Zurich",
	"barcelona":        "Europe/Madrid",
	"seville":          "Europe/Madrid",
	"milan":            "Europe/Rome",
	"naples":           "Europe/Rome",
	"turin":            "Europe/Rome",
	"florence":         "Europe/Rome",
	"venice":           "Europe/Rome",
	"manchester":       "Europe/London",
	"birmingham":       "Europe/London",
	"edinburgh":        "Europe/London",
	"glasgow":          "Europe/London",
	"liverpool":        "Europe/London",
	"leeds":            "Europe/London",
	"uk":               "Europe/London",
	"england":          "Europe/London",
	"scotland":         "Europe/London",
	"cape town":        "Africa/Johannesburg",
	"durban":           "Africa/Johannesburg",
	"pretoria":         "Africa/Johannesburg",
	"wellington":       "Pacific/Auckland",
	"christchurch":     "Pacific/Auckland",
}

// timezoneContinents are the parts of IANA zone names a bare city name is
// prefixed with, so "berlin" finds "Europe/Berlin" without a city table.
var timezoneContinents = []string{
	"Europe", "Asia", "Africa", "America", "Australia", "Pacific", "Indian", "Atlantic", "Arctic",
	"America/Argentina", "America/Indiana", "America/Kentucky", "America/North_Dakota",
}

// timezoneFillers are trailing words people add to the city.
var timezoneFillers = []string{
	"right now", "at the moment", "currently", "right now?", "now", "today", "please",
	"exactly", "local",
}

// Request opts out of anything that does not ask for the time in a place.
func (tz *timezone) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	city, ok := timezoneCity(q.Query)
	if !ok {
		return nil, nil
	}
	req := netx.NewRequest(http.MethodGet, timezoneEndpoint+url.QueryEscape(city)+"?format=j1")
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// Response turns the report into one answer plus one result linking to the
// wttr.in page of the city.
func (tz *timezone) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	city, ok := timezoneCity(q.Query)
	if !ok {
		return &engine.Results{}, nil
	}

	var report wttrReport
	if err := json.Unmarshal(resp.Body, &report); err != nil {
		return nil, fmt.Errorf("timezone: parse error: %w", err)
	}
	if len(report.CurrentCondition) == 0 {
		return nil, errors.New("timezone: wttr.in returned no current conditions")
	}
	current := report.CurrentCondition[0]

	area, region, country := "", "", ""
	if len(report.NearestArea) > 0 {
		area = wttrFirst(report.NearestArea[0].AreaName)
		region = wttrFirst(report.NearestArea[0].Region)
		country = wttrFirst(report.NearestArea[0].Country)
	}

	place := timezoneTitle(city)
	if country != "" {
		place += ", " + country
	}

	condition := wttrFirst(current.WeatherDesc)
	temp := current.TempC
	if temp == "" {
		temp = "?"
	}
	temperature := temp + " °C"
	if feels := current.FeelsLikeC; feels != "" && feels != temp {
		temperature += " (feels like " + feels + " °C)"
	}

	clock, zone := timezoneClock(current.LocalObsDateTime, city, region, area)

	answer := place + ": "
	if clock != "" {
		answer += "local time " + clock + ", "
	}
	answer += temperature
	if condition != "" {
		answer += ", " + strings.ToLower(condition)
	}
	answer += "."

	out := &engine.Results{Answers: []models.Answer{{
		Answer: answer,
		URL:    timezoneEndpoint + url.QueryEscape(city),
		Engine: tz.Info().Name,
	}}}

	content := []string{}
	if condition != "" {
		content = append(content, condition)
	}
	content = append(content, temperature)
	if humidity := current.Humidity; humidity != "" {
		content = append(content, "humidity "+humidity+"%")
	}
	if wind := strings.TrimSpace(current.WindSpeedKmph + " " + current.WindDir16Point); wind != "" {
		content = append(content, "wind "+wind+" km/h")
	}
	if clock != "" {
		location := zone
		if location == "" {
			location = city
		}
		content = append(content, "local time "+clock+" ("+location+")")
	}
	if len(report.Weather) > 0 {
		today := report.Weather[0]
		if today.MaxTempC != "" || today.MinTempC != "" {
			content = append(content, fmt.Sprintf("today %s to %s °C", today.MinTempC, today.MaxTempC))
		}
		if len(today.Astronomy) > 0 && today.Astronomy[0].Sunrise != "" {
			content = append(content, "sunrise "+today.Astronomy[0].Sunrise+", sunset "+today.Astronomy[0].Sunset)
		}
	}

	result := models.Result{
		URL:     timezoneEndpoint + url.QueryEscape(city),
		Title:   "Weather in " + place,
		Content: strings.Join(content, " | "),
	}
	if icon := wttrFirst(current.WeatherIconURL); icon != "" {
		result.ThumbnailSrc = icon
		result.ImgSrc = icon
	}
	out.Add(tz.Info().Name, result)

	return out, nil
}

// timezoneClock reports the local wall clock time, preferring the observation
// stamp the payload sometimes carries and falling back to the city's IANA zone.
func timezoneClock(localObservation, city, region, area string) (string, string) {
	if clock := timezoneParseObservation(localObservation); clock != "" {
		return clock, ""
	}
	location := timezoneLocation(city, region, area)
	if location == nil {
		return "", ""
	}
	now := time.Now().In(location)
	return now.Format("15:04 MST"), location.String()
}

// timezoneCity extracts the place name from a time question.
func timezoneCity(query string) (string, bool) {
	match := timezoneQuery.FindStringSubmatch(strings.TrimSpace(query))
	if match == nil {
		return "", false
	}
	city := strings.TrimSpace(match[1])
	city = strings.Trim(city, "?!.,;:\"'()")
	city = strings.Join(strings.Fields(city), " ")
	city = timezoneTrimFillers(city)
	if city == "" || len(city) > 60 || len(strings.Fields(city)) > 6 {
		return "", false
	}
	if timezoneStopWords[strings.ToLower(city)] {
		return "", false
	}
	return city, true
}

// timezoneTrimFillers removes trailing "right now", "today", ... .
func timezoneTrimFillers(city string) string {
	for changed := true; changed; {
		changed = false
		lower := strings.ToLower(city)
		for _, filler := range timezoneFillers {
			if strings.HasSuffix(lower, " "+filler) {
				city = strings.TrimSpace(city[:len(city)-len(filler)-1])
				changed = true
				break
			}
		}
	}
	return city
}

// timezoneLocation resolves a place onto an IANA zone, trying the query city
// first and the report's region/area names afterwards.
func timezoneLocation(names ...string) *time.Location {
	for _, name := range names {
		for _, zone := range timezoneZoneNames(name) {
			location, err := time.LoadLocation(zone)
			if err == nil {
				return location
			}
		}
	}
	return nil
}

// timezoneZoneNames lists the IANA zone names a place might be known by.
func timezoneZoneNames(place string) []string {
	key := strings.ToLower(strings.Join(strings.Fields(place), " "))
	if key == "" {
		return nil
	}
	if zone, ok := timezoneAliases[key]; ok {
		return []string{zone}
	}
	slug := timezoneSlug(key)
	if slug == "" {
		return nil
	}
	out := make([]string, 0, len(timezoneContinents))
	for _, continent := range timezoneContinents {
		out = append(out, continent+"/"+slug)
	}
	return out
}

// timezoneSlug turns "new york" into "New_York", the IANA spelling.
func timezoneSlug(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	for i, field := range fields {
		fields[i] = timezoneTitle(field)
	}
	slug := strings.Join(fields, "_")
	slug = strings.ReplaceAll(slug, "_City", "")
	return timezoneASCIISlug(slug)
}

// timezoneASCIISlug folds the accents IANA zone names do not carry.
func timezoneASCIISlug(slug string) string {
	return strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u",
		"ç", "c", "ñ", "n", "ý", "y", "š", "s", "ž", "z", "ł", "l", "ß", "ss",
	).Replace(slug)
}

// timezoneParseObservation reads wttr.in's localObsDateTime ("2026-12-27 03:06
// AM"), which older payloads carry; today's payload omits it.
func timezoneParseObservation(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02 3:04 PM", "2006-01-02 15:04", "3:04 PM", time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			if layout == "3:04 PM" {
				return value
			}
			return parsed.Format("15:04 MST")
		}
	}
	return ""
}

// timezoneTitle capitalises the first letter of every word of a place name.
func timezoneTitle(name string) string {
	fields := strings.Fields(name)
	for i, field := range fields {
		runes := []rune(strings.ToLower(field))
		if len(runes) == 0 {
			continue
		}
		runes[0] = unicode.ToUpper(runes[0])
		fields[i] = string(runes)
	}
	return strings.Join(fields, " ")
}

// wttrFirst returns the first {"value": ...} entry of a wttr.in list.
func wttrFirst(values []wttrValue) string {
	for _, value := range values {
		if text := strings.TrimSpace(value.Value); text != "" {
			return text
		}
	}
	return ""
}
