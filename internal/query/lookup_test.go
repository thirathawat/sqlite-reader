package query

import (
	"errors"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

func TestRunReadsOnlyTheRowsThatALookupFinds(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512;
		CREATE TABLE t (id INTEGER PRIMARY KEY, word TEXT DEFAULT CURRENT_TIMESTAMP);
		CREATE INDEX t_word ON t (word);
		INSERT INTO t VALUES (1, 'first');
		WITH RECURSIVE n (i) AS (VALUES (2) UNION ALL SELECT i + 1 FROM n WHERE i < 20)
		INSERT INTO t SELECT i, i || printf('%.*c', 300, 'x') FROM n;
		INSERT INTO t VALUES (21, 'last' || printf('%.*c', 5111, 'y'));`)
	// Only a query that reads the last row fails. With this length, the last pages of the file are its overflow pages, for
	// builds of sqlite3 that reserve space on each page and for those that don't.
	breakLastPageLink(t, path)
	file := openFile(t, path)
	for _, statement := range []string{"SELECT id FROM t WHERE word = 'first'", "SELECT id FROM t WHERE id = 1"} {
		if got, err := runText(file, statement); err != nil || got != "1\n" {
			t.Errorf("Run(%q) = %q, %v, want the first row without reading the last", statement, got, err)
		}
	}
	for _, statement := range []string{
		"SELECT id FROM t WHERE id = 1.5", "SELECT id FROM t WHERE id = 'x'", "SELECT id FROM t WHERE id = NULL",
		"SELECT id FROM t WHERE word = NULL", "SELECT id FROM t WHERE id = 21 AND word = NULL",
		"SELECT id FROM t WHERE id = 21 AND id = 'x'",
	} {
		if got, err := runText(file, statement); err != nil || got != "" {
			t.Errorf("Run(%q) = %q, %v, want no rows without reading the last", statement, got, err)
		}
	}
	if got, err := runText(file, "SELECT id FROM t WHERE word != 'first'"); err == nil {
		t.Errorf("Run() that reads every row = %q, want an error", got)
	}
}

func TestRunStopsAfterTheKeyInAnIndex(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512;
		CREATE TABLE t (word TEXT);
		INSERT INTO t VALUES ('first'), ('last' || printf('%.*c', 5000, 'y'));
		CREATE INDEX t_word ON t (word);`)
	// The last pages of the file have the index entry of the last row.
	breakLastPageLink(t, path)
	const statement = "SELECT word FROM t WHERE word = 'a'"
	if got, err := runText(openFile(t, path), statement); err != nil || got != "" {
		t.Errorf("Run(%q) = %q, %v, want no rows without reading the last index entry", statement, got, err)
	}
}

func TestRunRejectsIndexThatDisagreesWithItsTable(t *testing.T) {
	// The computed default shows that only a row older than the column skips the check.
	const table = "CREATE TABLE t (a DEFAULT CURRENT_TIMESTAMP); INSERT INTO t VALUES ('x'), ('x'), ('y');"
	// Each script creates the index "other", which takes the place of the right index on t.
	tests := map[string]struct {
		script string
		value  string
	}{
		"missing row": {
			script: table + "CREATE TABLE u (a); INSERT INTO u (rowid, a) VALUES (9, 'x'); CREATE INDEX other ON u (a);",
			value:  "'x'",
		},
		"row with other key": {
			script: table + "CREATE TABLE u (a); INSERT INTO u (rowid, a) VALUES (3, 'x'); CREATE INDEX other ON u (a);",
			value:  "'x'",
		},
		"rows out of order": {
			script: table + "CREATE TABLE u (a, b); INSERT INTO u VALUES ('x', 2), ('x', 1); CREATE INDEX other ON u (a, b);",
			value:  "'x'",
		},
		"row older than the column": {
			script: `CREATE TABLE t (b); INSERT INTO t VALUES (1); ALTER TABLE t ADD COLUMN a DEFAULT 7;
				CREATE TABLE u (a); INSERT INTO u VALUES (9); CREATE INDEX other ON u (a);`,
			value: "9",
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := sqlitetest.Create(t, tt.script+`
				CREATE INDEX t_a ON t (a);
				PRAGMA writable_schema = on;
				UPDATE sqlite_schema SET rootpage = (SELECT rootpage FROM sqlite_schema WHERE name = 'other') WHERE name = 't_a';`)
			got, err := runText(openFile(t, path), "SELECT rowid FROM t WHERE a = "+tt.value)
			if !errors.Is(err, dbfile.ErrCorrupt) {
				t.Errorf("Run() = %q, %v, want the error %v", got, err, dbfile.ErrCorrupt)
			}
		})
	}
}
