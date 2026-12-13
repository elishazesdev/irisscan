// IRIS SCAN - DeFi Protocol Scanner
// Copyright (C) 2026 elishazesdev
// SPDX-License-Identifier: AGPL-3.0-only

// Package calc provides decimal formatting utilities for display purposes.
// All functions use string manipulation only - no float64 conversion.
package calc

import (
	"strings"
)

// FormatUnits converts a raw integer string (e.g., "3850000") to a formatted
// decimal string with the specified number of decimal places (e.g., "3.85").
//
// Examples with decimals=6:
//   - "3850000" -> "3.85"
//   - "1000000" -> "1"
//   - "100000"  -> "0.1"
//   - "0"       -> "0"
//
// Examples with decimals=18:
//   - "1000000000000000000" -> "1"
//   - "500000000000000000"  -> "0.5"
//
// Fallback behavior:
//   - decimals=0 returns the raw value unchanged
//   - Leading zeros in the integer part are trimmed
//   - Trailing zeros after the decimal point are removed
func FormatUnits(raw string, decimals int) string {
	if decimals <= 0 {
		return raw
	}

	// Handle negative values
	negative := false
	if strings.HasPrefix(raw, "-") {
		negative = true
		raw = raw[1:]
	}

	// Trim leading zeros from raw value
	raw = strings.TrimLeft(raw, "0")
	if raw == "" {
		return "0"
	}

	// If raw value has fewer digits than decimals, we need to pad with leading zeros
	rawLen := len(raw)
	if rawLen <= decimals {
		// Pad with leading zeros: "123" with decimals=6 -> "0000123"
		raw = strings.Repeat("0", decimals-rawLen+1) + raw
		rawLen = len(raw)
	}

	// Split into integer and fractional parts
	// raw = "00003850000" with decimals=6 -> integer="00003", fractional="850000"
	integerPart := raw[:rawLen-decimals]
	fractionalPart := raw[rawLen-decimals:]

	// Trim leading zeros from integer part
	integerPart = strings.TrimLeft(integerPart, "0")
	if integerPart == "" {
		integerPart = "0"
	}

	// Trim trailing zeros from fractional part
	fractionalPart = strings.TrimRight(fractionalPart, "0")

	// Format: integer.fractional (only if fractional part exists)
	var result string
	if fractionalPart == "" {
		result = integerPart
	} else {
		result = integerPart + "." + fractionalPart
	}

	if negative {
		result = "-" + result
	}
	return result
}

// Abbreviate formats a number string with metric suffixes (K, M, B, T).
//
// Examples:
//   - "1234"      -> "1.23K"
//   - "1500000"   -> "1.5M"
//   - "2500000000" -> "2.5B"
//   - "1000000000000" -> "1T"
//   - "999"       -> "999"
//   - "0"         -> "0"
//
// The function preserves precision up to 3 significant digits.
func Abbreviate(s string) string {
	// Handle negative values
	negative := false
	if strings.HasPrefix(s, "-") {
		negative = true
		s = s[1:]
	}

	// Trim leading zeros
	s = strings.TrimLeft(s, "0")
	if s == "" {
		return "0"
	}

	// If value is small, return as-is
	if len(s) <= 3 {
		if negative {
			return "-" + s
		}
		return s
	}

	// Get the significant digits (first 3 digits for precision)
	sigDigits := s
	if len(s) > 3 {
		sigDigits = s[:3]
	}

	// Calculate the suffix based on length
	suffix := ""
	power := 0
	switch {
	case len(s) >= 13:
		suffix = "T"
		power = 12
	case len(s) >= 10:
		suffix = "B"
		power = 9
	case len(s) >= 7:
		suffix = "M"
		power = 6
	case len(s) >= 4:
		suffix = "K"
		power = 3
	}

	// For the suffix, we divide by 10^power to get the scaled value
	// The number of digits before decimal = len(s) - power
	// We have 3 significant digits total, so:
	// - If digits before decimal = 1, show 1.23 (1 before, 2 after)
	// - If digits before decimal = 2, show 12.3 (2 before, 1 after)
	// - If digits before decimal >= 3, show 123 (3 before, 0 after)
	digitsBefore := len(s) - power
	var result string
	if digitsBefore <= 1 {
		// Show 1 digit before decimal, 2 after
		result = sigDigits[:1] + "." + sigDigits[1:]
	} else if digitsBefore == 2 {
		// Show 2 digits before decimal, 1 after
		result = sigDigits[:2] + "." + sigDigits[2:]
	} else {
		// Show all 3 digits, no decimal
		result = sigDigits
	}

	// Remove trailing zeros after decimal point
	result = strings.TrimRight(strings.TrimRight(result, "0"), ".")

	if negative {
		return "-" + result + suffix
	}
	return result + suffix
}

// FormatUnitsWithDecimals is a convenience wrapper that takes decimals as a
// pointer to allow optional specification (nil = no formatting).
func FormatUnitsWithDecimals(raw string, decimals *int) string {
	if decimals == nil {
		return raw
	}
	return FormatUnits(raw, *decimals)
}

// FormatUnitsShort is the DISPLAY formatter over FormatUnits. FormatUnits
// itself keeps full precision (the V5 guards pin that); this is the cap a
// reader can actually take in.
//
//  1. the fractional part is cut to 8 decimal places;
//  2. if that rounds the value to zero, the raw integer is printed as
//     "<grouped> wei" instead — 0 would be a measurement of nothing, and the
//     raw value is what the ledger actually holds;
//  3. a value still carrying more than 8 significant digits is cut to 8 and
//     its trailing fractional zeros are dropped.
//
// The two caps are independent: a long fraction is what step 1 fixes
// (10.38780025 → 10.38780025), a long integer part is what step 3 fixes
// (10.38780025 → 10.3878). Neither ever changes the value's magnitude.
//
// Examples:
//
//	FormatUnitsShort("507901673231880", 18)         → "0.00050790"
//	FormatUnitsShort("50081836", 18)                → "50 081 836 wei"
//	FormatUnitsShort("10387800250000000000", 18)    → "10.3878"
//	FormatUnitsShort("3008", 8)                     → "0.00003008"
//	FormatUnitsShort("9611550000", 6)               → "9611.55"
func FormatUnitsShort(raw string, decimals int) string {
	if raw == "" {
		return ""
	}
	s := FormatUnits(raw, decimals)
	if decimals <= 0 {
		return s
	}

	s = cutFraction(s, 8)
	if isDecimalZero(s) {
		return groupRaw(raw) + " wei"
	}
	return cutSignificant(s, 8)
}

// cutFraction keeps at most n digits after the decimal point.
func cutFraction(s string, n int) string {
	i := strings.IndexByte(s, '.')
	if i < 0 {
		return s
	}
	frac := s[i+1:]
	if len(frac) <= n {
		return s
	}
	return s[:i+1+n]
}

// isDecimalZero reports whether the formatted value is numerically zero. A
// character that is neither a digit nor the decimal point makes the answer
// "not zero": a malformed string is not a measurement of nothing.
func isDecimalZero(s string) bool {
	sawDigit := false
	for _, r := range s {
		if r == '.' {
			continue
		}
		if r < '0' || r > '9' {
			return false
		}
		sawDigit = true
		if r != '0' {
			return false
		}
	}
	return sawDigit
}

// cutSignificant keeps at most max significant digits and drops the trailing
// zeros of the fractional part. Leading zeros of the integer part are not
// significant, and neither are the zeros that pad a fraction up to a decimal
// point — so "0.00050790" keeps all five of its significant digits and is left
// alone, while "10.38780025" loses its last two.
//
// The magnitude is never changed: digits beyond the budget are dropped from
// the fractional end only, so an integer part is truncated by zero-filling,
// not by shortening.
func cutSignificant(s string, max int) string {
	negative := strings.HasPrefix(s, "-")
	body := strings.TrimPrefix(s, "-")

	intPart, fracPart := body, ""
	if i := strings.IndexByte(body, '.'); i >= 0 {
		intPart, fracPart = body[:i], body[i+1:]
	}

	// Position of the first significant digit: the first non-zero of the
	// integer part, otherwise the first non-zero of the fraction.
	sigStart := -1
	for i, r := range intPart {
		if r != '0' {
			sigStart = i
			break
		}
	}
	intSig := 0
	if sigStart >= 0 {
		intSig = len(intPart) - sigStart
	}

	budget := max - intSig
	if budget < 0 {
		budget = 0
	}
	if sigStart < 0 {
		// The integer part is all zeros: spend the whole budget on the
		// fraction, skipping its leading zeros.
		budget = max
	}

	truncated := false
	if budget < len(fracPart) {
		kept := fracPart[:budget]
		if sigStart < 0 {
			// Preserve the zeros that sit between the decimal point and the
			// first significant digit.
			lead := 0
			for lead < len(fracPart) && fracPart[lead] == '0' {
				lead++
			}
			kept = fracPart[:lead]
			if lead+budget <= len(fracPart) {
				kept = fracPart[:lead+budget]
			}
		}
		fracPart = kept
		truncated = true
	}

	// Only a zero the cut itself produced is dropped: "0.00050790" was never
	// truncated and keeps its trailing zero, while "10.387800" was and loses
	// it.
	if truncated {
		fracPart = strings.TrimRight(fracPart, "0")
	}

	out := intPart
	if fracPart != "" {
		out += "." + fracPart
	}
	if negative {
		return "-" + out
	}
	return out
}

// groupRaw groups the digits of a raw integer with a space every three from
// the right — the unit the "… wei" fallback prints. Leading zeros are dropped
// first: they are padding, not value ("0000" prints as "0 wei", not as
// "0 000 wei").
func groupRaw(raw string) string {
	negative := strings.HasPrefix(raw, "-")
	digits := strings.TrimLeft(strings.TrimPrefix(raw, "-"), "0")
	if digits == "" {
		digits = "0"
	}
	var b strings.Builder
	b.Grow(len(digits) + len(digits)/3)
	for i, r := range digits {
		if i > 0 && (len(digits)-i)%3 == 0 && r >= '0' && r <= '9' {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
	}
	if negative {
		return "-" + b.String()
	}
	return b.String()
}
