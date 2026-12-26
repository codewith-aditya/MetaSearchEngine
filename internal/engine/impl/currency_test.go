package impl

import (
	"context"
	"net/url"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// currencyFixtureEndpoint is where the saved response came from: the live
// Frankfurter answer for 10 USD in EUR (api.frankfurter.app redirects to
// api.frankfurter.dev/v1, which netx follows).
const currencyFixtureEndpoint = "https://api.frankfurter.app/latest?from=USD&to=EUR&amount=10"

func currencyTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "currency", Engine: "currency"})
	if err != nil {
		t.Fatalf("engine.New(currency): %v", err)
	}
	return eng
}

func TestCurrencyRequest(t *testing.T) {
	eng := currencyTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "10 usd to eur", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request skipped a currency conversion")
	}

	parsed, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request URL %q: %v", req.URL, err)
	}
	if got, want := parsed.Host, "api.frankfurter.app"; got != want {
		t.Errorf("host = %q, want %q", got, want)
	}
	if got, want := parsed.Path, "/latest"; got != want {
		t.Errorf("path = %q, want %q", got, want)
	}
	for key, want := range map[string]string{"from": "USD", "to": "EUR", "amount": "10"} {
		if got := parsed.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestCurrencyRequestVariants(t *testing.T) {
	cases := []struct {
		query    string
		from, to string
		amount   string
	}{
		{query: "usd eur", from: "USD", to: "EUR", amount: "1"},
		{query: "100 dollars in euros", from: "USD", to: "EUR", amount: "100"},
		{query: "how much is 25 eur in gbp", from: "EUR", to: "GBP", amount: "25"},
		{query: "€25 to gbp", from: "EUR", to: "GBP", amount: "25"},
		{query: "10usd to jpy", from: "USD", to: "JPY", amount: "10"},
		{query: "convert 7.5 chf into sek", from: "CHF", to: "SEK", amount: "7.5"},
		{query: "1000 yen to usd", from: "JPY", to: "USD", amount: "1000"},
	}
	eng := currencyTestEngine(t)

	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			req, err := eng.Request(context.Background(), &models.SearchQuery{Query: tc.query, PageNo: 1})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req == nil {
				t.Fatalf("Request skipped %q", tc.query)
			}
			parsed, err := url.Parse(req.URL)
			if err != nil {
				t.Fatalf("parse request URL %q: %v", req.URL, err)
			}
			params := parsed.Query()
			if got := params.Get("from"); got != tc.from {
				t.Errorf("from = %q, want %q", got, tc.from)
			}
			if got := params.Get("to"); got != tc.to {
				t.Errorf("to = %q, want %q", got, tc.to)
			}
			if got := params.Get("amount"); got != tc.amount {
				t.Errorf("amount = %q, want %q", got, tc.amount)
			}
		})
	}
}

func TestCurrencyRequestOptsOut(t *testing.T) {
	eng := currencyTestEngine(t)

	queries := []string{
		"golang http server",
		"usd",
		"weather in tokyo",
		"convert currency api documentation",
		"best eur usd exchange rate calculator today",
		"100 meters to feet",
		"10 usd to usd",
		"",
	}
	for _, query := range queries {
		t.Run(query, func(t *testing.T) {
			req, err := eng.Request(context.Background(), &models.SearchQuery{Query: query, PageNo: 1})
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if req != nil {
				t.Fatalf("Request built %q for a non-conversion query, want (nil, nil)", req.URL)
			}
		})
	}
}

func TestCurrencyResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/currency.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := currencyTestEngine(t)
	resp := &netx.Response{StatusCode: 200, Body: body, URL: currencyFixtureEndpoint}

	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "10 usd to eur", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Answers) != 1 {
		t.Fatalf("got %d answers, want exactly 1: %+v", len(res.Answers), res.Answers)
	}
	answer := res.Answers[0]
	if answer.Engine != "currency" {
		t.Errorf("answer engine = %q, want currency", answer.Engine)
	}
	for _, want := range []string{"10 USD", "9.35 EUR", "0.93502", "2026-12-24"} {
		if !strings.Contains(answer.Answer, want) {
			t.Errorf("answer %q is missing %q", answer.Answer, want)
		}
	}
	if len(res.Results) != 0 {
		t.Errorf("got %d results, want none for an answer engine", len(res.Results))
	}
}

func TestCurrencyResponseRejectsOtherPayloads(t *testing.T) {
	eng := currencyTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        currencyFixtureEndpoint,
		Body:       []byte(`{"amount":10.0,"base":"USD","date":"2026-12-24","rates":{}}`),
	}
	if _, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "10 usd to eur"}); err == nil {
		t.Fatal("Response accepted a payload without the requested rate")
	}

	resp.Body = []byte(`<html>not json</html>`)
	if _, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "10 usd to eur"}); err == nil {
		t.Fatal("Response accepted a non-JSON body")
	}
}

func TestCurrencyFormat(t *testing.T) {
	cases := map[float64]string{
		10:      "10",
		9.3502:  "9.35",
		23.375:  "23.38",
		0.5:     "0.5",
		1234.5:  "1234.5",
		0.00891: "0.00891",
	}
	for value, want := range cases {
		if got := currencyFormat(value); got != want {
			t.Errorf("currencyFormat(%v) = %q, want %q", value, got, want)
		}
	}
	if got, want := currencyFormatRate(0.93502), "0.93502"; got != want {
		t.Errorf("currencyFormatRate(0.93502) = %q, want %q", got, want)
	}
}
