package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// currency turns "10 usd to eur" into an instant answer using the Frankfurter
// API, which republishes the European Central Bank reference rates. It is an
// answer engine: it returns one Answer and no results, and it opts out of every
// query that does not name a currency pair.
type currency struct{ *engine.Base }

// currencyEndpoint is the documented Frankfurter entry point. It answers with a
// 301 to api.frankfurter.dev/v1, which netx follows.
const currencyEndpoint = "https://api.frankfurter.app/latest"

func init() {
	engine.Register("currency", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &currency{Base: engine.NewBase(cfg, engine.Info{
			Name:       "currency",
			Key:        "currency",
			Shortcut:   "cc",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			Weight:     1.0,
		})}, nil
	})
}

// currencyNames lists the currencies the API publishes (ECB reference set).
// Anything else would be answered with 404, so the parser only recognises these.
var currencyNames = map[string]bool{
	"AUD": true, "BRL": true, "CAD": true, "CHF": true, "CNY": true,
	"CZK": true, "DKK": true, "EUR": true, "GBP": true, "HKD": true,
	"HUF": true, "IDR": true, "ILS": true, "INR": true, "ISK": true,
	"JPY": true, "KRW": true, "MXN": true, "MYR": true, "NOK": true,
	"NZD": true, "PHP": true, "PLN": true, "RON": true, "SEK": true,
	"SGD": true, "THB": true, "TRY": true, "USD": true, "ZAR": true,
}

// currencyAliases maps the words people type onto ISO codes.
var currencyAliases = map[string]string{
	"aud": "AUD", "australian dollars": "AUD", "aussie dollar": "AUD",
	"brl": "BRL", "real": "BRL", "reais": "BRL",
	"cad": "CAD", "canadian dollars": "CAD",
	"chf": "CHF", "franc": "CHF", "francs": "CHF", "swiss franc": "CHF", "swiss francs": "CHF",
	"cny": "CNY", "yuan": "CNY", "renminbi": "CNY", "rmb": "CNY",
	"czk": "CZK", "koruna": "CZK", "kroner": "CZK",
	"dkk": "DKK", "danish krone": "DKK",
	"eur": "EUR", "euro": "EUR", "euros": "EUR",
	"gbp": "GBP", "pound": "GBP", "pounds": "GBP", "sterling": "GBP", "british pound": "GBP",
	"hkd": "HKD", "hong kong dollar": "HKD",
	"huf": "HUF", "forint": "HUF",
	"idr": "IDR", "rupiah": "IDR",
	"ils": "ILS", "shekel": "ILS", "shekels": "ILS",
	"inr": "INR", "rupee": "INR", "rupees": "INR",
	"isk": "ISK", "icelandic krona": "ISK",
	"jpy": "JPY", "yen": "JPY",
	"krw": "KRW", "won": "KRW",
	"mxn": "MXN", "peso": "MXN", "pesos": "MXN",
	"myr": "MYR", "ringgit": "MYR",
	"nok": "NOK", "norwegian krone": "NOK",
	"nzd": "NZD", "new zealand dollar": "NZD",
	"php": "PHP",
	"pln": "PLN", "zloty": "PLN",
	"ron": "RON", "leu": "RON", "lei": "RON",
	"sek": "SEK", "krona": "SEK", "kronor": "SEK", "swedish krona": "SEK",
	"sgd": "SGD", "singapore dollar": "SGD",
	"thb": "THB", "baht": "THB",
	"try": "TRY", "lira": "TRY",
	"usd": "USD", "dollar": "USD", "dollars": "USD", "buck": "USD", "bucks": "USD", "us dollar": "USD",
	"zar": "ZAR", "rand": "ZAR",
}

// currencySymbols maps a leading symbol onto a code, so "$10" works too.
var currencySymbols = map[string]string{
	"$": "USD", "€": "EUR", "£": "GBP", "¥": "JPY", "₹": "INR", "₩": "KRW",
}

// currencyConnectors are the words that only appear in a conversion request.
var currencyConnectors = map[string]bool{
	"to": true, "in": true, "into": true, "as": true, "=": true, "->": true, "→": true,
}

// currencyPair is the query as the API needs it.
type currencyPair struct {
	From   string
	To     string
	Amount float64
}

// currencyAPI is the subset of the Frankfurter response used here.
type currencyAPI struct {
	Amount float64            `json:"amount"`
	Base   string             `json:"base"`
	Date   string             `json:"date"`
	Rates  map[string]float64 `json:"rates"`
}

// Request opts out when the query names no pair, which is most queries.
func (c *currency) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	pair, ok := parseCurrencyPair(q.Query)
	if !ok {
		return nil, nil
	}

	args := url.Values{}
	args.Set("from", pair.From)
	args.Set("to", pair.To)
	args.Set("amount", strconv.FormatFloat(pair.Amount, 'f', -1, 64))

	req := netx.NewRequest(http.MethodGet, currencyEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// Response formats the converted amount as a single answer line.
func (c *currency) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	pair, ok := parseCurrencyPair(q.Query)
	if !ok {
		return &engine.Results{}, nil
	}

	var api currencyAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("currency: parse error: %w", err)
	}
	converted, ok := api.Rates[pair.To]
	if !ok {
		return nil, fmt.Errorf("currency: response carries no %s rate", pair.To)
	}

	amount := api.Amount
	if amount <= 0 {
		amount = pair.Amount
	}
	from := api.Base
	if from == "" {
		from = pair.From
	}
	rate := converted / amount

	answer := fmt.Sprintf("%s %s = %s %s (1 %s = %s %s)",
		currencyFormat(amount), from, currencyFormat(converted), pair.To,
		from, currencyFormatRate(rate), pair.To)
	if api.Date != "" {
		answer += ", ECB reference rate of " + api.Date
	}

	return &engine.Results{Answers: []models.Answer{{
		Answer: answer,
		Engine: c.Info().Name,
	}}}, nil
}

// parseCurrencyPair reads an amount and two currencies out of a free text
// query. It reports false unless the query really is a conversion request.
func parseCurrencyPair(query string) (currencyPair, bool) {
	tokens := currencyTokens(query)
	if len(tokens) == 0 || len(tokens) > 10 {
		return currencyPair{}, false
	}

	amount := 1.0
	amountSeen := false
	connectorSeen := false
	codes := make([]string, 0, 2)

	for _, token := range tokens {
		if currencyConnectors[token] {
			connectorSeen = true
			continue
		}
		if code, value, ok := currencyAmountToken(token); ok {
			if code != "" {
				codes = append(codes, code)
			}
			if !amountSeen {
				amount = value
				amountSeen = true
			}
			continue
		}
		if code, ok := currencyCode(token); ok {
			codes = append(codes, code)
			continue
		}
	}

	if len(codes) < 2 {
		return currencyPair{}, false
	}
	from, to := codes[0], codes[1]
	if from == to {
		return currencyPair{}, false
	}
	// Without a number or a connector the words have to be the whole query,
	// otherwise this is a normal search that merely mentions two currencies.
	if !amountSeen && !connectorSeen && len(tokens) != 2 {
		return currencyPair{}, false
	}
	return currencyPair{From: from, To: to, Amount: amount}, true
}

// currencyTokens splits a query into lower case words without punctuation.
func currencyTokens(query string) []string {
	fields := strings.Fields(strings.ToLower(query))
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		token := strings.Trim(field, "?!\"'()[]{};:«»„“”")
		if _, _, ok := currencyAmountToken(token); !ok {
			token = strings.TrimRight(token, ".,")
		}
		if token == "" {
			continue
		}
		out = append(out, token)
	}
	return out
}

// currencyCode resolves one token to an ISO code.
func currencyCode(token string) (string, bool) {
	if code := strings.ToUpper(token); currencyNames[code] {
		return code, true
	}
	if code, ok := currencyAliases[token]; ok {
		return code, true
	}
	if code, ok := currencyAliases[strings.TrimSuffix(token, "s")]; ok {
		return code, true
	}
	return "", false
}

// currencyAmountToken parses "10", "10.50", "$10" or "10usd". The returned code
// is set when the token carried a currency of its own.
func currencyAmountToken(token string) (string, float64, bool) {
	if token == "" {
		return "", 0, false
	}

	code := ""
	rest := token
	if first, size := utf8.DecodeRuneInString(rest); size > 0 {
		if symbol, ok := currencySymbols[string(first)]; ok {
			code = symbol
			rest = rest[size:]
		}
	}
	// A trailing ISO code: "10usd".
	if len(rest) > 3 {
		if tail := strings.ToUpper(rest[len(rest)-3:]); currencyNames[tail] {
			code = tail
			rest = rest[:len(rest)-3]
		}
	}

	rest = strings.ReplaceAll(rest, ",", "")
	rest = strings.ReplaceAll(rest, "_", "")
	if rest == "" {
		return "", 0, false
	}
	if rest[0] != '.' && (rest[0] < '0' || rest[0] > '9') {
		return "", 0, false
	}

	value, err := strconv.ParseFloat(rest, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return "", 0, false
	}
	if value <= 0 || value > 1e12 {
		return "", 0, false
	}
	return code, value, true
}

// currencyFormat renders a money amount, trimming trailing zeros.
func currencyFormat(value float64) string {
	decimals := 2
	if value != 0 && math.Abs(value) < 1 {
		decimals = 6
	}
	formatted := strconv.FormatFloat(value, 'f', decimals, 64)
	formatted = strings.TrimRight(formatted, "0")
	formatted = strings.TrimSuffix(formatted, ".")
	if formatted == "" || formatted == "-" {
		return "0"
	}
	return formatted
}

// currencyFormatRate renders an exchange rate, which needs more digits than an
// amount for the small pairs (JPY to EUR, ...).
func currencyFormatRate(value float64) string {
	formatted := strconv.FormatFloat(value, 'f', 6, 64)
	formatted = strings.TrimRight(formatted, "0")
	formatted = strings.TrimSuffix(formatted, ".")
	if formatted == "" || formatted == "-" {
		return "0"
	}
	return formatted
}
