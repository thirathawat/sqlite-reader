package query

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

// Text returns a value as SQLite converts it to text. NULL becomes an empty string, and a blob keeps its bytes.
func Text(value dbfile.Value) string {
	switch value := value.(type) {
	case nil:
		return ""
	case int64:
		return strconv.FormatInt(value, 10)
	case float64:
		return formatFloat(value)
	case string:
		return value
	case []byte:
		return string(value)
	default:
		panic(fmt.Sprintf("value of type %T, which no storage class has", value))
	}
}

// formatFloat returns the shortest text that reads back as the same number. It always has a decimal point, so that
// the text differs from an integer.
func formatFloat(float float64) string {
	switch {
	case math.IsInf(float, 0):
		return strings.TrimPrefix(strconv.FormatFloat(float, 'g', -1, 64), "+")
	case float == 0:
		// SQLite doesn't show the sign of a negative zero.
		return "0.0"
	}

	text := strconv.FormatFloat(float, 'e', -1, 64)
	mantissa, exponent, _ := strings.Cut(text, "e")
	// SQLite uses an exponent only for numbers outside this range.
	if magnitude := math.Abs(float); magnitude >= 1e-4 && magnitude < 1e17 {
		mantissa, exponent = strconv.FormatFloat(float, 'f', -1, 64), ""
	}
	if !strings.Contains(mantissa, ".") {
		mantissa += ".0"
	}
	if exponent == "" {
		return mantissa
	}
	return mantissa + "e" + exponent
}

// convert returns a value as a column with the given affinity stores it.
func convert(value dbfile.Value, affinity sql.Affinity) dbfile.Value {
	switch affinity {
	case sql.TextAffinity:
		switch value.(type) {
		case int64, float64:
			return Text(value)
		}
	case sql.NumericAffinity, sql.IntegerAffinity:
		return wholeAsInteger(parseText(value))
	case sql.RealAffinity:
		value = parseText(value)
		if integer, ok := value.(int64); ok {
			return float64(integer)
		}
	}
	return value
}

// parseText returns the number in a text value. It returns other values, and text that isn't a number, as they are.
func parseText(value dbfile.Value) dbfile.Value {
	if text, ok := value.(string); ok {
		if number, ok := sql.ParseNumber(text); ok {
			return number
		}
	}
	return value
}

// wholeAsInteger returns a floating-point number without a fraction as an integer if it's in range. It returns other
// values as they are.
func wholeAsInteger(value dbfile.Value) dbfile.Value {
	float, ok := value.(float64)
	if ok && float == math.Trunc(float) && float > math.MinInt64 && float < math.MaxInt64 {
		return int64(float)
	}
	return value
}
