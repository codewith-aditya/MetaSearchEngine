package plugin

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"metasucherengine/internal/models"
)

// units converts between units of the same dimension. Values inside a
// dimension are linear, except temperature, which is affine and therefore gets
// explicit conversion functions instead of a factor.
type units struct{}

func (u *units) Name() string { return "units" }

// Dimensions.
const (
	dimLength = "length"
	dimMass   = "mass"
	dimTemp   = "temperature"
	dimVolume = "volume"
	dimSpeed  = "speed"
	dimData   = "data"
	dimTime   = "time"
	dimAngle  = "angle"
)

// unitDef is one entry of the table: how it converts, and how it prints.
type unitDef struct {
	dim      string
	symbol   string
	toBase   func(float64) float64
	fromBase func(float64) float64
}

// linear builds a unit that differs from its base by a factor.
func linear(dim, symbol string, factor float64) unitDef {
	return unitDef{
		dim:      dim,
		symbol:   symbol,
		toBase:   func(v float64) float64 { return v * factor },
		fromBase: func(v float64) float64 { return v / factor },
	}
}

// unitTable maps every accepted spelling to a unit definition.
var unitTable = map[string]unitDef{}

// register adds aliases for one definition.
func register(def unitDef, aliases ...string) {
	for _, alias := range aliases {
		unitTable[strings.ToLower(alias)] = def
	}
}

func init() {
	// Length, base metre.
	register(linear(dimLength, "m", 1), "m", "meter", "meters", "metre", "metres")
	register(linear(dimLength, "km", 1000), "km", "kilometer", "kilometers", "kilometre", "kilometres")
	register(linear(dimLength, "cm", 0.01), "cm", "centimeter", "centimeters", "centimetre", "centimetres")
	register(linear(dimLength, "mm", 0.001), "mm", "millimeter", "millimeters", "millimetre", "millimetres")
	register(linear(dimLength, "mi", 1609.344), "mi", "mile", "miles")
	register(linear(dimLength, "yd", 0.9144), "yd", "yard", "yards")
	register(linear(dimLength, "ft", 0.3048), "ft", "foot", "feet")
	register(linear(dimLength, "in", 0.0254), "in", "inch", "inches", `"`)
	register(linear(dimLength, "nmi", 1852), "nmi", "nauticalmile", "nauticalmiles")

	// Mass, base kilogram.
	register(linear(dimMass, "kg", 1), "kg", "kilogram", "kilograms", "kilo", "kilos")
	register(linear(dimMass, "g", 0.001), "g", "gram", "grams")
	register(linear(dimMass, "mg", 1e-6), "mg", "milligram", "milligrams")
	register(linear(dimMass, "t", 1000), "t", "tonne", "tonnes", "ton", "tons")
	register(linear(dimMass, "lb", 0.45359237), "lb", "lbs", "pound", "pounds")
	register(linear(dimMass, "oz", 0.028349523125), "oz", "ounce", "ounces")
	register(linear(dimMass, "st", 6.35029318), "st", "stone", "stones")

	// Volume, base litre.
	register(linear(dimVolume, "l", 1), "l", "liter", "liters", "litre", "litres")
	register(linear(dimVolume, "ml", 0.001), "ml", "milliliter", "milliliters", "millilitre", "millilitres")
	register(linear(dimVolume, "m³", 1000), "m3", "m³", "cubicmeter", "cubicmeters")
	register(linear(dimVolume, "gal", 3.785411784), "gal", "gallon", "gallons")
	register(linear(dimVolume, "qt", 0.946352946), "qt", "quart", "quarts")
	register(linear(dimVolume, "pt", 0.473176473), "pt", "pint", "pints")
	register(linear(dimVolume, "cup", 0.2365882365), "cup", "cups")
	register(linear(dimVolume, "fl oz", 0.0295735295625), "floz", "fl oz", "fluidounce", "fluidounces")

	// Speed, base metre per second.
	register(linear(dimSpeed, "m/s", 1), "m/s", "mps", "meterspersecond")
	register(linear(dimSpeed, "km/h", 1/3.6), "km/h", "kph", "kmh", "kmph")
	register(linear(dimSpeed, "mph", 0.44704), "mph", "milesperhour")
	register(linear(dimSpeed, "kn", 0.5144444444), "kn", "knot", "knots")

	// Data, base byte. Decimal and binary prefixes are both accepted, which is
	// why they are written out instead of generated.
	register(linear(dimData, "B", 1), "b", "byte", "bytes")
	register(linear(dimData, "kB", 1e3), "kb", "kilobyte", "kilobytes")
	register(linear(dimData, "MB", 1e6), "mb", "megabyte", "megabytes")
	register(linear(dimData, "GB", 1e9), "gb", "gigabyte", "gigabytes")
	register(linear(dimData, "TB", 1e12), "tb", "terabyte", "terabytes")
	register(linear(dimData, "KiB", 1024), "kib", "kibibyte", "kibibytes")
	register(linear(dimData, "MiB", 1048576), "mib", "mebibyte", "mebibytes")
	register(linear(dimData, "GiB", 1073741824), "gib", "gibibyte", "gibibytes")
	register(linear(dimData, "TiB", 1099511627776), "tib", "tebibyte", "tebibytes")

	// Time, base second.
	register(linear(dimTime, "s", 1), "s", "sec", "secs", "second", "seconds")
	register(linear(dimTime, "ms", 0.001), "ms", "millisecond", "milliseconds")
	register(linear(dimTime, "min", 60), "min", "mins", "minute", "minutes")
	register(linear(dimTime, "h", 3600), "h", "hr", "hrs", "hour", "hours")
	register(linear(dimTime, "d", 86400), "d", "day", "days")
	register(linear(dimTime, "wk", 604800), "wk", "week", "weeks")
	register(linear(dimTime, "yr", 31557600), "yr", "year", "years")

	// Angle, base degree.
	register(linear(dimAngle, "°", 1), "deg", "degree", "degrees", "°")
	register(linear(dimAngle, "rad", 180/math.Pi), "rad", "radian", "radians")

	// Temperature is affine: convert through Celsius.
	celsius := unitDef{
		dim:      dimTemp,
		symbol:   "°C",
		toBase:   func(v float64) float64 { return v },
		fromBase: func(v float64) float64 { return v },
	}
	fahrenheit := unitDef{
		dim:      dimTemp,
		symbol:   "°F",
		toBase:   func(v float64) float64 { return (v - 32) * 5 / 9 },
		fromBase: func(v float64) float64 { return v*9/5 + 32 },
	}
	kelvin := unitDef{
		dim:      dimTemp,
		symbol:   "K",
		toBase:   func(v float64) float64 { return v - 273.15 },
		fromBase: func(v float64) float64 { return v + 273.15 },
	}
	register(celsius, "c", "°c", "celsius", "centigrade")
	register(fahrenheit, "f", "°f", "fahrenheit")
	register(kelvin, "k", "kelvin")
}

// unitPattern matches "<number> <unit> <separator> <unit>".
var unitPattern = regexp.MustCompile(`(?i)^\s*([-+]?\d[\d_,]*(?:\.\d+)?(?:[eE][-+]?\d+)?)\s*([a-zµ°²³][a-z0-9/°²³]*)\s*(?:to|into|as|->|=>|=|in)\s*([a-zµ°²³][a-z0-9/°²³]*)\s*$`)

func (u *units) Answer(ctx context.Context, q Query) (*Answer, error) {
	text := strings.TrimSpace(q.Text)
	text = trimWords(text, []string{"convert", "how many", "what is", "what's"})
	text = strings.TrimSpace(text)

	match := unitPattern.FindStringSubmatch(text)
	if match == nil {
		return nil, nil
	}

	value, err := parseUnitNumber(match[1])
	if err != nil {
		return nil, nil
	}
	srcKey := strings.ToLower(strings.TrimSpace(match[2]))
	dstKey := strings.ToLower(strings.TrimSpace(match[3]))

	src, ok := unitTable[srcKey]
	if !ok {
		return nil, nil
	}
	dst, ok := unitTable[dstKey]
	if !ok {
		return nil, nil
	}
	if src.dim != dst.dim {
		return nil, nil
	}

	converted := dst.fromBase(src.toBase(value))
	if math.IsNaN(converted) || math.IsInf(converted, 0) {
		return nil, nil
	}

	answer := fmt.Sprintf("%s %s = %s %s",
		formatNumber(value), src.symbol,
		formatNumber(converted), dst.symbol)

	return &Answer{
		Answers: []models.Answer{{
			Answer: answer,
			Engine: u.Name(),
		}},
	}, nil
}

// parseUnitNumber accepts "1,000", "10_000" and "2.5e3".
func parseUnitNumber(raw string) (float64, error) {
	cleaned := strings.NewReplacer(",", "", "_", "").Replace(strings.TrimSpace(raw))
	return strconv.ParseFloat(cleaned, 64)
}
