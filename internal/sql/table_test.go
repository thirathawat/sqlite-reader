package sql

import (
	"math"
	"reflect"
	"testing"
)

func TestParseCreateTable(t *testing.T) {
	column := func(name string, affinity Affinity) Column {
		return Column{Name: name, Affinity: affinity, Collation: "binary"}
	}
	rowID := func(name string) Column {
		return Column{Name: name, Affinity: IntegerAffinity, Collation: "binary", IsRowID: true}
	}
	withDefault := func(name string, affinity Affinity, value any) Column {
		return Column{Name: name, Affinity: affinity, Collation: "binary", Default: value}
	}
	tests := map[string]struct {
		statement string
		want      []Column
	}{
		"type affinities": {
			statement: `CREATE TABLE t (a, b BIGINT, c VARCHAR(10), d CLOB, e "text", f BLOB, g REAL, h FLOAT,
				i DOUBLE PRECISION, j DECIMAL(10, 5), k BOOLEAN, l CHARINT, m ANY)`,
			want: []Column{
				column("a", BlobAffinity), column("b", IntegerAffinity), column("c", TextAffinity),
				column("d", TextAffinity), column("e", TextAffinity), column("f", BlobAffinity),
				column("g", RealAffinity), column("h", RealAffinity), column("i", RealAffinity),
				column("j", NumericAffinity), column("k", NumericAffinity), column("l", IntegerAffinity),
				column("m", NumericAffinity),
			},
		},
		"names and comments": {
			statement: "create table [my table] ( -- first, (\n\"a\"\"b\" int, /* , */ `c d` text, [e f] int, 'g' int, ชื่อ text, \"primary\" int)",
			want: []Column{
				column(`a"b`, IntegerAffinity), column("c d", TextAffinity), column("e f", IntegerAffinity),
				column("g", IntegerAffinity), column("ชื่อ", TextAffinity), column("primary", IntegerAffinity),
			},
		},
		"row ID in the column":   {statement: "CREATE TABLE t (id INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT)", want: []Column{rowID("id")}},
		"row ID in a constraint": {statement: "CREATE TABLE t (id integer, CONSTRAINT k PRIMARY KEY (\"ID\" DESC))", want: []Column{rowID("id")}},
		"row ID in extra parentheses": {
			statement: "CREATE TABLE t (id INTEGER, PRIMARY KEY (((id)) COLLATE nocase DESC))",
			want:      []Column{rowID("id")},
		},
		"row ID after another clause": {statement: "CREATE TABLE t (id INTEGER DEFERRABLE PRIMARY KEY)", want: []Column{rowID("id")}},
		"other space characters":      {statement: "CREATE TABLE t (id \v\ufeffINTEGER PRIMARY KEY)", want: []Column{rowID("id")}},
		"types as SQLite reads them": {
			statement: `CREATE TABLE t (a DECIMAL /* printed */ (10), b DOUBLE -- point
				PRECISION, c "", d "TEXT", e real "x", f 'integer' /* text */)`,
			want: []Column{
				column("a", IntegerAffinity), column("b", IntegerAffinity), column("c", NumericAffinity),
				column("d", TextAffinity), column("e", RealAffinity), column("f", IntegerAffinity),
			},
		},
		"key with another type":        {statement: "CREATE TABLE t (id INT PRIMARY KEY)", want: []Column{column("id", IntegerAffinity)}},
		"descending key in the column": {statement: "CREATE TABLE t (id INTEGER PRIMARY KEY DESC)", want: []Column{column("id", IntegerAffinity)}},
		"key over two columns": {
			statement: "CREATE TABLE t (a INTEGER, b INTEGER, PRIMARY KEY (a, b))",
			want:      []Column{column("a", IntegerAffinity), column("b", IntegerAffinity)},
		},
		"other constraints": {
			statement: `CREATE TABLE t (a INTEGER CHECK (a IN (1, 2)) REFERENCES u (a) ON DELETE SET DEFAULT, b,
				UNIQUE (a), CHECK (b > ','), FOREIGN KEY (b) REFERENCES u (b))`,
			want: []Column{column("a", IntegerAffinity), column("b", BlobAffinity)},
		},
		"collations": {
			statement: "CREATE TABLE t (a TEXT COLLATE nocase, b TEXT CHECK (b = 'x' COLLATE NOCASE))",
			want:      []Column{{Name: "a", Affinity: TextAffinity, Collation: "nocase"}, column("b", TextAffinity)},
		},
		"strict table": {
			statement: "CREATE TABLE t (a ANY, b INT) STRICT",
			want:      []Column{column("a", BlobAffinity), column("b", IntegerAffinity)},
		},
		"defaults": {
			statement: `CREATE TABLE t (a DEFAULT 5, b DEFAULT -9223372036854775808, c DEFAULT +1.5, d DEFAULT 'it''s', e DEFAULT word,
				f DEFAULT "quoted", g DEFAULT x'4a', h DEFAULT NULL, i DEFAULT TRUE, j DEFAULT ((7)), k DEFAULT 9223372036854775808 NOT NULL,
				l TEXT DEFAULT 7.50, m TEXT DEFAULT -7.50)`,
			want: []Column{
				withDefault("a", BlobAffinity, int64(5)), withDefault("b", BlobAffinity, int64(math.MinInt64)),
				withDefault("c", BlobAffinity, 1.5), withDefault("d", BlobAffinity, "it's"),
				withDefault("e", BlobAffinity, "word"), withDefault("f", BlobAffinity, "quoted"),
				withDefault("g", BlobAffinity, []byte("J")), column("h", BlobAffinity),
				withDefault("i", BlobAffinity, int64(1)), withDefault("j", BlobAffinity, int64(7)),
				withDefault("k", BlobAffinity, float64(1<<63)),
				withDefault("l", TextAffinity, "7.50"), withDefault("m", TextAffinity, "-7.50"),
			},
		},
		"repeated clauses": {
			statement: "CREATE TABLE t (a TEXT COLLATE nocase COLLATE binary DEFAULT 1.5 DEFAULT 'x' REFERENCES u (a) ON UPDATE SET DEFAULT NOT NULL)",
			want:      []Column{withDefault("a", TextAffinity, "x")},
		},
		"default beside a foreign key action": {
			statement: "CREATE TABLE t (a REFERENCES u (a) ON DELETE SET DEFAULT DEFAULT 5)",
			want:      []Column{withDefault("a", BlobAffinity, int64(5))},
		},
		"names that differ only in non-ASCII case": {
			statement: `CREATE TABLE t ("É" INTEGER, "é" INTEGER, PRIMARY KEY ("é"))`,
			want:      []Column{column("É", IntegerAffinity), rowID("é")},
		},
		"names that look like keywords": {
			statement: "CREATE TABLE t (a int, prımary int, b text checK (b), uniqueſ int)",
			want: []Column{
				column("a", IntegerAffinity), column("prımary", IntegerAffinity), column("b", TextAffinity),
				column("uniqueſ", IntegerAffinity),
			},
		},
		"empty name without a key": {
			statement: `CREATE TABLE t (a, "" INTEGER, UNIQUE (a))`,
			want:      []Column{column("a", BlobAffinity), column("", IntegerAffinity)},
		},
		"numbers in other forms": {
			statement: "CREATE TABLE t (a DEFAULT 0xff, b DEFAULT -0x10, c DEFAULT 0xFFFFFFFFFFFFFFFF, d DEFAULT 1_000.5, f DEFAULT 0xf_F, e CHECK (e < 0x1F))",
			want: []Column{
				withDefault("a", BlobAffinity, int64(255)), withDefault("b", BlobAffinity, int64(-16)),
				withDefault("c", BlobAffinity, int64(-1)), withDefault("d", BlobAffinity, 1000.5),
				withDefault("f", BlobAffinity, int64(255)), column("e", BlobAffinity),
			},
		},
		"clause after a default in parentheses": {
			statement: "CREATE TABLE t (a DEFAULT ((7)) NOT NULL, b DEFAULT (8) COLLATE nocase)",
			want: []Column{
				withDefault("a", BlobAffinity, int64(7)),
				{Name: "b", Affinity: BlobAffinity, Collation: "nocase", Default: int64(8)},
			},
		},
		"defaults that need evaluation": {
			statement: `CREATE TABLE t (a DEFAULT (1 + 2), b DEFAULT CURRENT_TIMESTAMP, c DEFAULT (abs(1)), d DEFAULT -'1',
				e DEFAULT (-1 + 2), f DEFAULT ((1) + 2),
				g DEFAULT -0x8000000000000000)`,
			want: []Column{
				{Name: "a", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "b", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "c", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "d", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "e", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "f", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
				{Name: "g", Affinity: BlobAffinity, Collation: "binary", HasComputedDefault: true},
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := ParseCreateTable(tt.statement)
			if err != nil {
				t.Fatalf("ParseCreateTable(%q) error = %v", tt.statement, err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("ParseCreateTable(%q) =\n%+v\nwant\n%+v", tt.statement, got, tt.want)
			}
		})
	}
}

func TestParseCreateTableRejectsUnsupportedTables(t *testing.T) {
	tests := map[string]string{
		"without row IDs":       "CREATE TABLE t (a PRIMARY KEY) STRICT, WITHOUT ROWID",
		"virtual table":         "CREATE VIRTUAL TABLE t USING fts5 (a)",
		"generated column":      "CREATE TABLE t (a, b GENERATED ALWAYS AS (a + 1))",
		"short generated form":  "CREATE TABLE t (a, b INT AS (a + 1) STORED)",
		"no columns":            "CREATE TABLE t",
		"empty definition":      "CREATE TABLE t (a, , b)",
		"unterminated list":     "CREATE TABLE t (a, b",
		"unterminated name":     `CREATE TABLE t ("a)`,
		"comment to the end":    "CREATE TABLE t (a /* b)",
		"default without value": "CREATE TABLE t (a DEFAULT, b",
		"blob with odd digits":  "CREATE TABLE t (a DEFAULT x'123')",
		"number with a letter":  "CREATE TABLE t (a DEFAULT 12z)",
		"separator at the end":  "CREATE TABLE t (a DEFAULT 0xf_)",
		"symbol after a name":   "CREATE TABLE t (a +)",
		"number after a name":   "CREATE TABLE t (a 5)",
		"hex without digits":    "CREATE TABLE t (a DEFAULT 0x)",
		"another kind of value": "CREATE TABLE t (5)",
	}
	for name, statement := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := ParseCreateTable(statement); err == nil {
				t.Errorf("ParseCreateTable(%q) = %+v, want an error", statement, got)
			}
		})
	}
}
