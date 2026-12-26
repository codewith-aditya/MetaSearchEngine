package plugin

import (
	"context"
	"math"
	"regexp"
	"strconv"
	"strings"

	"metasucherengine/internal/models"
)

// calculator answers arithmetic. It is the only plugin that must be airtight:
// it parses arbitrary user text, so the parser (expr.go) is a closed recursive
// descent evaluator with no eval, no reflection and a hard length bound.
type calculator struct{}

func (c *calculator) Name() string { return "calculator" }

// calcPrefixes are the words people put in front of a calculation.
var calcPrefixes = []string{
	"what is", "what's", "whats", "calculate", "compute", "solve", "evaluate", "eval", "how much is",
}

// startsLikeArithmetic is a cheap prefilter: at least one digit and one
// operator character. It only avoids pointless parsing, the parser is the real
// gate.
func startsLikeArithmetic(text string) bool {
	hasDigit := false
	hasOperator := false
	for _, r := range text {
		switch {
		case r >= '0' && r <= '9':
			hasDigit = true
		case strings.ContainsRune("+-*/^%", r):
			hasOperator = true
		case r == '(':
			hasOperator = true
		}
	}
	return hasDigit && hasOperator
}

// stripThousandSeparators removes "," when it sits between digits in groups of
// three ("1,000,000"), leaving list separators alone ("min(1,2)"). RE2 has no
// lookahead, so this is done by scanning.
func stripThousandSeparators(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] != ',' {
			b.WriteByte(text[i])
			continue
		}
		// Keep the comma unless it is followed by exactly three digits and a
		// non-digit, and preceded by a digit.
		if i == 0 || i > len(text)-1 {
			b.WriteByte(text[i])
			continue
		}
		prev := text[i-1]
		if prev < '0' || prev > '9' {
			b.WriteByte(text[i])
			continue
		}
		rest := text[i+1:]
		if len(rest) >= 3 && isDigits(rest[:3]) && (len(rest) == 3 || !isDigit(rest[3])) {
			continue
		}
		b.WriteByte(text[i])
	}
	return b.String()
}

func isDigit(b byte) bool { return b >= '0' && b <= '9' }

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// trimWords removes a leading phrase, case-insensitively.
func trimWords(text string, phrases []string) string {
	lower := strings.ToLower(text)
	for _, phrase := range phrases {
		if strings.HasPrefix(lower, phrase) {
			return strings.TrimSpace(text[len(phrase):])
		}
	}
	return text
}

// percentOf rewrites "20% of 50" into "20/100*50", the phrasing people use.
func percentOf(text string) string {
	re := regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*%\s*of\s+`)
	return re.ReplaceAllString(text, "$1/100*")
}

func (c *calculator) Answer(ctx context.Context, q Query) (*Answer, error) {
	expr := trimWords(strings.TrimSpace(q.Text), calcPrefixes)
	expr = strings.TrimSuffix(strings.TrimSpace(expr), "=")
	expr = strings.TrimSpace(expr)

	if expr == "" || !startsLikeArithmetic(expr) {
		return nil, nil
	}
	expr = percentOf(expr)
	expr = stripThousandSeparators(expr)

	value, operations, err := parseExpression(expr)
	if err != nil {
		// Not arithmetic: decline quietly. The parser returns typed errors and
		// never panics, so there is nothing to report.
		return nil, nil
	}
	if operations == 0 {
		// A bare number is not a calculation.
		return nil, nil
	}

	return &Answer{
		Answers: []models.Answer{{
			Answer: formatNumber(value),
			Engine: c.Name(),
		}},
	}, nil
}

// formatNumber renders a result without exponent notation where possible and
// with thousands separators for integers, which is how people read numbers.
func formatNumber(v float64) string {
	if math.Abs(v) < 1e-12 {
		// Rounding noise, not a real value: 0.0000000000001 from a subtraction
		// should read as 0. Anything larger keeps scientific notation below.
		v = 0
	}
	if v != 0 && math.Abs(v) < 1e-6 {
		// Small values keep ten significant digits in scientific notation:
		// 1 J = 2.777777778e-07 kWh, and 1 eV is not "0".
		return strconv.FormatFloat(v, 'g', 10, 64)
	}
	if v == math.Trunc(v) && math.Abs(v) < 1e15 {
		return withThousands(strconv.FormatInt(int64(v), 10))
	}

	// Ten significant digits is enough to be useful and short enough to read.
	formatted := strconv.FormatFloat(v, 'g', 10, 64)
	if strings.ContainsAny(formatted, "eE") {
		return formatted
	}
	return insertThousands(formatted)
}

// withThousands groups an integer string.
func withThousands(s string) string { return insertThousands(s) }

// insertThousands adds grouping separators to the integer part.
func insertThousands(s string) string {
	sign := ""
	if strings.HasPrefix(s, "-") {
		sign, s = "-", s[1:]
	}
	intPart, frac, hasFrac := strings.Cut(s, ".")
	if len(intPart) <= 3 {
		if hasFrac {
			return sign + intPart + "." + frac
		}
		return sign + intPart
	}

	var b strings.Builder
	b.Grow(len(s) + len(intPart)/3)
	first := len(intPart) % 3
	if first == 0 {
		first = 3
	}
	b.WriteString(intPart[:first])
	for i := first; i < len(intPart); i += 3 {
		b.WriteByte(',')
		b.WriteString(intPart[i : i+3])
	}
	out := sign + b.String()
	if hasFrac {
		out += "." + frac
	}
	return out
}
