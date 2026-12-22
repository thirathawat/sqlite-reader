package sql

import (
	"math"
	"reflect"
	"testing"
)

func TestParseSelect(t *testing.T) {
	tests := map[string]struct {
		query string
		want  Select
	}{
		"all columns": {query: "SELECT * FROM t", want: Select{Table: "t", Result: AllColumns, Limit: math.MaxInt64}},
		"row count":   {query: "select count ( * ) from t;", want: Select{Table: "t", Result: RowCount, Limit: math.MaxInt64}},
		"column named count": {
			query: "SELECT count FROM t",
			want:  Select{Table: "t", Result: NamedColumns, Columns: []string{"count"}, Limit: math.MaxInt64},
		},
		"quoted names": {
			query: "SELECT \"first name\", `b`, [c]\nFROM \"my table\" -- note\n",
			want:  Select{Table: "my table", Result: NamedColumns, Columns: []string{"first name", "b", "c"}, Limit: math.MaxInt64},
		},
		"words that are also keywords": {
			query: `SELECT key, "current_date", "$a" FROM left`,
			want:  Select{Table: "left", Result: NamedColumns, Columns: []string{"key", "current_date", "$a"}, Limit: math.MaxInt64},
		},
		"limit":      {query: "SELECT * FROM t LIMIT 10 ; ;", want: Select{Table: "t", Result: AllColumns, Limit: 10}},
		"zero limit": {query: "SELECT * FROM t LIMIT 0", want: Select{Table: "t", Result: AllColumns}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseSelect(tt.query)
			if err != nil {
				t.Fatalf("ParseSelect(%q) error = %v", tt.query, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseSelect(%q) = %+v, want %+v", tt.query, got, tt.want)
			}
		})
	}
}

func TestParseSelectRejectsOtherStatements(t *testing.T) {
	queries := []string{
		"", ";", "DELETE FROM t", "SELECT", "SELECT FROM t", "SELECT a t", "SELECT a, FROM t", "SELECT 'a' FROM t",
		"SELECT *, a FROM t", "SELECT count(a) FROM t", "SELECT count(*), a FROM t", "SELECT sum(a) FROM t",
		"SELECT a AS b FROM t", "SELECT * FROM", "SELECT * FROM 't'", "SELECT * FROM t, u", "SELECT * FROM t JOIN u",
		"SELECT * FROM t ORDER BY a", "SELECT * FROM t LIMIT", "SELECT * FROM t LIMIT -1", "SELECT * FROM t LIMIT 1.5",
		"SELECT * FROM t LIMIT 'a'", "SELECT * FROM t LIMIT 1 OFFSET 2", "SELECT * FROM t LIMIT 1, 2",
		"SELECT distinct FROM t", "SELECT null FROM t", "SELECT Current_Date FROM t", "SELECT $a FROM t", "SELECT * FROM select",
		"SELECT * FROM t LIMIT 0xFFFFFFFFFFFFFFFF", "SELECT * FROM t; SELECT * FROM u", `SELECT "a FROM t`,
	}
	for _, query := range queries {
		if got, err := ParseSelect(query); err == nil {
			t.Errorf("ParseSelect(%q) = %+v, want an error", query, got)
		}
	}
}
