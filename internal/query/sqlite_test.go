package query

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

// sqliteResults returns what sqlite3 prints for each statement on the database at path.
func sqliteResults(t *testing.T, path string, statements []string) []string {
	t.Helper()
	const separator = "-- next result --\n"
	script := strings.Join(statements, ";\n.print "+separator) + ";"
	results := strings.Split(sqlitetest.Run(t, path, script), separator)
	if len(results) != len(statements) {
		t.Fatalf("sqlite3 returned %d results for %d statements", len(results), len(statements))
	}
	return results
}

func TestRunMatchesSQLite(t *testing.T) {
	tests := map[string]struct {
		script     string
		statements []string
	}{
		"results": {
			script: `PRAGMA page_size = 512;
				CREATE TABLE "My Table" (id INTEGER PRIMARY KEY, name TEXT, price REAL, extra);
				WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 300)
				INSERT INTO "My Table" SELECT i * 3, 'name ' || i, i, CASE i % 3 WHEN 0 THEN NULL WHEN 1 THEN i * 1.5 ELSE x'4142' END FROM n;
				CREATE TABLE empty (a);
				CREATE TABLE hidden (rowid TEXT, a);
				INSERT INTO hidden VALUES ('not an ID', 1);`,
			statements: []string{
				`SELECT * FROM "My Table"`,
				`SELECT NAME, id, name FROM [my table]`,
				`SELECT rowid, oid, _ROWID_ FROM "My Table" LIMIT 5`,
				`SELECT count(*) FROM "My Table"`,
				`SELECT count(*) FROM "My Table" LIMIT 1`,
				`SELECT count(*) FROM "My Table" LIMIT 0`,
				`SELECT * FROM "My Table" LIMIT 0`,
				`SELECT * FROM "My Table" LIMIT 1000`,
				`SELECT * FROM empty`,
				`SELECT count(*) FROM empty`,
				`SELECT rowid, oid FROM hidden`,
			},
		},
		"names": {
			script: `CREATE TABLE t ("É" INTEGER, "é" INTEGER, PRIMARY KEY ("é")); INSERT INTO t VALUES (7, 1);
				CREATE TABLE u (a, "" INTEGER, UNIQUE (a)); INSERT INTO u VALUES (7, 42);
				CREATE TABLE v (a INT, prımary INT); INSERT INTO v VALUES (1, 2);`,
			statements: []string{"SELECT * FROM t", `SELECT "é" FROM t`, "SELECT * FROM u", "SELECT * FROM v"},
		},
		"unusual definitions": {
			script: `CREATE TABLE t (id INTEGER, b, PRIMARY KEY ((id))); INSERT INTO t VALUES (7, 1);
				CREATE TABLE u (id INTEGER DEFERRABLE PRIMARY KEY, total DECIMAL /* printed on the receipt */ (10, 2), weight DOUBLE -- floating point
					PRECISION, empty "" DEFAULT 5.0);
				INSERT INTO u VALUES (7, 7, 170, 5.0);
				ALTER TABLE u ADD COLUMN code VARCHAR /* hint */ (10) DEFAULT '007';
				CREATE TABLE current_date (current_date TEXT); INSERT INTO current_date VALUES ('stored');`,
			statements: []string{"SELECT * FROM t", "SELECT * FROM u", "SELECT * FROM current_date", `SELECT "current_date" FROM current_date`},
		},
		"unusual types": {
			script:     unusualTypesScript(),
			statements: unusualTypesStatements(),
		},
		"columns added later": {
			script: `CREATE TABLE t (a);
				INSERT INTO t VALUES (1);
				ALTER TABLE t ADD COLUMN none TEXT;
				ALTER TABLE t ADD COLUMN text_number TEXT DEFAULT 5;
				ALTER TABLE t ADD COLUMN text_decimal TEXT DEFAULT 7.50;
				ALTER TABLE t ADD COLUMN text_negative TEXT DEFAULT -7.50;
				ALTER TABLE t ADD COLUMN text_zeros TEXT DEFAULT 007;
				ALTER TABLE t ADD COLUMN text_negative_zero TEXT DEFAULT -0;
				ALTER TABLE t ADD COLUMN hex DEFAULT 0x10;
				ALTER TABLE t ADD COLUMN integer_float INTEGER DEFAULT 7.0;
				ALTER TABLE t ADD COLUMN real_integer REAL DEFAULT 7;
				ALTER TABLE t ADD COLUMN real_text REAL DEFAULT '4';
				ALTER TABLE t ADD COLUMN integer_text INTEGER DEFAULT ' 7.0 ';
				ALTER TABLE t ADD COLUMN numeric_text NUMERIC DEFAULT '1e3';
				ALTER TABLE t ADD COLUMN large_text INT DEFAULT '99999999999999999999';
				ALTER TABLE t ADD COLUMN word INT DEFAULT 'word';
				ALTER TABLE t ADD COLUMN untyped DEFAULT '7.0';
				INSERT INTO t (a) VALUES (2);`,
			statements: []string{"SELECT * FROM t"},
		},
		"comparisons": {
			script: `CREATE TABLE inputs (v);
				INSERT INTO inputs VALUES (NULL), (0), (5), (-5), (5.0), (5.5), (9007199254740993), (9007199254740992.0),
					(9223372036854775807), (9223372036854775807.0), (-9223372036854775808), (1e999), (-1e999), (''), ('5'), ('5.0'),
					(' 5 '), ('5e0'), ('0x5'), ('abc'), ('ABC'), ('Abc '), ('abc  '), ('ab'), ('é'), ('É'), (x''), (x'35'), (x'616263'), (x'ff');
				CREATE TABLE t (id INTEGER PRIMARY KEY, untyped, words TEXT, whole INT, fraction REAL, amount NUMERIC, bytes BLOB,
					folded TEXT COLLATE NOCASE, trimmed TEXT COLLATE RTRIM);
				INSERT INTO t (untyped, words, whole, fraction, amount, bytes, folded, trimmed) SELECT v, v, v, v, v, v, v, v FROM inputs;
				ALTER TABLE t ADD COLUMN later INT DEFAULT '5';`,
			statements: comparisonStatements(),
		},
		"several conditions": {
			script: "CREATE TABLE t (a, b); INSERT INTO t VALUES (1, 1), (1, 2), (2, 1), (1, 3), (1, 2);",
			statements: []string{
				"SELECT rowid FROM t WHERE a = 1 AND b = 2",
				"SELECT rowid FROM t WHERE b = 2 AND a = 1 LIMIT 1",
				"SELECT rowid FROM t WHERE b > 1 AND b < 3 AND a IS NOT NULL",
				"SELECT count(*) FROM t WHERE a = 1 AND b != 3",
				"SELECT count(*) FROM t WHERE a = 1 LIMIT 1",
			},
		},
		"indexes on two tables": {
			script: `CREATE TABLE other (a); INSERT INTO other VALUES (1), (2); CREATE INDEX other_a ON other (a);
				CREATE TABLE t (a); INSERT INTO t VALUES (NULL), (5), (7), (9); CREATE INDEX t_a ON t (a);`,
			statements: []string{
				"SELECT rowid, a FROM t WHERE a = 5", "SELECT rowid, a FROM t WHERE a > 6", "SELECT rowid, a FROM t WHERE a != 8",
				"SELECT rowid FROM t WHERE a IS NULL",
			},
		},
		"index on an expression": {
			script:     `CREATE TABLE t ("null", b); INSERT INTO t VALUES (5, 1); CREATE INDEX t_null ON t (NULL);`,
			statements: []string{`SELECT b FROM t WHERE "null" = 5`},
		},
		"lookups": {
			script: `PRAGMA page_size = 512;
				CREATE TABLE t (id INTEGER PRIMARY KEY, words TEXT, folded TEXT COLLATE NOCASE, amount REAL, untyped, part TEXT, down TEXT, other TEXT);
				WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 600)
				INSERT INTO t SELECT i * 2, 'w' || (i % 50), CASE i % 2 WHEN 0 THEN 'Case' ELSE 'cASE' END || (i % 40), i % 30,
					CASE i % 3 WHEN 0 THEN i % 20 WHEN 1 THEN '' || (i % 20) ELSE (i % 20) + 0.0 END, 'p' || (i % 10), 'd' || (i % 10), 'O' || (i % 10) FROM n;
				INSERT INTO t (id) VALUES (-5);
				CREATE INDEX t_words ON t (words);
				CREATE INDEX t_folded ON t (folded);
				CREATE INDEX t_amount ON t (amount);
				CREATE INDEX t_untyped ON t (untyped);
				CREATE INDEX t_part ON t (part) WHERE id > 600;
				CREATE INDEX t_down ON t (down DESC);
				CREATE INDEX t_other ON t (other COLLATE NOCASE);
				ALTER TABLE t ADD COLUMN later INT DEFAULT 7;
				CREATE INDEX t_later ON t (later);
				INSERT INTO t (id) VALUES (-9223372036854775808);`,
			statements: []string{
				"SELECT * FROM t WHERE words = 'w7'",
				"SELECT id FROM t WHERE words = 'missing'",
				"SELECT id FROM t WHERE words = NULL",
				"SELECT id FROM t WHERE words = 'w7' AND id > 400 LIMIT 2",
				"SELECT id FROM t WHERE id > 400 AND words = 'w7'",
				"SELECT count(*) FROM t WHERE folded = 'CASE7'",
				"SELECT id FROM t WHERE amount = 7",
				"SELECT id FROM t WHERE amount = '7.0'",
				"SELECT id FROM t WHERE untyped = 7",
				"SELECT id FROM t WHERE untyped = '7'",
				"SELECT id FROM t WHERE part = 'p3'",
				"SELECT id FROM t WHERE down = 'd3'",
				"SELECT id FROM t WHERE other = 'o3'",
				"SELECT count(*) FROM t WHERE later = 7",
				"SELECT * FROM t WHERE id = 400",
				"SELECT id FROM t WHERE rowid = '400.0'",
				"SELECT id FROM t WHERE id = 401",
				"SELECT id FROM t WHERE id = 400.5",
				"SELECT id FROM t WHERE id = -5",
				"SELECT id FROM t WHERE id = 'x'",
				"SELECT id FROM t WHERE id = 9223372036854775808",
				"SELECT id FROM t WHERE id = -9223372036854775809",
				"SELECT id FROM t WHERE id = 400 AND words = 'w0'",
				"SELECT id FROM t WHERE id = 400 AND words = 'w1'",
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := sqlitetest.Create(t, tt.script)
			file := openFile(t, path)
			for i, want := range sqliteResults(t, path, tt.statements) {
				got, err := runText(file, tt.statements[i])
				if err != nil || got != want {
					t.Errorf("Run(%q) =\n%s\nand the error %v, want\n%s", tt.statements[i], got, err, want)
				}
			}
		})
	}
}

// unusualTypes are types that SQLite accepts, but reads differently from how they look.
var unusualTypes = []string{
	"INTEGER GENERATED", "INTEGER GENERATED ALWAYS", "INTEGER /* c */ GENERATED ALWAYS", "INTEGER GENERATED /* c */ ALWAYS",
	"INTEGERGENERATED ALWAYS", "INTEGER ALWAYS", "INTEGER          ALWAYS", "GENERATED ALWAYS", "GENERATED REAL",
	`"INTEGER"`, `"INTEGER" foo`, `"INTEGER" GENERATED ALWAYS`, `"a" REAL`, `""`, `"" REAL`, `"" int`, "'real' int",
	"[text] real", "`blob` int", `real "x"`, `"in""t"`, `"a" /* real */ b`,
	"[real] integer", "[a] realm", "[decimal] /* real */ (10)", "[nvarchar](50)", `[real] "integer"`, "[]", "[] real",
	"[INTEGER]", "[INTEGER] foo", `[INTEGER] "x"`,
}

// unusualTypesScript creates three tables for each type: with the type in a column key, in a key constraint, and in a
// column that is newer than the row.
func unusualTypesScript() string {
	var script strings.Builder
	for i, typeName := range unusualTypes {
		fmt.Fprintf(&script, "CREATE TABLE key%d (c %s PRIMARY KEY, b); INSERT INTO key%d VALUES (70, 1);\n", i, typeName, i)
		fmt.Fprintf(&script, "CREATE TABLE constraint%d (c %s, b, PRIMARY KEY (c)); INSERT INTO constraint%d VALUES (70, 1);\n", i, typeName, i)
		fmt.Fprintf(&script, "CREATE TABLE added%d (a); INSERT INTO added%d VALUES (1);\n", i, i)
		fmt.Fprintf(&script, "ALTER TABLE added%d ADD COLUMN c %s DEFAULT '7.0';\n", i, typeName)
	}
	return script.String()
}

func unusualTypesStatements() []string {
	var statements []string
	for i := range unusualTypes {
		statements = append(statements,
			fmt.Sprintf("SELECT rowid, c, b FROM key%d", i),
			fmt.Sprintf("SELECT rowid, c, b FROM constraint%d", i),
			fmt.Sprintf("SELECT c FROM added%d", i))
	}
	return statements
}

// comparisonStatements returns a statement for each combination of a column, an operator and a literal.
func comparisonStatements() []string {
	columns := []string{"id", "untyped", "words", "whole", "fraction", "amount", "bytes", "folded", "trimmed", "later", "rowid"}
	textColumns := []string{"words", "folded", "trimmed"}
	literals := []string{
		"NULL", "0", "5", "-5", "0x5", "9007199254740993", "9223372036854775807", "-9223372036854775808", "''", "'5'", "'5.0'",
		"' 5 '", "'5e0'", "'0x5'", "'+5'", "'5.'", "'abc'", "'ABC'", "'abc '", "'é'", "x''", "x'35'", "x'616263'",
	}
	// A column with the TEXT affinity can't be compared with these.
	floats := []string{"5.0", "5.5", "1e14", "1e15", "-1e17", "-1e19", "1e999", "9007199254740992.0", "9223372036854775808"}
	var statements []string
	for _, column := range columns {
		columnLiterals := literals
		if !slices.Contains(textColumns, column) {
			columnLiterals = slices.Concat(literals, floats)
		}
		for _, literal := range columnLiterals {
			for _, operator := range []string{"=", "!=", "<", "<=", ">", ">="} {
				statements = append(statements, fmt.Sprintf("SELECT id FROM t WHERE %s %s %s", column, operator, literal))
			}
		}
		statements = append(statements,
			fmt.Sprintf("SELECT id FROM t WHERE %s IS NULL", column),
			fmt.Sprintf("SELECT id FROM t WHERE %s IS NOT NULL", column))
	}
	return statements
}
