package plugin

import (
	"context"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// answerText extracts the single answer a plugin produced, failing the test
// when the shape is unexpected.
func answerText(t *testing.T, answer *Answer) string {
	t.Helper()
	if answer == nil {
		t.Fatal("expected an answer, got nil")
	}
	if len(answer.Answers) != 1 {
		t.Fatalf("expected exactly one answer, got %d", len(answer.Answers))
	}
	return answer.Answers[0].Answer
}

// runPlugin is a helper for the single-plugin tests.
func runPlugin(t *testing.T, p Plugin, text string) *Answer {
	t.Helper()
	answer, err := p.Answer(context.Background(), Query{Text: text, Now: time.Now()})
	if err != nil {
		t.Fatalf("%s returned an error for %q: %v", p.Name(), text, err)
	}
	return answer
}

// ---------------------------------------------------------------------------
// expression parser
// ---------------------------------------------------------------------------

func TestParseExpression(t *testing.T) {
	tests := []struct {
		input string
		want  float64
	}{
		{"2+2", 4},
		{"2 + 3 * 4", 14},
		{"(2+3)*4", 20},
		{"2^3^2", 512},
		{"-2^2", -4},
		{"(-2)^2", 4},
		{"10 % 3", 1},
		{"sqrt(16)", 4},
		{"pow(2,10)", 1024},
		{"min(3,7)", 3},
		{"max(3,7)+1", 8},
		{"2(3+4)", 14},
		{"3pi", 3 * math.Pi},
		{"1e3+1", 1001},
		{"1_000/4", 250},
		{"abs(-5)", 5},
		{"round(2.6)", 3},
		{"log(1000)", 3},
		{"ln(e)", 1},
		{"2+-3", -1},
	}

	for _, tc := range tests {
		t.Run(tc.input, func(t *testing.T) {
			got, ops, err := parseExpression(tc.input)
			if err != nil {
				t.Fatalf("parseExpression(%q): %v", tc.input, err)
			}
			if ops == 0 {
				t.Fatalf("parseExpression(%q) reported no operations", tc.input)
			}
			if math.Abs(got-tc.want) > 1e-9*math.Max(1, math.Abs(tc.want)) {
				t.Fatalf("parseExpression(%q) = %v, want %v", tc.input, got, tc.want)
			}
		})
	}
}

func TestParseExpressionRejects(t *testing.T) {
	inputs := []string{
		"",
		"   ",
		"abc",
		"2+",
		"(1+2",
		"1+2)",
		"sqrt()",
		"sqrt(1,2)",
		"min(1)",
		"unknown(2)",
		"1/0",
		"2 3 4",
		"windows 10",
		"http://example.com",
		"2; rm -rf /",
		strings.Repeat("1+", 200) + "1",
	}
	for _, input := range inputs {
		t.Run(input, func(t *testing.T) {
			if _, _, err := parseExpression(input); err == nil {
				t.Fatalf("parseExpression(%q) must fail", input)
			}
		})
	}
}

func TestFormatNumber(t *testing.T) {
	tests := []struct {
		in   float64
		want string
	}{
		{1000, "1,000"},
		{1234567, "1,234,567"},
		{-2500, "-2,500"},
		{0, "0"},
		{42, "42"},
		{0.5, "0.5"},
		{1.0 / 3.0, "0.3333333333"},
		{1234.5, "1,234.5"},
	}
	for _, tc := range tests {
		if got := formatNumber(tc.in); got != tc.want {
			t.Errorf("formatNumber(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestStripThousandSeparators(t *testing.T) {
	tests := []struct{ in, want string }{
		{"1,000,000", "1000000"},
		{"1,000 + 2", "1000 + 2"},
		{"min(1,2)", "min(1,2)"},
		{"1,73", "1,73"},
		{"0,1234", "0,1234"},
	}
	for _, tc := range tests {
		if got := stripThousandSeparators(tc.in); got != tc.want {
			t.Errorf("stripThousandSeparators(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ---------------------------------------------------------------------------
// calculator
// ---------------------------------------------------------------------------

func TestCalculatorAnswers(t *testing.T) {
	c := &calculator{}
	tests := []struct{ query, want string }{
		{"2+2", "4"},
		{"what is 2+2", "4"},
		{"15% of 240", "36"},
		{"sqrt(144)", "12"},
		{"(10+5)*2", "30"},
		{"2^10", "1,024"},
		{"1000*1000", "1,000,000"},
		{"calculate 3*(4+5)", "27"},
		{"2+2=", "4"},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			got := answerText(t, runPlugin(t, c, tc.query))
			if got != tc.want {
				t.Fatalf("calculator(%q) = %q, want %q", tc.query, got, tc.want)
			}
		})
	}
}

func TestCalculatorDeclines(t *testing.T) {
	c := &calculator{}
	queries := []string{
		"golang", "windows 10", "42", "http://example.com", "2 3 4",
		"ipv4", "covid 19", "1.5", "hello world", strings.Repeat("9+", 300),
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			if answer := runPlugin(t, c, query); answer != nil {
				t.Fatalf("calculator(%q) should decline, got %v", query, answer.Answers)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// units
// ---------------------------------------------------------------------------

func TestUnitConversions(t *testing.T) {
	u := &units{}
	tests := []struct {
		query string
		want  string
	}{
		{"100 c to f", "100 °C = 212 °F"},
		{"32 f to c", "32 °F = 0 °C"},
		{"0 c to k", "0 °C = 273.15 K"},
		{"1 gb to mb", "1 GB = 1,000 MB"},
		{"2 hours to minutes", "2 h = 120 min"},
		{"10 km to miles", "10 km = 6.213711922 mi"},
		{"60 mph to km/h", "60 mph = 96.56064 km/h"},
		{"convert 5 miles in km", "5 mi = 8.04672 km"},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			got := answerText(t, runPlugin(t, u, tc.query))
			if got != tc.want {
				t.Fatalf("units(%q) = %q, want %q", tc.query, got, tc.want)
			}
		})
	}
}

func TestUnitDeclines(t *testing.T) {
	u := &units{}
	queries := []string{
		"10 km to kg",   // different dimensions
		"10 to km",      // no source unit
		"km to mi",      // no number
		"10 foo to bar", // unknown units
		"hello world",
		"10 km",
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			if answer := runPlugin(t, u, query); answer != nil {
				t.Fatalf("units(%q) should decline, got %v", query, answer.Answers)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// hash
// ---------------------------------------------------------------------------

func TestHashAnswers(t *testing.T) {
	h := &hash{}
	tests := []struct{ query, want string }{
		{"md5 of hello", `MD5("hello") = 5d41402abc4b2a76b9719d911017c592`},
		{"sha1 of hello", `SHA1("hello") = aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d`},
		{"sha256 of hello", `SHA256("hello") = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824`},
		{"crc32 of hello", `CRC32("hello") = 3610a686`},
	}
	for _, tc := range tests {
		t.Run(tc.query, func(t *testing.T) {
			if got := answerText(t, runPlugin(t, h, tc.query)); got != tc.want {
				t.Fatalf("hash(%q) = %q, want %q", tc.query, got, tc.want)
			}
		})
	}
}

func TestBase64RoundTrip(t *testing.T) {
	h := &hash{}
	encoded := answerText(t, runPlugin(t, h, "base64 encode hello world"))
	if !strings.Contains(encoded, "aGVsbG8gd29ybGQ=") {
		t.Fatalf("base64 encode = %q", encoded)
	}
	decoded := answerText(t, runPlugin(t, h, "base64 decode aGVsbG8gd29ybGQ="))
	if !strings.Contains(decoded, "hello world") {
		t.Fatalf("base64 decode = %q", decoded)
	}
}

func TestHashDeclines(t *testing.T) {
	h := &hash{}
	queries := []string{
		"sha256 of", "md5", "hello", "base64", "sha256 of " + strings.Repeat("x", 1200),
		"md5 of " + strings.Repeat("y", 1001),
	}
	for _, query := range queries {
		t.Run(query[:min(len(query), 24)], func(t *testing.T) {
			if answer := runPlugin(t, h, query); answer != nil {
				t.Fatalf("hash(%q) should decline", query[:min(len(query), 24)])
			}
		})
	}
}

func TestBase64DecodeRejectsInvalid(t *testing.T) {
	h := &hash{}
	if answer := runPlugin(t, h, "base64 decode !!!not-base64!!!"); answer != nil {
		t.Fatalf("invalid base64 must decline, got %v", answer.Answers)
	}
}

func TestDecodedControlCharactersAreNeutralised(t *testing.T) {
	h := &hash{}
	// "aGVsbG8ACg==" is "hello\x00\n".
	answer := answerText(t, runPlugin(t, h, "base64 decode aGVsbG8ACg=="))
	if strings.ContainsRune(answer, 0) {
		t.Fatal("a NUL byte reached the answer")
	}
	if !strings.Contains(answer, "·") {
		t.Fatalf("control character was not replaced: %q", answer)
	}
}

// ---------------------------------------------------------------------------
// self info
// ---------------------------------------------------------------------------

func TestSelfInfo(t *testing.T) {
	s := &selfInfo{}

	answer, err := s.Answer(context.Background(), Query{Text: "what is my ip", ClientIP: "203.0.113.7"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := answerText(t, answer); !strings.Contains(got, "203.0.113.7") {
		t.Fatalf("self ip answer = %q", got)
	}

	// An unparsable address must not be echoed back.
	answer, err = s.Answer(context.Background(), Query{Text: "my ip", ClientIP: "not-an-ip<script>"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := answerText(t, answer); strings.Contains(got, "<script>") {
		t.Fatalf("reflected an invalid address: %q", got)
	}

	answer, err = s.Answer(context.Background(), Query{Text: "what is my user agent", UserAgent: "Mozilla/5.0 test"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got := answerText(t, answer); !strings.Contains(got, "Mozilla/5.0 test") {
		t.Fatalf("self ua answer = %q", got)
	}

	// Unrelated queries are ignored.
	for _, query := range []string{"ip", "my iphone", "golang", ""} {
		if answer := runPlugin(t, s, query); answer != nil {
			t.Fatalf("self_info(%q) should decline", query)
		}
	}
}

// ---------------------------------------------------------------------------
// tor check
// ---------------------------------------------------------------------------

func newTorTest(t *testing.T, body string, status int) (*torCheck, *atomic.Int64) {
	t.Helper()
	hits := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)

	cfg := config.Default()
	tc := newTorCheck(cfg)
	tc.url = srv.URL
	tc.ttl = time.Minute
	tc.fetchTimeout = time.Second
	return tc, hits
}

func TestTorCheckDetectsExitNode(t *testing.T) {
	tc, _ := newTorTest(t, "# comment\n203.0.113.9\n198.51.100.4\njunk\n", http.StatusOK)

	answer, err := tc.Answer(context.Background(), Query{Text: "anything", ClientIP: "203.0.113.9"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("expected a Tor notice, got %+v", answer)
	}

	// A regular address produces nothing.
	answer, err = tc.Answer(context.Background(), Query{Text: "anything", ClientIP: "203.0.113.1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if answer != nil {
		t.Fatalf("a non-exit address must produce no answer, got %+v", answer)
	}
}

func TestTorCheckCachesList(t *testing.T) {
	tc, hits := newTorTest(t, "203.0.113.9\n", http.StatusOK)

	for i := 0; i < 5; i++ {
		if _, err := tc.Answer(context.Background(), Query{Text: "x", ClientIP: "203.0.113.9"}); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("exit list fetched %d times, want 1 (cache)", got)
	}
}

func TestTorCheckFallsBackToStaleList(t *testing.T) {
	// First fetch succeeds, the second fails: the plugin must keep answering
	// from the previous list instead of going silent.
	var fail atomic.Bool
	hits := &atomic.Int64{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if fail.Load() {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_, _ = io.WriteString(w, "203.0.113.9\n")
	}))
	t.Cleanup(srv.Close)

	tc := newTorCheck(config.Default())
	tc.url = srv.URL
	tc.ttl = 10 * time.Millisecond
	tc.fetchTimeout = time.Second

	if answer, _ := tc.Answer(context.Background(), Query{Text: "x", ClientIP: "203.0.113.9"}); answer == nil {
		t.Fatal("expected a notice on the first fetch")
	}

	fail.Store(true)
	time.Sleep(20 * time.Millisecond)
	if answer, _ := tc.Answer(context.Background(), Query{Text: "x", ClientIP: "203.0.113.9"}); answer == nil {
		t.Fatal("a failed refresh must fall back to the cached list")
	}
	if hits.Load() < 2 {
		t.Fatalf("expected a refresh attempt, got %d fetches", hits.Load())
	}
}

func TestTorCheckIgnoresInvalidIP(t *testing.T) {
	tc, hits := newTorTest(t, "203.0.113.9\n", http.StatusOK)
	if answer, err := tc.Answer(context.Background(), Query{Text: "x", ClientIP: "nonsense"}); answer != nil || err != nil {
		t.Fatalf("invalid IP must be ignored, got %+v / %v", answer, err)
	}
	if hits.Load() != 0 {
		t.Fatal("an invalid IP must not trigger a fetch")
	}
}

func TestParseExitList(t *testing.T) {
	list := parseExitList([]byte("# header\n\n203.0.113.1\n  198.51.100.2  \nnot-an-ip\n;comment\n"))
	if len(list) != 2 {
		t.Fatalf("parsed %d entries, want 2: %v", len(list), list)
	}
	if _, ok := list["203.0.113.1"]; !ok {
		t.Fatal("first entry missing")
	}
}

// ---------------------------------------------------------------------------
// pipeline
// ---------------------------------------------------------------------------

func newPipeline(t *testing.T, plugins map[string]bool) *Pipeline {
	t.Helper()
	cfg := config.Default()
	cfg.Plugins = plugins
	return New(cfg, nil)
}

func TestPipelineRunsEnabledPlugins(t *testing.T) {
	p := newPipeline(t, map[string]bool{"calculator": true, "units": true, "hash": false})
	if got := p.Names(); len(got) != 2 {
		t.Fatalf("names = %v, want calculator and units", got)
	}

	answer := p.Run(context.Background(), Query{Text: "2+2"})
	if answer == nil || len(answer.Answers) != 1 || answer.Answers[0].Answer != "4" {
		t.Fatalf("pipeline answer = %+v", answer)
	}

	// A disabled plugin stays silent.
	if answer := p.Run(context.Background(), Query{Text: "sha256 of hello"}); answer != nil {
		t.Fatalf("hash is disabled but answered: %+v", answer)
	}
}

func TestPipelineDisabled(t *testing.T) {
	p := newPipeline(t, map[string]bool{})
	if p.Enabled() {
		t.Fatal("empty plugin map must disable the pipeline")
	}
	if answer := p.Run(context.Background(), Query{Text: "2+2"}); answer != nil {
		t.Fatalf("disabled pipeline answered: %+v", answer)
	}
	if stats := p.Stats(); stats["enabled"] != false {
		t.Fatalf("stats = %v", stats)
	}
}

func TestPipelineIgnoresLongQueries(t *testing.T) {
	p := newPipeline(t, map[string]bool{"calculator": true})
	if answer := p.Run(context.Background(), Query{Text: strings.Repeat("2+2 ", 200)}); answer != nil {
		t.Fatalf("a query beyond the length bound must be ignored, got %+v", answer)
	}
}

// panickingPlugin is a plugin that breaks, to prove the pipeline survives.
type panickingPlugin struct{}

func (panickingPlugin) Name() string { return "panicker" }

func (panickingPlugin) Answer(context.Context, Query) (*Answer, error) {
	panic("boom")
}

// slowPlugin exceeds the pipeline budget.
type slowPlugin struct{}

func (slowPlugin) Name() string { return "slow" }

func (slowPlugin) Answer(ctx context.Context, q Query) (*Answer, error) {
	select {
	case <-time.After(2 * time.Second):
		return &Answer{Answers: []models.Answer{{Answer: "late"}}}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// discardLogger silences the pipeline in tests.
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestPipelinePanicIsContained(t *testing.T) {
	p := &Pipeline{plugins: []Plugin{panickingPlugin{}}, timeout: time.Second, log: discardLogger()}
	if answer := p.Run(context.Background(), Query{Text: "2+2"}); answer != nil {
		t.Fatalf("a panicking plugin must be contained, got %+v", answer)
	}
}

func TestPipelineTimeoutSkipsSlowPlugin(t *testing.T) {
	fast := &calculator{}
	p := &Pipeline{plugins: []Plugin{slowPlugin{}, fast}, timeout: 50 * time.Millisecond, log: discardLogger()}

	start := time.Now()
	answer := p.Run(context.Background(), Query{Text: "2+2"})
	elapsed := time.Since(start)

	if elapsed > 500*time.Millisecond {
		t.Fatalf("pipeline took %v, the budget was not enforced", elapsed)
	}
	if answer == nil || len(answer.Answers) != 1 {
		t.Fatalf("the fast plugin should still answer, got %+v", answer)
	}
	if answer.Answers[0].Answer != "4" {
		t.Fatalf("answer = %q, want 4", answer.Answers[0].Answer)
	}
}

func TestPipelineReportsUnknownPlugin(t *testing.T) {
	p := newPipeline(t, map[string]bool{"calculator": true, "not_a_plugin": true})
	names := p.Names()
	if len(names) != 1 || names[0] != "calculator" {
		t.Fatalf("names = %v, want only calculator", names)
	}
}

func TestPipelineOrderIsDeterministic(t *testing.T) {
	first := newPipeline(t, map[string]bool{"calculator": true, "units": true, "hash": true, "self_info": true}).Names()
	second := newPipeline(t, map[string]bool{"self_info": true, "hash": true, "units": true, "calculator": true}).Names()
	if strings.Join(first, ",") != strings.Join(second, ",") {
		t.Fatalf("order depends on map iteration: %v vs %v", first, second)
	}
	if first[0] != "self_info" || first[1] != "calculator" {
		t.Fatalf("priority order = %v", first)
	}
}

func TestPipelineStats(t *testing.T) {
	p := newPipeline(t, map[string]bool{"calculator": true})
	stats := p.Stats()
	if stats["enabled"] != true || stats["timeout_ms"].(int64) <= 0 {
		t.Fatalf("stats = %v", stats)
	}
}
