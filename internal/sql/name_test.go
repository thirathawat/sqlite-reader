package sql

import "testing"

func TestIsSameName(t *testing.T) {
	tests := []struct {
		a, b string
		want bool
	}{
		{"Name_1", "nAME_1", true},
		{"name", "names", false},
		{"[", "{", false},
		{"É", "é", false},
		{"\xff", "\xfe", false},
	}
	for _, tt := range tests {
		if got := IsSameName(tt.a, tt.b); got != tt.want {
			t.Errorf("IsSameName(%q, %q) = %t, want %t", tt.a, tt.b, got, tt.want)
		}
	}
}
