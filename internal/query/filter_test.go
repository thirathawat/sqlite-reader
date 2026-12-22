package query

import (
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

func TestRunRejectsConditionsThatItCannotCheck(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a TEXT, b TEXT COLLATE uint); INSERT INTO t VALUES ('a', 'b');")
	file := openFile(t, path)
	for _, statement := range []string{
		"SELECT a FROM t WHERE missing = 1",
		"SELECT count(*) FROM t WHERE missing IS NULL",
		"SELECT a FROM t WHERE b = 'b'",
		// Versions of SQLite convert floating-point numbers to different texts.
		"SELECT a FROM t WHERE a = 5.5",
		"SELECT a FROM t WHERE a < -9.902e-4",
		"SELECT a FROM t WHERE a != 9223372036854775808",
	} {
		if got, err := runText(file, statement); err == nil {
			t.Errorf("Run(%q) = %q, want an error", statement, got)
		}
	}
	// IS NOT NULL compares no text, so the unknown collation doesn't matter.
	const statement, want = "SELECT a FROM t WHERE b IS NOT NULL", "a\n"
	if got, err := runText(file, statement); err != nil || got != want {
		t.Errorf("Run(%q) = %q, %v, want %q", statement, got, err, want)
	}
}
