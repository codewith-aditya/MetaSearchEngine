package plugin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// This file ports SearXNG's "time_zone" plugin: "time in tokyo" and
// "what time is it in berlin" get an answer instead of a result list.
//
// The lookup follows internal/engine/impl/timezone.go, which asks wttr.in for
// its JSON payload (format=j1): one request returns the current temperature,
// the conditions and — sometimes — the place's own wall clock. When that stamp
// is missing the clock is derived from the place's IANA zone, and when the zone
// is not derivable the answer is temperature only. It never reports a time it
// cannot justify.
//
// Unlike an engine this runs inside the answer pipeline, so the request is
// bounded by a 2s timeout of its own on top of the pipeline budget, and a
// failure is reported as an error (logged and skipped by Pipeline.Run) instead
// of being swallowed.

const (
	// defaultTimeZoneEndpoint is the city page; wttr.in takes a "+"-joined or
	// percent-encoded city in the path and answers with JSON when format=j1.
	defaultTimeZoneEndpoint = "https://wttr.in/"
	// timeZoneFetchTimeout bounds one lookup. The pipeline usually hands out
	// less; a shorter deadline in ctx wins over this one.
	timeZoneFetchTimeout = 2 * time.Second
)

// timeZonePlugin answers "time in <place>" from wttr.in.
type timeZonePlugin struct {
	client   *netx.Client
	endpoint string
}

// newTimeZonePlugin builds the production plugin on the configured HTTP client,
// so it shares netx's pool, cookies and browser headers with the engines.
func newTimeZonePlugin(cfg *config.Config) *timeZonePlugin {
	var opts config.Outgoing
	if cfg != nil {
		opts = cfg.Outgoing
	}
	return newTimeZonePluginFor(netx.NewClient(opts), defaultTimeZoneEndpoint)
}

// newTimeZonePluginFor builds a plugin against a given client and endpoint. The
// owner passes wttr.in; the tests pass an httptest server so they never touch
// the network.
func newTimeZonePluginFor(client *netx.Client, endpoint string) *timeZonePlugin {
	if !strings.HasSuffix(endpoint, "/") {
		endpoint += "/"
	}
	return &timeZonePlugin{client: client, endpoint: endpoint}
}

// Name is the settings key that enables the plugin.
func (tz *timeZonePlugin) Name() string { return "time_zone" }

// timeZoneScalar is wttr.in's habit of wrapping scalars in {"value": ...}.
type timeZoneScalar struct {
	Value string `json:"value"`
}

// timeZoneCurrent is the part of current_condition this plugin reads.
type timeZoneCurrent struct {
	TempC            string           `json:"temp_C"`
	FeelsLikeC       string           `json:"FeelsLikeC"`
	LocalObsDateTime string           `json:"localObsDateTime"`
	WeatherDesc      []timeZoneScalar `json:"weatherDesc"`
}

// timeZoneArea is the nearest_area block: the place wttr.in resolved to.
type timeZoneArea struct {
	AreaName []timeZoneScalar `json:"areaName"`
	Region   []timeZoneScalar `json:"region"`
	Country  []timeZoneScalar `json:"country"`
}

// timeZonePayload is the subset of format=j1 used here.
type timeZonePayload struct {
	CurrentCondition []timeZoneCurrent `json:"current_condition"`
	NearestArea      []timeZoneArea    `json:"nearest_area"`
}

// Answer looks the place up and returns one answer line: where, the local clock
// when known, the temperature and the conditions.
func (tz *timeZonePlugin) Answer(ctx context.Context, q Query) (*Answer, error) {
	city, ok := timeZoneCity(q.Text)
	if !ok {
		return nil, nil
	}

	// Inherit the caller's deadline, but never wait longer than 2s: a time
	// answer must not hold a search hostage.
	fetchCtx, cancel := context.WithTimeout(ctx, timeZoneFetchTimeout)
	defer cancel()

	req := netx.NewRequest(http.MethodGet, tz.endpoint+url.QueryEscape(city)+"?format=j1")
	req.SetHeader("Accept", "application/json")
	resp, err := tz.client.Do(fetchCtx, req)
	if err != nil {
		return nil, fmt.Errorf("time_zone: %w", err)
	}

	var payload timeZonePayload
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("time_zone: parse %s: %w", resp.URL, err)
	}
	if len(payload.CurrentCondition) == 0 {
		// wttr.in returns a reduced payload when it does not know the place.
		// Decline rather than invent a temperature.
		return nil, nil
	}
	current := payload.CurrentCondition[0]

	area, region, country := "", "", ""
	if len(payload.NearestArea) > 0 {
		area = timeZoneFirst(payload.NearestArea[0].AreaName)
		region = timeZoneFirst(payload.NearestArea[0].Region)
		country = timeZoneFirst(payload.NearestArea[0].Country)
	}

	now := q.Now
	if now.IsZero() {
		now = time.Now()
	}
	clock, _ := timeZoneClock(current.LocalObsDateTime, city, region, area, now)

	temp := strings.TrimSpace(current.TempC)
	if temp == "" {
		temp = "?"
	}
	temperature := temp + " °C"
	if feels := strings.TrimSpace(current.FeelsLikeC); feels != "" && feels != temp {
		temperature += " (feels like " + feels + " °C)"
	}

	var line strings.Builder
	line.WriteString(timeZoneTitle(city))
	if country != "" {
		line.WriteString(", " + country)
	}
	line.WriteString(": ")
	if clock != "" {
		line.WriteString("local time " + clock + ", ")
	}
	line.WriteString(temperature)
	if condition := timeZoneFirst(current.WeatherDesc); condition != "" {
		line.WriteString(", " + strings.ToLower(condition))
	}
	line.WriteString(".")

	return &Answer{Answers: []models.Answer{{
		Answer: line.String(),
		URL:    tz.endpoint + url.QueryEscape(city),
		Engine: tz.Name(),
	}}}, nil
}

// timeZoneQuery is the gate: the text has to start with a time phrase followed
// by a place. The filler words are a closed list on purpose, so ordinary
// searches ("time complexity in trees", "time to go") stay searches.
//
// Accepted: "time in tokyo", "what time is it in berlin", "what's the local
// time in new york", "current time in tokyo", "timezone of berlin", "the time
// at the airport" (a place name, however odd, is not the plugin's problem).
var timeZoneQuery = regexp.MustCompile(`(?i)^\s*` +
	`(?:(?:what|whats|what's|which)\s+(?:is\s+)?(?:it\s+)?)?` +
	`(?:(?:the|a)\s+)?` +
	`(?:(?:current|local|exact|actual)\s+)*` +
	`(?:time\s*zone|timezone|time|clock)` +
	`(?:\s+(?:is\s+it|is|now|right\s+now|there|at\s+the\s+moment))*` +
	`\s+(?:in|at|of|for|near)\s+(.+)$`)

// timeZoneStopWords are places that cannot be answered with a city page: units
// of time ("time in seconds"), and the phrases people use for a clock they
// already have.
var timeZoneStopWords = map[string]bool{
	"second": true, "seconds": true, "millisecond": true, "milliseconds": true,
	"minute": true, "minutes": true, "hour": true, "hours": true,
	"day": true, "days": true, "week": true, "weeks": true,
	"month": true, "months": true, "year": true, "years": true,
	"ms": true, "ns": true, "utc": true, "gmt": true,
	"the world": true, "the past": true, "the future": true,
	"the universe": true, "the internet": true, "the server": true,
}

// timeZoneRejectLead are first words that turn the remainder into a phrase or a
// possessive rather than a place ("time in a bottle", "time in my city"). "the"
// is absent on purpose: "the hague" and "the netherlands" are places.
var timeZoneRejectLead = map[string]bool{
	"a": true, "an": true,
	"my": true, "your": true, "our": true, "their": true, "his": true, "her": true,
	"this": true, "that": true, "these": true, "those": true,
	"which": true, "what": true, "how": true, "it": true,
}

// timeZoneFillers are trailing words people add to the place.
var timeZoneFillers = []string{
	"right now", "at the moment", "currently", "exactly", "local", "now", "today", "please",
}

// timeZoneCity extracts the place name from a time question.
func timeZoneCity(text string) (string, bool) {
	match := timeZoneQuery.FindStringSubmatch(strings.TrimSpace(text))
	if match == nil {
		return "", false
	}

	city := strings.TrimSpace(match[1])
	city = strings.Trim(city, "?!.,;:\"'()[]{}")
	city = strings.Join(strings.Fields(city), " ")
	city = timeZoneTrimFillers(city)
	if city == "" || len(city) > 60 || len(strings.Fields(city)) > 6 {
		return "", false
	}
	// A place name carries no digits; "time in 5 minutes" is not a place.
	if strings.ContainsAny(city, "0123456789") {
		return "", false
	}

	lower := strings.ToLower(city)
	if timeZoneStopWords[lower] {
		return "", false
	}
	lead, _, _ := strings.Cut(lower, " ")
	if timeZoneRejectLead[lead] {
		return "", false
	}
	return city, true
}

// timeZoneTrimFillers removes trailing "right now", "today", ... from a place.
func timeZoneTrimFillers(city string) string {
	for changed := true; changed; {
		changed = false
		lower := strings.ToLower(city)
		for _, filler := range timeZoneFillers {
			if lower == filler {
				return ""
			}
			if strings.HasSuffix(lower, " "+filler) {
				city = strings.TrimSpace(city[:len(city)-len(filler)-1])
				changed = true
				break
			}
		}
	}
	return city
}

// timeZoneClock reports the wall clock at the place: the observation stamp
// wttr.in attaches is already local to it, otherwise the IANA zone derived from
// the name and the injected clock are used. The second return value is the zone
// name, empty when the time came from the payload.
func timeZoneClock(observed, city, region, area string, now time.Time) (string, string) {
	if clock := timeZoneParseObserved(observed); clock != "" {
		return clock, ""
	}
	location := timeZoneLocation(city, region, area)
	if location == nil {
		return "", ""
	}
	return now.In(location).Format("15:04 MST"), location.String()
}

// timeZoneParseObserved reads wttr.in's localObsDateTime ("2026-12-27 03:06
// AM"), the only field of the payload that carries the place's own clock.
func timeZoneParseObserved(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02 3:04 PM", "2006-01-02 15:04", time.RFC3339} {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.Format("15:04")
		}
	}
	return ""
}

// timeZoneFirst returns the first non-empty {"value": ...} entry of a list.
func timeZoneFirst(values []timeZoneScalar) string {
	for _, value := range values {
		if text := strings.TrimSpace(value.Value); text != "" {
			return text
		}
	}
	return ""
}

// timeZoneAliases covers the city names whose IANA zone is spelled differently
// from the city, which is what the probing below relies on.
var timeZoneAliases = map[string]string{
	"new york": "America/New_York", "new york city": "America/New_York", "nyc": "America/New_York",
	"washington": "America/New_York", "washington dc": "America/New_York", "boston": "America/New_York",
	"philadelphia": "America/New_York", "atlanta": "America/New_York", "miami": "America/New_York",
	"los angeles": "America/Los_Angeles", "la": "America/Los_Angeles", "sf": "America/Los_Angeles",
	"san francisco": "America/Los_Angeles", "seattle": "America/Los_Angeles",
	"las vegas": "America/Los_Angeles", "silicon valley": "America/Los_Angeles",
	"cdmx": "America/Mexico_City", "rio": "America/Sao_Paulo", "rio de janeiro": "America/Sao_Paulo",
	"hawaii": "Pacific/Honolulu", "mumbai": "Asia/Kolkata", "bombay": "Asia/Kolkata",
	"delhi": "Asia/Kolkata", "new delhi": "Asia/Kolkata", "bangalore": "Asia/Kolkata",
	"bengaluru": "Asia/Kolkata", "chennai": "Asia/Kolkata", "calcutta": "Asia/Kolkata",
	"kolkata": "Asia/Kolkata", "beijing": "Asia/Shanghai", "peking": "Asia/Shanghai",
	"shenzhen": "Asia/Shanghai", "guangzhou": "Asia/Shanghai", "osaka": "Asia/Tokyo",
	"kyoto": "Asia/Tokyo", "yokohama": "Asia/Tokyo", "nagoya": "Asia/Tokyo", "sapporo": "Asia/Tokyo",
	"tel aviv": "Asia/Jerusalem", "saigon": "Asia/Ho_Chi_Minh", "doha": "Asia/Qatar",
	"cape town": "Africa/Johannesburg", "durban": "Africa/Johannesburg", "pretoria": "Africa/Johannesburg",
	"munich": "Europe/Berlin", "frankfurt": "Europe/Berlin", "hamburg": "Europe/Berlin",
	"cologne": "Europe/Berlin", "stuttgart": "Europe/Berlin", "geneva": "Europe/Zurich",
	"milan": "Europe/Rome", "naples": "Europe/Rome", "turin": "Europe/Rome", "florence": "Europe/Rome",
	"venice": "Europe/Rome", "barcelona": "Europe/Madrid", "seville": "Europe/Madrid",
	"manchester": "Europe/London", "birmingham": "Europe/London", "edinburgh": "Europe/London",
	"glasgow": "Europe/London", "liverpool": "Europe/London", "leeds": "Europe/London",
	"uk": "Europe/London", "england": "Europe/London", "scotland": "Europe/London",
	"wellington": "Pacific/Auckland", "christchurch": "Pacific/Auckland",
}

// timeZoneContinents are the parts of IANA zone names a bare city name is tried
// with, so "berlin" finds "Europe/Berlin" and "chicago" finds
// "America/Chicago" without a city table.
var timeZoneContinents = []string{
	"Europe", "Asia", "Africa", "America", "Australia", "Pacific", "Indian", "Atlantic", "Arctic",
	"America/Argentina", "America/Indiana", "America/Kentucky", "America/North_Dakota",
}

// timeZoneLocation resolves a place onto an IANA zone, trying the query city
// first and the report's region/area names afterwards.
func timeZoneLocation(names ...string) *time.Location {
	for _, name := range names {
		for _, zone := range timeZoneZoneNames(name) {
			if location, err := time.LoadLocation(zone); err == nil {
				return location
			}
		}
	}
	return nil
}

// timeZoneZoneNames lists the IANA zone names a place might be known by.
func timeZoneZoneNames(place string) []string {
	key := strings.ToLower(strings.Join(strings.Fields(place), " "))
	if key == "" {
		return nil
	}
	if zone, ok := timeZoneAliases[key]; ok {
		return []string{zone}
	}
	slug := timeZoneSlug(key)
	if slug == "" {
		return nil
	}
	out := make([]string, 0, len(timeZoneContinents))
	for _, continent := range timeZoneContinents {
		out = append(out, continent+"/"+slug)
	}
	return out
}

// timeZoneSlug turns "new york" into "New_York", the IANA spelling.
func timeZoneSlug(name string) string {
	fields := strings.Fields(name)
	if len(fields) == 0 {
		return ""
	}
	for i, field := range fields {
		fields[i] = timeZoneTitle(field)
	}
	slug := strings.Join(fields, "_")
	return timeZoneFold(strings.ReplaceAll(slug, "_City", ""))
}

// timeZoneFold removes the accents IANA zone names do not carry, so
// "São Paulo" still finds America/Sao_Paulo.
func timeZoneFold(slug string) string {
	return strings.NewReplacer(
		"á", "a", "à", "a", "â", "a", "ã", "a", "ä", "a", "å", "a",
		"é", "e", "è", "e", "ê", "e", "ë", "e",
		"í", "i", "ì", "i", "î", "i", "ï", "i",
		"ó", "o", "ò", "o", "ô", "o", "õ", "o", "ö", "o", "ø", "o",
		"ú", "u", "ù", "u", "û", "u", "ü", "u",
		"ç", "c", "ñ", "n", "ý", "y", "š", "s", "ž", "z", "ł", "l", "ß", "ss",
	).Replace(slug)
}

// timeZoneTitle capitalises the first letter of every word of a place name.
func timeZoneTitle(name string) string {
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
