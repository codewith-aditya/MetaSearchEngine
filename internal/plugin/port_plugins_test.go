package plugin

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ---------------------------------------------------------------------------
// hostnames
// ---------------------------------------------------------------------------

func TestHostnamesRewrite(t *testing.T) {
	p := newHostnamesPlugin([]HostnamesRule{
		{From: "example.com", To: "www.example.com"},
		{From: "*.wild.test", To: "wild.test"},
		{From: "UPPER.Test", To: "lower.test"},
		{From: "https://Pasted.Example:8443/Some/Path?x=1", To: "canonical.example"},
	})

	cases := []struct{ name, in, want string }{
		{"exact host", "https://example.com/page?q=1", "https://www.example.com/page?q=1"},
		{"exact host is not a suffix", "https://sub.example.com/page", "https://sub.example.com/page"},
		{"wildcard subdomain", "https://m.wild.test/a", "https://wild.test/a"},
		{"wildcard deep subdomain", "https://a.b.wild.test/", "https://wild.test/"},
		{"wildcard leaves the bare suffix alone", "https://wild.test/x", "https://wild.test/x"},
		{"wildcard is label bounded", "https://notwild.test/x", "https://notwild.test/x"},
		{"host matching is case-insensitive", "https://EXAMPLE.COM/Upper", "https://www.example.com/Upper"},
		{"rule matching is case-insensitive", "https://upper.test/x", "https://lower.test/x"},
		{"port is preserved", "http://example.com:8080/x", "http://www.example.com:8080/x"},
		{"rule written as a URL", "https://pasted.example/page", "https://canonical.example/page"},
		{"other hosts untouched", "https://other.test/x", "https://other.test/x"},
		{"non-http scheme untouched", "ftp://example.com/file", "ftp://example.com/file"},
		{"empty url untouched", "", ""},
		{"non-url untouched", "not a url", "not a url"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := &models.Result{URL: tc.in, Title: "t"}
			p.Rewrite(res)
			if res.URL != tc.want {
				t.Fatalf("Rewrite(%q) = %q, want %q", tc.in, res.URL, tc.want)
			}
		})
	}
}

func TestHostnamesRewriteFillsParsedURL(t *testing.T) {
	p := newHostnamesPlugin([]HostnamesRule{{From: "example.com", To: "www.example.com"}})
	res := &models.Result{URL: "https://example.com/a/b"}
	p.Rewrite(res)

	// PrettyURL drops the "www." prefix on purpose; ParsedURL keeps the host.
	if res.PrettyURL != "example.com/a/b" {
		t.Fatalf("PrettyURL = %q, want %q", res.PrettyURL, "example.com/a/b")
	}
	if len(res.ParsedURL) != 5 || res.ParsedURL[1] != "www.example.com" {
		t.Fatalf("ParsedURL = %v, want host www.example.com", res.ParsedURL)
	}
}

func TestHostnamesRewriteAlreadyCanonical(t *testing.T) {
	p := newHostnamesPlugin([]HostnamesRule{{From: "*.example.com", To: "www.example.com"}})
	res := &models.Result{URL: "https://www.example.com/x"}
	p.Rewrite(res)
	if res.URL != "https://www.example.com/x" {
		t.Fatalf("a canonical host must be left alone, got %q", res.URL)
	}
}

func TestHostnamesFirstMatchWins(t *testing.T) {
	p := newHostnamesPlugin([]HostnamesRule{
		{From: "m.example.com", To: "mobile.example.com"},
		{From: "*.example.com", To: "www.example.com"},
	})

	res := &models.Result{URL: "https://m.example.com/x"}
	p.Rewrite(res)
	if res.URL != "https://mobile.example.com/x" {
		t.Fatalf("exact rule must win over the wildcard, got %q", res.URL)
	}

	other := &models.Result{URL: "https://a.example.com/x"}
	p.Rewrite(other)
	if other.URL != "https://www.example.com/x" {
		t.Fatalf("wildcard must still apply, got %q", other.URL)
	}
}

func TestHostnamesDropsMalformedRules(t *testing.T) {
	p := newHostnamesPlugin([]HostnamesRule{
		{From: "", To: "www.example.com"},
		{From: "*", To: "www.example.com"},
		{From: "a.*.com", To: "www.example.com"},
		{From: "ok.test", To: ""},
		{From: "bad host", To: "www.example.com"},
	})
	if len(p.rules) != 0 {
		t.Fatalf("expected no usable rules, got %+v", p.rules)
	}

	// A malformed table must never rewrite anything, and must never panic.
	res := &models.Result{URL: "https://anything.test/x"}
	p.Rewrite(res)
	if res.URL != "https://anything.test/x" {
		t.Fatalf("malformed rules rewrote a URL: %q", res.URL)
	}
}

func TestHostnamesRewriteNilSafety(t *testing.T) {
	var nilPlugin *hostnamesPlugin
	// Neither a nil plugin nor a nil result may panic: both happen when the
	// owner wires Rewrite into the result pipeline.
	nilPlugin.Rewrite(&models.Result{URL: "https://example.com"})
	newHostnamesPlugin(DefaultHostnameRules()).Rewrite(nil)
}

func TestHostnamesDefaultRules(t *testing.T) {
	p := newHostnamesPlugin(defaultHostnameRules())

	cases := map[string]string{
		"https://youtube.com/watch?v=abc":        "https://www.youtube-nocookie.com/watch?v=abc",
		"https://m.youtube.com/watch?v=abc":      "https://www.youtube-nocookie.com/watch?v=abc",
		"https://music.youtube.com/watch?v=abc":  "https://www.youtube-nocookie.com/watch?v=abc",
		"https://youtube-nocookie.com/embed/abc": "https://www.youtube-nocookie.com/embed/abc",
		"https://example.com/watch":              "https://example.com/watch",
	}
	for in, want := range cases {
		res := &models.Result{URL: in}
		p.Rewrite(res)
		if res.URL != want {
			t.Fatalf("Rewrite(%q) = %q, want %q", in, res.URL, want)
		}
	}

	// DefaultHostnameRules hands out a copy: mutating it must not change the
	// table the plugin was built from.
	rules := DefaultHostnameRules()
	if len(rules) == 0 {
		t.Fatal("DefaultHostnameRules returned nothing")
	}
	rules[0].To = "evil.example"
	again := DefaultHostnameRules()
	if again[0].To == "evil.example" {
		t.Fatal("DefaultHostnameRules shares its backing table with the plugin")
	}
}

func TestNewHostnameRewriter(t *testing.T) {
	// The exported constructor is what internal/plugins wires in; it must have
	// the Replacer signature and the same behaviour as the plugin method.
	var rewrite func(*models.Result) = NewHostnameRewriter([]HostnamesRule{
		{From: "youtube.com", To: "www.youtube-nocookie.com"},
	})
	res := &models.Result{URL: "https://youtube.com/watch?v=abc"}
	rewrite(res)
	if res.URL != "https://www.youtube-nocookie.com/watch?v=abc" {
		t.Fatalf("rewriter left %q", res.URL)
	}

	// An empty table is a no-op, not a panic.
	NewHostnameRewriter(nil)(&models.Result{URL: "https://youtube.com/x"})
}

func TestHostnamesPluginDeclines(t *testing.T) {
	p := newHostnamesPlugin(DefaultHostnameRules())
	if p.Name() != "hostnames" {
		t.Fatalf("Name() = %q, want %q", p.Name(), "hostnames")
	}
	for _, text := range []string{"", "golang", "https://example.com", "what time is it in berlin"} {
		answer, err := p.Answer(context.Background(), Query{Text: text})
		if err != nil {
			t.Fatalf("Answer(%q) returned an error: %v", text, err)
		}
		if answer != nil {
			t.Fatalf("Answer(%q) = %+v, want nil", text, answer)
		}
	}
}

// ---------------------------------------------------------------------------
// oa_doi_rewrite
// ---------------------------------------------------------------------------

func TestOADoiExtraction(t *testing.T) {
	valid := []struct{ in, want string }{
		{"https://doi.org/10.1234/abc.def", "10.1234/abc.def"},
		{"doi:10.1000/xyz123", "10.1000/xyz123"},
		{"DOI: 10.1038/nphys1170", "10.1038/nphys1170"},
		{"http://dx.doi.org/10.5555/123(456)", "10.5555/123(456)"},
		{"see 10.1234/abc-1_2.3.", "10.1234/abc-1_2.3"},
		{"10.1234/abc?q=1", "10.1234/abc"},
		{"10.12345/abc;v2", "10.12345/abc;v2"},
		{"doi:10.1234/abc)", "10.1234/abc"},
		{"10.123456789/abc", "10.123456789/abc"}, // 9 digits is the longest registrant code
		{"10.1234/abc news?", "10.1234/abc"},
	}
	for _, tc := range valid {
		got, ok := oaDoiExtract(tc.in)
		if !ok {
			t.Fatalf("oaDoiExtract(%q) declined, want %q", tc.in, tc.want)
		}
		if got != tc.want {
			t.Fatalf("oaDoiExtract(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"no doi here",
		"10.123/abc",        // registrant code too short
		"10.1234/",          // no suffix
		"10.1234",           // no slash
		"10.1234567890/abc", // registrant code too long
		"doi:",              // no DOI at all
		"https://doi.org/",  // resolver without a DOI
		"10.1234/...",       // suffix without an identifier
		"1234/abc",          // missing the "10." prefix
		"time in tokyo",     // unrelated
	}
	for _, in := range invalid {
		if got, ok := oaDoiExtract(in); ok {
			t.Fatalf("oaDoiExtract(%q) = %q, want a decline", in, got)
		}
	}
}

func TestOADoiAnswer(t *testing.T) {
	p := newOADoiPlugin()
	if p.Name() != "oa_doi_rewrite" {
		t.Fatalf("Name() = %q, want %q", p.Name(), "oa_doi_rewrite")
	}

	answer, err := p.Answer(context.Background(), Query{Text: "doi:10.1038/nphys1170"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("expected one answer, got %+v", answer)
	}

	const wantURL = "https://doi.org/10.1038/nphys1170"
	const wantLine = "Open access lookup: " + wantURL

	got := answer.Answers[0]
	if got.Answer != wantLine {
		t.Fatalf("answer = %q, want %q", got.Answer, wantLine)
	}
	if got.URL != wantURL {
		t.Fatalf("answer URL = %q, want %q", got.URL, wantURL)
	}
	if got.Engine != "oa_doi_rewrite" {
		t.Fatalf("answer engine = %q, want %q", got.Engine, "oa_doi_rewrite")
	}
	if answer.Suggestion != wantURL {
		t.Fatalf("suggestion = %q, want %q", answer.Suggestion, wantURL)
	}
	if len(answer.Results) != 0 || len(answer.Infoboxes) != 0 {
		t.Fatalf("the plugin must not invent results or infoboxes: %+v", answer)
	}
	if answer.IsEmpty() {
		t.Fatal("the answer reports itself as empty")
	}
}

func TestOADoiDeclines(t *testing.T) {
	p := newOADoiPlugin()
	for _, text := range []string{"", "golang", "doi:", "10.123/abc", "what time is it in berlin"} {
		answer, err := p.Answer(context.Background(), Query{Text: text})
		if err != nil {
			t.Fatalf("Answer(%q) returned an error: %v", text, err)
		}
		if answer != nil {
			t.Fatalf("Answer(%q) = %+v, want nil", text, answer)
		}
	}
}

// ---------------------------------------------------------------------------
// time_zone
// ---------------------------------------------------------------------------

// timeZoneFixture is a trimmed wttr.in format=j1 payload, the same shape the
// timezone engine reads: the observation stamp is the place's own local time.
const timeZoneFixture = `{
  "current_condition": [{
    "temp_C": "12",
    "FeelsLikeC": "10",
    "humidity": "71",
    "weatherDesc": [{"value": "Light rain"}],
    "observation_time": "12:04 PM",
    "localObsDateTime": "2026-01-01 09:04 PM",
    "windspeedKmph": "14",
    "winddir16Point": "NE"
  }],
  "nearest_area": [{
    "areaName": [{"value": "Tokyo"}],
    "region": [{"value": "Tokyo"}],
    "country": [{"value": "Japan"}],
    "latitude": "35.689",
    "longitude": "139.692"
  }],
  "weather": [{"date": "2026-01-01", "maxtempC": "14", "mintempC": "7"}]
}`

// timeZoneFixtureWithoutClock is the payload without the local observation
// stamp; the plugin then has to derive the clock from the IANA zone.
const timeZoneFixtureWithoutClock = `{
  "current_condition": [{
    "temp_C": "12",
    "FeelsLikeC": "12",
    "weatherDesc": [{"value": "Clear"}]
  }],
  "nearest_area": [{
    "areaName": [{"value": "Tokyo"}],
    "region": [{"value": "Tokyo"}],
    "country": [{"value": "Japan"}]
  }]
}`

// newTimeZoneFixturePlugin points the plugin at an httptest server, so the test
// never leaves the machine. It also records how many lookups were made.
func newTimeZoneFixturePlugin(t *testing.T, body string) (*timeZonePlugin, *atomic.Int64) {
	t.Helper()

	hits := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		// The city reaches wttr.in as typed, percent-encoded; wttr.in is
		// case-insensitive about city names.
		if got := r.URL.Path; got != "/tokyo" {
			t.Errorf("lookup path = %q, want %q", got, "/tokyo")
		}
		if got := r.URL.Query().Get("format"); got != "j1" {
			t.Errorf("format = %q, want %q", got, "j1")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	return newTimeZonePluginFor(netx.NewClient(config.Outgoing{}), srv.URL), hits
}

func TestTimeZoneAnswerFromFixture(t *testing.T) {
	p, hits := newTimeZoneFixturePlugin(t, timeZoneFixture)
	if p.Name() != "time_zone" {
		t.Fatalf("Name() = %q, want %q", p.Name(), "time_zone")
	}

	answer, err := p.Answer(context.Background(), Query{
		Text: "what time is it in tokyo",
		Now:  time.Date(2026, 1, 1, 12, 4, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("expected one answer, got %+v", answer)
	}

	const want = "Tokyo, Japan: local time 21:04, 12 °C (feels like 10 °C), light rain."
	if got := answer.Answers[0].Answer; got != want {
		t.Fatalf("answer = %q, want %q", got, want)
	}
	if got := answer.Answers[0].Engine; got != "time_zone" {
		t.Fatalf("answer engine = %q, want %q", got, "time_zone")
	}
	if got := answer.Answers[0].URL; !strings.HasSuffix(got, "/tokyo") {
		t.Fatalf("answer URL = %q, want a wttr.in page for the city", got)
	}
	if exact := hits.Load(); exact != 1 {
		t.Fatalf("httptest server saw %d lookups, want 1", exact)
	}
}

func TestTimeZoneAnswerWithoutObservationClock(t *testing.T) {
	p, _ := newTimeZoneFixturePlugin(t, timeZoneFixtureWithoutClock)

	answer, err := p.Answer(context.Background(), Query{
		Text: "time in tokyo",
		Now:  time.Date(2026, 1, 1, 12, 4, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("expected one answer, got %+v", answer)
	}

	line := answer.Answers[0].Answer
	if !strings.HasPrefix(line, "Tokyo, Japan: ") {
		t.Fatalf("answer = %q, want it to start with the place", line)
	}
	// Zone data may be missing on a bare Windows build: the clock is then
	// omitted, which must leave a well-formed line rather than "”, ”".
	if strings.Contains(line, ", , ") || strings.Contains(line, ": , ") || strings.Contains(line, "  ") {
		t.Fatalf("answer = %q, want no dangling separators", line)
	}
	if !strings.Contains(line, "12 °C") {
		t.Fatalf("answer = %q, want the temperature", line)
	}
	if location := timeZoneLocation("tokyo"); location != nil {
		// 12:04 UTC is 21:04 in Tokyo; the zone abbreviation comes from the
		// IANA database, which is present whenever this branch runs.
		if want := "local time 21:04 JST"; !strings.Contains(line, want) {
			t.Fatalf("answer = %q, want it to contain %q", line, want)
		}
	}
	if !strings.HasSuffix(line, "clear.") {
		t.Fatalf("answer = %q, want the lower-cased condition", line)
	}
}

func TestTimeZoneReturnsNothingWithoutConditions(t *testing.T) {
	p, _ := newTimeZoneFixturePlugin(t, `{"current_condition": [], "nearest_area": []}`)

	answer, err := p.Answer(context.Background(), Query{Text: "time in tokyo"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer != nil {
		t.Fatalf("a payload without conditions must decline, got %+v", answer)
	}
}

func TestTimeZoneDeclinesWithoutLookup(t *testing.T) {
	p, hits := newTimeZoneFixturePlugin(t, timeZoneFixture)

	for _, text := range []string{
		"", "golang", "time complexity in trees", "time to go", "what time is it",
		"python time in seconds", "gold in berlin",
	} {
		answer, err := p.Answer(context.Background(), Query{Text: text})
		if err != nil {
			t.Fatalf("Answer(%q) returned an error: %v", text, err)
		}
		if answer != nil {
			t.Fatalf("Answer(%q) = %+v, want nil", text, answer)
		}
	}
	if got := hits.Load(); got != 0 {
		t.Fatalf("declined queries made %d lookups, want 0", got)
	}
}

func TestTimeZoneRespectsContextTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	}))
	t.Cleanup(srv.Close)

	p := newTimeZonePluginFor(netx.NewClient(config.Outgoing{}), srv.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	start := time.Now()
	answer, err := p.Answer(ctx, Query{Text: "time in tokyo"})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected an error when the context expires")
	}
	if answer != nil {
		t.Fatalf("answer = %+v, want nil alongside the error", answer)
	}
	if elapsed > time.Second {
		t.Fatalf("the lookup took %v, so the context deadline was not honoured", elapsed)
	}
}

func TestTimeZoneQueryGate(t *testing.T) {
	accepted := map[string]string{
		"time in tokyo":                      "tokyo",
		"what time is it in berlin":          "berlin",
		"What's the local time in New York?": "New York",
		"what is the time in paris":          "paris",
		"current time in tokyo":              "tokyo",
		"timezone of berlin":                 "berlin",
		"the time in tokyo right now":        "tokyo",
		"time in The Hague":                  "The Hague",
		"what time zone is it in new york":   "new york",
	}
	for text, want := range accepted {
		city, ok := timeZoneCity(text)
		if !ok {
			t.Fatalf("timeZoneCity(%q) declined, want %q", text, want)
		}
		if city != want {
			t.Fatalf("timeZoneCity(%q) = %q, want %q", text, city, want)
		}
	}

	declined := []string{
		"",
		"golang",
		"gold in berlin",
		"what time is it",
		"time to go",
		"time complexity in trees",
		"best time to visit japan",
		"python time in seconds",
		"time in a bottle",
		"time in my city",
		"time in 5 minutes",
		"time in utc",
	}
	for _, text := range declined {
		if city, ok := timeZoneCity(text); ok {
			t.Fatalf("timeZoneCity(%q) = %q, want a decline", text, city)
		}
	}
}

func TestTimeZonePlaceFormatting(t *testing.T) {
	cases := map[string]string{
		"tokyo":     "Tokyo",
		"NEW YORK":  "New York",
		"saõ paulo": "Saõ Paulo",
		"the hague": "The Hague",
	}
	for in, want := range cases {
		if got := timeZoneTitle(in); got != want {
			t.Fatalf("timeZoneTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// ---------------------------------------------------------------------------
// registration
// ---------------------------------------------------------------------------

func TestRegisterPortedPlugins(t *testing.T) {
	available := map[string]Plugin{}
	registerPorted(available, config.Default())

	for _, name := range []string{"hostnames", "oa_doi_rewrite", "time_zone"} {
		p, ok := available[name]
		if !ok {
			t.Fatalf("registerPorted did not add %q", name)
		}
		if got := p.Name(); got != name {
			t.Fatalf("%q registered under the wrong name: %q", name, got)
		}
	}

	// registerPorted must add to the map, not replace what plugin.New builds.
	for _, name := range []string{"calculator", "units", "hash", "self_info", "tor_check"} {
		if _, ok := available[name]; ok {
			t.Fatalf("registerPorted must not provide %q", name)
		}
	}

	// hostnames only works through Rewrite.
	if answer, err := available["hostnames"].Answer(context.Background(), Query{Text: "time in tokyo"}); err != nil || answer != nil {
		t.Fatalf("hostnames Answer() = %+v, %v; want nil, nil", answer, err)
	}

	// oa_doi_rewrite works through the interface, without network access.
	answer, err := available["oa_doi_rewrite"].Answer(context.Background(), Query{Text: "doi:10.1038/nphys1170"})
	if err != nil {
		t.Fatalf("oa_doi_rewrite returned an error: %v", err)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("oa_doi_rewrite produced %+v, want one answer", answer)
	}
}

// TestPortedPluginsInPipeline proves the three plugins survive Pipeline.Run:
// hostnames stays silent, oa_doi_rewrite answers.
func TestPortedPluginsInPipeline(t *testing.T) {
	available := map[string]Plugin{}
	registerPorted(available, config.Default())

	p := &Pipeline{
		timeout: 500 * time.Millisecond,
		log:     discardLogger(),
		plugins: []Plugin{available["hostnames"], available["oa_doi_rewrite"]},
	}

	answer := p.Run(context.Background(), Query{Text: "doi:10.1038/nphys1170"})
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("pipeline produced %+v, want one answer", answer)
	}
	if !strings.Contains(answer.Answers[0].Answer, "https://doi.org/10.1038/nphys1170") {
		t.Fatalf("pipeline answer = %q", answer.Answers[0].Answer)
	}

	if answer := p.Run(context.Background(), Query{Text: "golang"}); answer != nil {
		t.Fatalf("unrelated query produced %+v, want nil", answer)
	}
}
