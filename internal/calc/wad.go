package calc

import (
	"fmt"
	"math"
	"math/big"
	"strings"
)

// percentDivisor is 1e16
var percentDivisor = big.NewInt(1e16)

// WadToPercent converts a WAD-encoded (1e18 fixed point) integer string
// into a percentage as float64.
//
// Examples:
//
//	"1000000000000000000" (1e18)   -> 100.0
//	"50000000000000000"   (5e16)   -> 5.0
//	"-10000000000000000"  (-1e16)  -> -1.0
//
// The result is intended for display/analytics only. Do not use float64
// for on-chain-accurate financial calculations.
func WadToPercent(wadStr string) (float64, error) {
	wad, ok := new(big.Int).SetString(wadStr, 10)
	if !ok {
		return 0, fmt.Errorf("wadToPercent: invalid WAD integer string: %q", wadStr)
	}

	// Float64 returns the nearest float64 to r (single rounding step).
	// The second return value says whether the result is exact; we ignore it
	// because for display purposes a rounded value is acceptable.
	r := new(big.Rat).SetFrac(wad, percentDivisor)
	res, _ := r.Float64()

	// Guard against overflow: absurdly large inputs would become ±Inf.
	if math.IsInf(res, 0) {
		return 0, fmt.Errorf("wadToPercent: value out of float64 range: %q", wadStr)
	}

	return res, nil
}

// WAD-encoded (1e18 fixed point) big integer.
var WAD = new(big.Int).Exp(big.NewInt(10), big.NewInt(18), nil) // 1e18

var halfWAD = new(big.Int).Div(WAD, big.NewInt(2)) // 0.5e18

var (
	BpsBase     = big.NewInt(10000)    // 10000 bps = 100%
	SecondsYear = big.NewInt(31536000) // 365 days
)

// ParseWad converts string wad representation in wad.
func ParseWad(val string) (*big.Int, error) {
	parts := strings.Split(val, ".")
	// 1. convert to integer part
	intPart, ok := new(big.Int).SetString(parts[0], 10)
	if !ok {
		return nil, fmt.Errorf("parse wad: invalid integer part (%s)", val)
	}

	// 2. integer part * wad
	res := new(big.Int).Mul(intPart, WAD)

	if len(parts) > 0 {
		fracStr := parts[1]
		if len(fracStr) > 18 {
			fracStr = fracStr[:18]
		} else {
			fracStr = fracStr + strings.Repeat("0", 18-len(fracStr))
		}

		fracPart, ok := new(big.Int).SetString(fracStr, 10)
		if !ok {
			return nil, fmt.Errorf("parse wad: invalid frac part (%s)", val)
		}
		if strings.HasPrefix(val, "-") {
			//  res - fracPart
			res.Sub(res, fracPart)
		} else {
			// res + fracPart
			res.Add(res, fracPart)
		}
	}

	return res, nil
}

// WadMul returns the product x(wad) * y(wad).
func WadMul(x, y *big.Int) *big.Int {
	prod := new(big.Int).Mul(x, y)
	prod.Add(prod, halfWAD)
	return prod.Div(prod, WAD)
}

// WadDiv returns the product x(wad) / y(wad).
func WadDiv(x, y *big.Int) (*big.Int, error) {
	// check if wad == 0
	if y.Sign() == 0 {
		return nil, fmt.Errorf("wad div: devision by zero")
	}

	num := new(big.Int).Mul(x, WAD)
	halfY := new(big.Int).Div(y, big.NewInt(2))
	num.Add(num, halfY)
	return num.Div(num, y), nil
}

func FormatWad(val *big.Int) string {
	if val == nil {
		return "0.0000"
	}

	sign := ""
	v := new(big.Int).Set(val)

	// check if wad less than 0
	if v.Sign() < 0 {
		sign = "-"
		v.Abs(v)
	}

	intPart := new(big.Int).Div(v, WAD)
	rem := new(big.Int).Mod(v, WAD)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(14), nil)
	frac4 := new(big.Int).Div(rem, scale)
	return fmt.Sprintf("%s%s.%04d", sign, intPart.String(), frac4.Int64())
}

func FormatWadToPrecent(val *big.Int) string {
	if val == nil {
		return "0.00%"
	}

	pct := new(big.Int).Mul(val, big.NewInt(100))
	return FormatWad(pct) + "%"
}
