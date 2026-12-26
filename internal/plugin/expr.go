package plugin

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ErrNotExpression is returned when the text is not arithmetic at all. The
// calculator treats it as "not my query" rather than as a failure.
var ErrNotExpression = errors.New("plugin: not an arithmetic expression")

// ErrDivisionByZero is returned when evaluation divides by zero.
var ErrDivisionByZero = errors.New("plugin: division by zero")

// maxExpressionLength bounds what the parser will read.
const maxExpressionLength = 256

type tokenKind int

const (
	tokNumber tokenKind = iota
	tokIdent
	tokOperator
	tokLParen
	tokRParen
	tokComma
	tokEOF
)

type token struct {
	kind  tokenKind
	text  string
	value float64
}

// lexer turns text into tokens. It is strict on purpose: anything it does not
// understand aborts the parse, so "windows 10 pro" never becomes arithmetic.
type lexer struct {
	input string
	pos   int
}

func (l *lexer) next() (token, error) {
	for l.pos < len(l.input) && (l.input[l.pos] == ' ' || l.input[l.pos] == '\t') {
		l.pos++
	}
	if l.pos >= len(l.input) {
		return token{kind: tokEOF}, nil
	}

	ch := l.input[l.pos]

	if (ch >= '0' && ch <= '9') || ch == '.' {
		start := l.pos
		for l.pos < len(l.input) {
			c := l.input[l.pos]
			if (c >= '0' && c <= '9') || c == '.' || c == '_' {
				l.pos++
				continue
			}
			// Exponent notation: 1e9, 2.5E-3.
			if c == 'e' || c == 'E' {
				if l.pos+1 < len(l.input) {
					next := l.input[l.pos+1]
					if next >= '0' && next <= '9' {
						l.pos += 2
						continue
					}
					if (next == '+' || next == '-') && l.pos+2 < len(l.input) &&
						l.input[l.pos+2] >= '0' && l.input[l.pos+2] <= '9' {
						l.pos += 3
						continue
					}
				}
			}
			break
		}
		raw := strings.ReplaceAll(l.input[start:l.pos], "_", "")
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return token{}, fmt.Errorf("%w: bad number %q", ErrNotExpression, raw)
		}
		return token{kind: tokNumber, text: raw, value: value}, nil
	}

	if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
		start := l.pos
		for l.pos < len(l.input) {
			c := l.input[l.pos]
			if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' {
				l.pos++
				continue
			}
			break
		}
		return token{kind: tokIdent, text: strings.ToLower(l.input[start:l.pos])}, nil
	}

	l.pos++
	switch ch {
	case '+', '-', '*', '/', '%', '^':
		return token{kind: tokOperator, text: string(ch)}, nil
	case '(':
		return token{kind: tokLParen}, nil
	case ')':
		return token{kind: tokRParen}, nil
	case ',':
		return token{kind: tokComma}, nil
	}
	return token{}, fmt.Errorf("%w: unexpected %q", ErrNotExpression, string(ch))
}

// parser is a recursive descent evaluator over the token stream.
type parser struct {
	lex  lexer
	peek token
	// operations counts how much work was done, so the caller can reject a
	// bare number ("42" must not produce an answer).
	operations int
}

func (p *parser) advance() error {
	tok, err := p.lex.next()
	if err != nil {
		return err
	}
	p.peek = tok
	return nil
}

// parseExpression is the entry point.
func parseExpression(input string) (float64, int, error) {
	input = strings.TrimSpace(input)
	if input == "" || len(input) > maxExpressionLength {
		return 0, 0, ErrNotExpression
	}

	p := &parser{lex: lexer{input: input}}
	if err := p.advance(); err != nil {
		return 0, 0, err
	}
	value, err := p.parseSum()
	if err != nil {
		return 0, 0, err
	}
	if p.peek.kind != tokEOF {
		return 0, 0, fmt.Errorf("%w: trailing %q", ErrNotExpression, p.peek.text)
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, 0, fmt.Errorf("%w: result is not a finite number", ErrNotExpression)
	}
	return value, p.operations, nil
}

func (p *parser) parseSum() (float64, error) {
	left, err := p.parseProduct()
	if err != nil {
		return 0, err
	}
	for p.peek.kind == tokOperator && (p.peek.text == "+" || p.peek.text == "-") {
		op := p.peek.text
		if err := p.advance(); err != nil {
			return 0, err
		}
		right, err := p.parseProduct()
		if err != nil {
			return 0, err
		}
		if op == "+" {
			left += right
		} else {
			left -= right
		}
		p.operations++
	}
	return left, nil
}

func (p *parser) parseProduct() (float64, error) {
	left, err := p.parseUnary()
	if err != nil {
		return 0, err
	}
	for {
		if p.peek.kind == tokOperator {
			op := p.peek.text
			if op != "*" && op != "/" && op != "%" {
				return left, nil
			}
			if err := p.advance(); err != nil {
				return 0, err
			}
			right, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			switch op {
			case "*":
				left *= right
			case "/":
				if right == 0 {
					return 0, ErrDivisionByZero
				}
				left /= right
			case "%":
				if right == 0 {
					return 0, ErrDivisionByZero
				}
				left = math.Mod(left, right)
			}
			p.operations++
			continue
		}
		// Implicit multiplication, but only where it is unambiguous: after a
		// number, "(3+4)" and "pi" are fine, a second bare number is not
		// ("2 3 4" must not become 24).
		if p.peek.kind == tokLParen || p.peek.kind == tokIdent {
			right, err := p.parseUnary()
			if err != nil {
				return 0, err
			}
			left *= right
			p.operations++
			continue
		}
		return left, nil
	}
}

func (p *parser) parseUnary() (float64, error) {
	if p.peek.kind == tokOperator && (p.peek.text == "-" || p.peek.text == "+") {
		op := p.peek.text
		if err := p.advance(); err != nil {
			return 0, err
		}
		value, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		if op == "-" {
			return -value, nil
		}
		return value, nil
	}
	return p.parsePower()
}

func (p *parser) parsePower() (float64, error) {
	base, err := p.parsePrimary()
	if err != nil {
		return 0, err
	}
	if p.peek.kind == tokOperator && p.peek.text == "^" {
		if err := p.advance(); err != nil {
			return 0, err
		}
		// Right associative: 2^3^2 == 2^(3^2).
		exp, err := p.parseUnary()
		if err != nil {
			return 0, err
		}
		p.operations++
		return math.Pow(base, exp), nil
	}
	return base, nil
}

func (p *parser) parsePrimary() (float64, error) {
	switch p.peek.kind {
	case tokNumber:
		value := p.peek.value
		if err := p.advance(); err != nil {
			return 0, err
		}
		return value, nil

	case tokLParen:
		if err := p.advance(); err != nil {
			return 0, err
		}
		value, err := p.parseSum()
		if err != nil {
			return 0, err
		}
		if p.peek.kind != tokRParen {
			return 0, fmt.Errorf("%w: missing closing parenthesis", ErrNotExpression)
		}
		if err := p.advance(); err != nil {
			return 0, err
		}
		return value, nil

	case tokIdent:
		name := p.peek.text
		if err := p.advance(); err != nil {
			return 0, err
		}
		// Constants.
		if value, ok := constants[name]; ok {
			return value, nil
		}
		fn, ok := functions[name]
		if !ok {
			return 0, fmt.Errorf("%w: unknown name %q", ErrNotExpression, name)
		}
		if p.peek.kind != tokLParen {
			return 0, fmt.Errorf("%w: %s needs parentheses", ErrNotExpression, name)
		}
		if err := p.advance(); err != nil {
			return 0, err
		}
		args := make([]float64, 0, fn.arity)
		for {
			value, err := p.parseSum()
			if err != nil {
				return 0, err
			}
			args = append(args, value)
			if p.peek.kind == tokComma {
				if err := p.advance(); err != nil {
					return 0, err
				}
				continue
			}
			break
		}
		if p.peek.kind != tokRParen {
			return 0, fmt.Errorf("%w: missing closing parenthesis after %s", ErrNotExpression, name)
		}
		if err := p.advance(); err != nil {
			return 0, err
		}
		if len(args) != fn.arity {
			return 0, fmt.Errorf("%w: %s takes %d argument(s)", ErrNotExpression, name, fn.arity)
		}
		p.operations++
		return fn.eval(args)

	default:
		return 0, fmt.Errorf("%w: unexpected %q", ErrNotExpression, p.peek.text)
	}
}

// functions is the supported library, kept small on purpose: anything more is
// a scripting language, not a search feature.
var functions = map[string]struct {
	arity int
	eval  func([]float64) (float64, error)
}{
	"sqrt":  {1, func(a []float64) (float64, error) { return math.Sqrt(a[0]), nil }},
	"cbrt":  {1, func(a []float64) (float64, error) { return math.Cbrt(a[0]), nil }},
	"abs":   {1, func(a []float64) (float64, error) { return math.Abs(a[0]), nil }},
	"round": {1, func(a []float64) (float64, error) { return math.Round(a[0]), nil }},
	"floor": {1, func(a []float64) (float64, error) { return math.Floor(a[0]), nil }},
	"ceil":  {1, func(a []float64) (float64, error) { return math.Ceil(a[0]), nil }},
	"ln":    {1, func(a []float64) (float64, error) { return math.Log(a[0]), nil }},
	"log":   {1, func(a []float64) (float64, error) { return math.Log10(a[0]), nil }},
	"log2":  {1, func(a []float64) (float64, error) { return math.Log2(a[0]), nil }},
	"exp":   {1, func(a []float64) (float64, error) { return math.Exp(a[0]), nil }},
	"sin":   {1, func(a []float64) (float64, error) { return math.Sin(a[0]), nil }},
	"cos":   {1, func(a []float64) (float64, error) { return math.Cos(a[0]), nil }},
	"tan":   {1, func(a []float64) (float64, error) { return math.Tan(a[0]), nil }},
	"pow": {2, func(a []float64) (float64, error) {
		return math.Pow(a[0], a[1]), nil
	}},
	"min": {2, func(a []float64) (float64, error) { return math.Min(a[0], a[1]), nil }},
	"max": {2, func(a []float64) (float64, error) { return math.Max(a[0], a[1]), nil }},
	"mod": {2, func(a []float64) (float64, error) {
		if a[1] == 0 {
			return 0, ErrDivisionByZero
		}
		return math.Mod(a[0], a[1]), nil
	}},
}

// constants are the values usable without parentheses.
var constants = map[string]float64{
	"pi":  math.Pi,
	"e":   math.E,
	"tau": 2 * math.Pi,
}
