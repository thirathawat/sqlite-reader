package query

import (
	"math"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
)

func TestText(t *testing.T) {
	tests := []struct {
		value dbfile.Value
		want  string
	}{
		{nil, ""},
		{int64(math.MinInt64), "-9223372036854775808"},
		{"a|b\n", "a|b\n"},
		{[]byte{'A', 0xff}, "A\xff"},
		{5.0, "5.0"},
		{math.Copysign(0, -1), "0.0"},
		{0.1, "0.1"},
		{-1234567.891, "-1234567.891"},
		{0.0001, "0.0001"},
		{0.00001, "1.0e-05"},
		{2.5e-10, "2.5e-10"},
		{1e16, "10000000000000000.0"},
		{1e17, "1.0e+17"},
		{1.7976931348623157e308, "1.7976931348623157e+308"},
		{math.Inf(1), "Inf"},
		{math.Inf(-1), "-Inf"},
	}
	for _, tt := range tests {
		if got := Text(tt.value); got != tt.want {
			t.Errorf("Text(%#v) = %q, want %q", tt.value, got, tt.want)
		}
	}
}
