package impl

import (
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// timezoneFixtureEndpoint is where the saved response came from: the live
// wttr.in JSON report for "tokyo".
const timezoneFixtureEndpoint = "https://wttr.in/tokyo?format=j1"

func timezoneTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "timezone", Engine: "timezone"})
	if err != nil {
		t.Fatalf("engine.New(timezone): %v", err)
	}
	return eng
}

func TestTimezoneRequest(t *testing.T) {
	cases := map[string]string{
		"time in tokyo":                     "https://wttr.in/tokyo?format=j1",
		"what time is it in berlin":         "https://wttr.in/berlin?format=j1",
		"what's the local time in new york": "https://wttr.in/new+york?format=j1",
		"current time in sao paulo":         "https://wttr.in/sao+paulo?format=j1",
		"timezone of lisbon":                "https://wttr.in/lisbon?format=j1",
		"time at london right now":          "https://wttr.in/london?format=j1",
	}
	eng := timezoneTestEngine(t)

	for query, want := range cases {
		t.Run(query, func(t *testing.T) {
			req, err := eng.Request(context.Background(), &models.SearchQuery{Query: query, PageNo: 1})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req == nil {
				t.Fatalf("Request skipped %q", query)
			}
			if req.URL != want {
				t.Errorf("URL = %q, want %q", req.URL, want)
			}
		})
	}
}

func TestTimezoneRequestOptsOut(t *testing.T) {
	queries := []string{
		"golang",
		"python time in seconds",
		"time complexity in algorithms",
		"what time is it",
		"time in utc",
		"timer in go",
		"time machine",
	}
	eng := timezoneTestEngine(t)

	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			req, err := eng.Request(context.Background(), &models.SearchQuery{Query: query, PageNo: 1})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req != nil {
				t.Fatalf("Request built %q for a non time question, want (nil, nil)", req.URL)
			}
		})
	}
}

func TestTimezoneCity(t *testing.T) {
	cases := map[string]string{
		"time in tokyo":                       "tokyo",
		"what time is it in berlin":           "berlin",
		"what is the time in paris":           "paris",
		"what's the time in new york city":    "new york city",
		"time in tokyo japan":                 "tokyo japan",
		"is it time in rome":                  "rome",
		"timezone in munich at the moment":    "munich",
		"what time is it right now in sydney": "sydney",
	}
	for query, want := range cases {
		got, ok := timezoneCity(query)
		if !ok {
			t.Errorf("timezoneCity(%q) did not match, want %q", query, want)
			continue
		}
		if got != want {
			t.Errorf("timezoneCity(%q) = %q, want %q", query, got, want)
		}
	}
}

func TestTimezoneResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/timezone.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := timezoneTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: timezoneFixtureEndpoint}

	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "time in tokyo", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	if len(res.Answers) != 1 {
		t.Fatalf("got %d answers, want exactly 1: %+v", len(res.Answers), res.Answers)
	}
	answer := res.Answers[0]
	if answer.Engine != "timezone" {
		t.Errorf("answer engine = %q, want timezone", answer.Engine)
	}
	for _, want := range []string{"Tokyo", "9 °C", "Japan"} {
		if !strings.Contains(answer.Answer, want) {
			t.Errorf("answer %q is missing %q", answer.Answer, want)
		}
	}
	if answer.URL != "https://wttr.in/tokyo" {
		t.Errorf("answer URL = %q, want the city page", answer.URL)
	}

	// The saved payload carries no local clock, so the time comes from the IANA
	// zone; skip the assertion where the machine has no tz database.
	if timezoneLocation("tokyo") != nil {
		if !strings.Contains(answer.Answer, "local time") {
			t.Errorf("answer %q is missing the local time", answer.Answer)
		}
		if !regexp.MustCompile(`local time \d\d:\d\d`).MatchString(answer.Answer) {
			t.Errorf("answer %q carries no HH:MM clock", answer.Answer)
		}
	} else {
		t.Log("no tz database on this machine: local time is omitted")
		if strings.Contains(answer.Answer, "local time") {
			t.Errorf("answer %q claims a local time without a zone", answer.Answer)
		}
	}

	if len(res.Results) != 1 {
		t.Fatalf("got %d results, want exactly 1", len(res.Results))
	}
	result := res.Results[0]
	if result.URL != "https://wttr.in/tokyo" || !strings.HasPrefix(result.URL, "http") {
		t.Errorf("result URL = %q, want https://wttr.in/tokyo", result.URL)
	}
	if !strings.HasPrefix(result.Title, "Weather in Tokyo") {
		t.Errorf("result title = %q, want a weather title", result.Title)
	}
	if strings.TrimSpace(result.Content) == "" {
		t.Error("result content is empty")
	}
	if !strings.HasPrefix(result.ThumbnailSrc, "http") {
		t.Errorf("result thumbnail = %q, want the wttr.in icon", result.ThumbnailSrc)
	}
}

func TestTimezoneResponseLocalObservation(t *testing.T) {
	// Older wttr.in payloads carry the local observation stamp; it wins over
	// the zone lookup when present.
	const payload = `{"current_condition":[{"temp_C":"4","FeelsLikeC":"1","humidity":"80",
		"localObsDateTime":"2026-12-27 03:06 AM","weatherDesc":[{"value":"Light rain"}]}],
		"nearest_area":[{"areaName":[{"value":"Berlin"}],"region":[{"value":"Berlin"}],
		"country":[{"value":"Germany"}]}],"weather":[{"maxtempC":"6","mintempC":"2"}]}`

	eng := timezoneTestEngine(t)
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wttr.in/berlin?format=j1",
		Body:       []byte(payload),
	}, &models.SearchQuery{Query: "what time is it in berlin"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Answers) != 1 {
		t.Fatalf("got %d answers, want 1", len(res.Answers))
	}
	if got := res.Answers[0].Answer; !strings.Contains(got, "03:06") {
		t.Errorf("answer = %q, want the local observation clock 03:06", got)
	}
}

func TestTimezoneResponseRejectsEmptyPayload(t *testing.T) {
	eng := timezoneTestEngine(t)
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://wttr.in/nowhere?format=j1",
		Body:       []byte(`{"current_condition":[],"nearest_area":[]}`),
	}, &models.SearchQuery{Query: "time in nowhere"}); err == nil {
		t.Fatal("Response accepted a payload without current conditions")
	}
}

func TestTimezoneLocation(t *testing.T) {
	if timezoneLocation("tokyo") == nil {
		t.Skip("no tz database on this machine")
	}
	cases := map[string]string{
		"tokyo":     "Asia/Tokyo",
		"berlin":    "Europe/Berlin",
		"london":    "Europe/London",
		"new york":  "America/New_York",
		"mumbai":    "Asia/Kolkata",
		"sao paulo": "America/Sao_Paulo",
		"sydney":    "Australia/Sydney",
		"osaka":     "Asia/Tokyo",
	}
	for city, want := range cases {
		location := timezoneLocation(city)
		if location == nil {
			t.Errorf("timezoneLocation(%q) = nil, want %q", city, want)
			continue
		}
		if got := location.String(); got != want {
			t.Errorf("timezoneLocation(%q) = %q, want %q", city, got, want)
		}
	}
	if location := timezoneLocation("not a real place at all"); location != nil {
		t.Errorf("timezoneLocation(unknown) = %q, want nil", location)
	}
}
