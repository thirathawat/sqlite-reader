package sql

import "testing"

func TestTerminate(t *testing.T) {
	tests := map[string]struct {
		statement string
		want      string
	}{
		"no comment":            {statement: "CREATE TABLE t (a)", want: "CREATE TABLE t (a);"},
		"comment in the middle": {statement: "CREATE TABLE t (a -- note\n)", want: "CREATE TABLE t (a -- note\n);"},
		"line comment at the end": {
			statement: "CREATE VIEW v AS SELECT 1 -- note",
			want:      "CREATE VIEW v AS SELECT 1 -- note\n;",
		},
		"open comment at the end": {
			statement: "CREATE VIEW v AS SELECT 1 /* note",
			want:      "CREATE VIEW v AS SELECT 1 /* note*/;",
		},
		"comment marks in text": {
			statement: "CREATE TABLE t (a DEFAULT '-- /*')",
			want:      "CREATE TABLE t (a DEFAULT '-- /*');",
		},
		"comment after a hex number": {
			statement: "CREATE VIEW v AS SELECT 0x10 -- note",
			want:      "CREATE VIEW v AS SELECT 0x10 -- note\n;",
		},
		"text that isn't SQL": {statement: "'", want: "';"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if got := Terminate(tt.statement); got != tt.want {
				t.Errorf("Terminate(%q) = %q, want %q", tt.statement, got, tt.want)
			}
		})
	}
}
