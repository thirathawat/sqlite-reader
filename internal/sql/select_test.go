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

func TestParseSelectReadsConditions(t *testing.T) {
	tests := map[string]struct {
		clause string
		want   []Condition
	}{
		"equal":            {clause: "a = 1", want: []Condition{{Column: "a", Operator: Equal, Value: int64(1)}}},
		"equal, long form": {clause: "a == 1", want: []Condition{{Column: "a", Operator: Equal, Value: int64(1)}}},
		"not equal":        {clause: "a != 1.5", want: []Condition{{Column: "a", Operator: NotEqual, Value: 1.5}}},
		"not equal, SQL form": {
			clause: "a <> 'it''s'",
			want:   []Condition{{Column: "a", Operator: NotEqual, Value: "it's"}},
		},
		"less":             {clause: "a < -9223372036854775808", want: []Condition{{Column: "a", Operator: Less, Value: int64(math.MinInt64)}}},
		"less or equal":    {clause: "a <= + 2", want: []Condition{{Column: "a", Operator: LessOrEqual, Value: int64(2)}}},
		"greater":          {clause: `"a" > x'4a'`, want: []Condition{{Column: "a", Operator: Greater, Value: []byte("J")}}},
		"greater or equal": {clause: "a >= 9223372036854775808", want: []Condition{{Column: "a", Operator: GreaterOrEqual, Value: float64(1 << 63)}}},
		"equal to null":    {clause: "a = NULL", want: []Condition{{Column: "a", Operator: Equal}}},
		"other number forms": {
			clause: "a = -0x10 AND a = 1_000",
			want:   []Condition{{Column: "a", Operator: Equal, Value: int64(-16)}, {Column: "a", Operator: Equal, Value: int64(1000)}},
		},
		"is null":     {clause: "a is null", want: []Condition{{Column: "a", Operator: IsNull}}},
		"is not null": {clause: "a IS NOT NULL", want: []Condition{{Column: "a", Operator: IsNotNull}}},
		"several": {
			clause: "a = 1 AND b IS NULL and c < 'x'",
			want: []Condition{
				{Column: "a", Operator: Equal, Value: int64(1)},
				{Column: "b", Operator: IsNull},
				{Column: "c", Operator: Less, Value: "x"},
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			query := "SELECT * FROM t WHERE " + tt.clause + " LIMIT 3"
			got, err := ParseSelect(query)
			if err != nil {
				t.Fatalf("ParseSelect(%q) error = %v", query, err)
			}
			want := Select{Table: "t", Result: AllColumns, Where: tt.want, Limit: 3}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("ParseSelect(%q) = %+v, want %+v", query, got, want)
			}
		})
	}
}

func TestParseSelectRejectsOtherConditions(t *testing.T) {
	clauses := []string{
		"", "a", "a =", "= 1", "1 = a", "a = b", `a = "b"`, "a = 1 OR b = 2", "a = 1 AND", "a = 1 b = 2", "NOT a = 1",
		"(a = 1)", "a = (1)", "a = 1 + 2", "a = - - 1", "a = -'1'", "a = -x'35'", "a '=' 1", "a IS 1", "a IS NOT 1", "a NOT NULL", "a LIKE 'x'",
		"a IN (1)", "a BETWEEN 1 AND 2", "a = 0x10000000000000000", "a = TRUE", "a || 'x'",
	}
	for _, clause := range clauses {
		query := "SELECT * FROM t WHERE " + clause
		if got, err := ParseSelect(query); err == nil {
			t.Errorf("ParseSelect(%q) = %+v, want an error", query, got)
		}
	}
}

func TestParseSelectDescribesTheError(t *testing.T) {
	tests := map[string]string{
		"SELECT * FROM t OR":             `found "OR", which isn't supported here`,
		"SELECT * FROM t WHERE a = 1 OR": `found "OR", which isn't supported here`,
		"SELECT * FROM t LIMIT 1 OR":     `found "OR", which isn't supported here`,
		"SELECT * FROM t; WHERE a = 1":   `found "WHERE", which isn't supported here`,
		"SELECT * FROM t WHERE a = b":    `found "b" where the statement needs a number, a string in single quotes, a blob, or NULL`,
	}
	for query, want := range tests {
		if _, err := ParseSelect(query); err == nil || err.Error() != want {
			t.Errorf("ParseSelect(%q) returned the error %v, want %s", query, err, want)
		}
	}
}
