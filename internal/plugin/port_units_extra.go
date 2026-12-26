package plugin

import "math"

// This file extends the unit table in units.go with the families SearXNG's
// "unit_converter" plugin knows and that table lacked: energy, power, pressure,
// fuel economy and frequency.
//
// It goes through the same register()/linear()/unitDef helpers and the same
// unitTable map, so units.Answer converts these units without knowing they
// exist — units.go needs no edit, and the plugin's setting ("units") keeps
// turning all of them on together. An init() of its own is enough because the
// table is a package-level map that exists before any init() runs, and these
// keys are distinct from the ones units.go writes, so the order in which Go
// runs the two init() functions does not matter.
//
// Every family here is linear except fuel economy, which is not: see
// fuelEconomyFactor below.
//
// Not ported, deliberately:
//
//   - imperial mpg (a 4.54609 L gallon, not the 3.785411784 L US gallon used
//     here) and km/L. Both are fuel economy too and would need their own
//     non-linear pair; one inverse relation is enough to maintain.
//   - metric horsepower (PS = 735.49875 W). "hp" is the mechanical horsepower,
//     which is what a car spec in English means; a second symbol would have to
//     be spelled "ps"/"metric hp" and invites exactly the wrong conversion.
//   - spelled-out forms that contain a space ("L/100 km", "fl oz"), because
//     unitPattern matches a single token. "fl oz" has been in units.go since
//     before this file and suffers from the same limit.

// Dimensions added by this file. The names are the ones units.go uses: the
// conversion is refused unless both sides carry the same string.
const (
	dimEnergy      = "energy"
	dimPower       = "power"
	dimPressure    = "pressure"
	dimFuelEconomy = "fuel economy"
	dimFrequency   = "frequency"
)

// fuelEconomyFactor is the constant between miles per US gallon and litres per
// 100 kilometres:
//
//	100 × 3.785411784 L/gal ÷ 1.609344 km/mi = 235.21458333333331
//
// The relation is inverse, not proportional: 30 mpg is 7.84 L/100 km and 60 mpg
// is 3.92, not 15.68. That is why the two units below share one function instead
// of using linear(), and why L/100 km is the base: it is the unit a spec sheet in
// litres prints, so it is the one an answer is usually read in.
const fuelEconomyFactor = 100 * 3.785411784 / 1.609344

// toFuelEconomyInverse converts mpg to L/100 km and L/100 km to mpg.
//
// It returns NaN for a non-positive input — zero mpg is an infinite thirst,
// zero L/100 km would be an infinitely efficient car — and units.Answer already
// refuses NaN and ±Inf, so "0 mpg to l/100km" declines instead of printing
// "+Inf L/100km".
func toFuelEconomyInverse(v float64) float64 {
	if v <= 0 {
		return math.NaN()
	}
	return fuelEconomyFactor / v
}

func init() {
	// Energy, base joule. The calorie is the thermochemical one (4.184 J),
	// which is what a nutrition label means by "kcal".
	register(linear(dimEnergy, "J", 1), "j", "joule", "joules")
	register(linear(dimEnergy, "kJ", 1e3), "kj", "kilojoule", "kilojoules")
	register(linear(dimEnergy, "cal", 4.184), "cal", "calorie", "calories")
	register(linear(dimEnergy, "kcal", 4184), "kcal", "kilocalorie", "kilocalories")
	// One kWh is 3.6 MJ by definition: 1000 W for 3600 s.
	register(linear(dimEnergy, "Wh", 3600), "wh", "watthour", "watthours")
	register(linear(dimEnergy, "kWh", 3.6e6), "kwh", "kilowatthour", "kilowatthours")
	// The 2019 SI exact value of the electron volt.
	register(linear(dimEnergy, "eV", 1.602176634e-19), "ev", "electronvolt", "electronvolts")

	// Power, base watt. "hp" is mechanical horsepower: 550 ft·lbf/s.
	register(linear(dimPower, "W", 1), "w", "watt", "watts")
	register(linear(dimPower, "kW", 1e3), "kw", "kilowatt", "kilowatts")
	register(linear(dimPower, "hp", 745.6998715822702), "hp", "horsepower", "bhp")

	// Pressure, base pascal.
	register(linear(dimPressure, "Pa", 1), "pa", "pascal", "pascals")
	register(linear(dimPressure, "kPa", 1e3), "kpa", "kilopascal", "kilopascals")
	register(linear(dimPressure, "bar", 1e5), "bar", "bars")
	// One standard atmosphere is 101 325 Pa by definition.
	register(linear(dimPressure, "atm", 101325), "atm", "atmosphere", "atmospheres")
	register(linear(dimPressure, "psi", 6894.757293168361), "psi", "poundpersquareinch")
	// Conventional millimetre of mercury (133.322387415 Pa) and the torr
	// (101325/760 Pa) differ by 1.5e-7 relative; both symbols are accepted
	// because both are printed on gauges.
	register(linear(dimPressure, "mmHg", 133.322387415), "mmhg")
	register(linear(dimPressure, "Torr", 101325.0/760), "torr")

	// Frequency, base hertz.
	register(linear(dimFrequency, "Hz", 1), "hz", "hertz")
	register(linear(dimFrequency, "kHz", 1e3), "khz", "kilohertz")
	register(linear(dimFrequency, "MHz", 1e6), "mhz", "megahertz")
	register(linear(dimFrequency, "GHz", 1e9), "ghz", "gigahertz")

	// Fuel economy, base litre per 100 km: non-linear, see fuelEconomyFactor.
	litresPer100km := unitDef{
		dim:      dimFuelEconomy,
		symbol:   "L/100km",
		toBase:   func(v float64) float64 { return v },
		fromBase: func(v float64) float64 { return v },
	}
	// mpg reaches the base through the inverse relation, and the base reaches
	// mpg through the same function: f(f(x)) is the identity, which is what
	// makes a round trip (mpg → L/100km → mpg) exact up to float precision.
	mpg := unitDef{
		dim:      dimFuelEconomy,
		symbol:   "mpg",
		toBase:   func(v float64) float64 { return toFuelEconomyInverse(v) },
		fromBase: func(v float64) float64 { return toFuelEconomyInverse(v) },
	}
	register(litresPer100km, "l/100km", "l100km", "litersper100km", "lper100km")
	register(mpg, "mpg", "usmpg", "milespergallon", "milesperusgallon")
}
