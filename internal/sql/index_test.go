package sql

import "testing"

func TestIndexedColumn(t *testing.T) {
	tests := map[string]struct {
		statement string
		want      string
		wantOK    bool
	}{
		"plain":           {statement: "CREATE INDEX i ON t (a)", want: "a", wantOK: true},
		"unique, quoted":  {statement: `CREATE UNIQUE INDEX "on" ON [t] ("my column" ASC)`, want: "my column", wantOK: true},
		"descending":      {statement: "CREATE INDEX i ON t (a DESC)"},
		"other collation": {statement: "CREATE INDEX i ON t (a COLLATE NOCASE)"},
		"two columns":     {statement: "CREATE INDEX i ON t (a, b)"},
		"expression":      {statement: "CREATE INDEX i ON t (lower(a))"},
		"keyword":         {statement: "CREATE INDEX i ON t (NULL)"},
		"quoted keyword":  {statement: `CREATE INDEX i ON t ("null")`, want: "null", wantOK: true},
		"partial":         {statement: "CREATE INDEX i ON t (a) WHERE a > 1"},
		"constraint":      {statement: ""},
		"broken":          {statement: `CREATE INDEX i ON t ("a`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, ok := IndexedColumn(tt.statement)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("IndexedColumn(%q) = %q, %t, want %q, %t", tt.statement, got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
