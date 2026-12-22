package sql

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// spaces has the characters that SQLite treats as space in a value or a type.
const spaces = " \t\n\v\f\r"

var decimalPattern = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)(?:[eE][+-]?[0-9]+)?$`)

// ParseNumber parses a decimal number as SQLite reads it from a text value, with optional spaces around it. The number
// is an int64 if it's an integer in range, and a float64 otherwise. If text isn't a number, ok is false.
func ParseNumber(text string) (number any, ok bool) {
	text = strings.Trim(text, spaces)
	if !decimalPattern.MatchString(text) {
		return nil, false
	}
	if integer, err := strconv.ParseInt(text, 10, 64); err == nil {
		return integer, true
	}
	// The pattern matched, so the only possible error is a number out of range, which SQLite reads as infinity.
	float, err := strconv.ParseFloat(text, 64)
	return float, err == nil || math.IsInf(float, 0)
}

// parseNumberLiteral returns the value of a tokenNumber with an optional sign before it. A statement can also have
// hexadecimal numbers, and underscores between digits. If a hexadecimal number has more than 64 bits, ok is false.
func parseNumberLiteral(sign, digits string) (number any, ok bool) {
	digits = withoutSeparators(digits)
	hexDigits, isHex := strings.CutPrefix(strings.ToLower(digits), "0x")
	if !isHex {
		return ParseNumber(sign + digits)
	}
	bits, err := strconv.ParseUint(hexDigits, 16, 64)
	integer := int64(bits)
	if sign == "-" {
		integer = -integer
	}
	isInRange := sign != "-" || bits != 1<<63
	return integer, err == nil && isInRange
}

func withoutSeparators(digits string) string {
	return strings.ReplaceAll(digits, "_", "")
}
