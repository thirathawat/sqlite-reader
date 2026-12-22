package query

import (
	"os"
	"strings"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

func openFile(t *testing.T, path string) *dbfile.File {
	t.Helper()
	file, err := dbfile.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("close %s: %v", path, err)
		}
	})
	return file
}

// runText returns the result of a query in the format that sqlite3 prints.
func runText(file *dbfile.File, statement string) (string, error) {
	rows, err := Run(file, statement)
	if err != nil {
		return "", err
	}
	var output strings.Builder
	for row, err := range rows {
		if err != nil {
			return "", err
		}
		for i, value := range row {
			if i > 0 {
				output.WriteByte('|')
			}
			output.WriteString(Text(value))
		}
		output.WriteByte('\n')
	}
	return output.String(), nil
}

func TestRunRejectsQueriesThatItCannotAnswer(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE t (a);
		CREATE VIEW v AS SELECT a FROM t;
		CREATE TABLE keyed (a PRIMARY KEY) WITHOUT ROWID;
		CREATE TABLE generated (a, b AS (a + 1));`)
	file := openFile(t, path)
	tests := map[string]string{
		"unknown table":       "SELECT * FROM missing",
		"unknown column":      "SELECT b FROM t",
		"view":                "SELECT * FROM v",
		"without row IDs":     "SELECT count(*) FROM keyed",
		"generated column":    "SELECT a FROM generated",
		"unsupported command": "DELETE FROM t",
	}
	for name, statement := range tests {
		t.Run(name, func(t *testing.T) {
			if got, err := runText(file, statement); err == nil {
				t.Errorf("Run(%q) = %q, want an error", statement, got)
			}
		})
	}
}

func TestRunNeedsComputedDefaultOnlyInOlderRows(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE t (a); INSERT INTO t VALUES (7); ALTER TABLE t ADD COLUMN b DEFAULT (- -5);
		CREATE TABLE u (a, b DEFAULT (- -5)); INSERT INTO u (a) VALUES (7);
		CREATE TABLE v (a); INSERT INTO v VALUES (1), (2); ALTER TABLE v ADD COLUMN b DEFAULT (- -5);
		UPDATE v SET b = 5 WHERE a = 1; CREATE INDEX v_b ON v (b);`)
	file := openFile(t, path)
	for statement, want := range map[string]string{
		"SELECT a FROM t":                       "7\n",
		"SELECT count(*) FROM t":                "1\n",
		"SELECT b FROM u":                       "5\n",
		"SELECT a FROM v WHERE a = 1 AND b = 5": "1\n",
	} {
		if got, err := runText(file, statement); err != nil || got != want {
			t.Errorf("Run(%q) = %q, %v, want %q", statement, got, err, want)
		}
	}
	for _, statement := range []string{"SELECT b FROM t", "SELECT count(*) FROM t WHERE b = 5"} {
		if got, err := runText(file, statement); err == nil {
			t.Errorf("Run(%q) = %q, want an error, because a row doesn't have the default", statement, got)
		}
	}
}

// breakLastPageLink changes a database with 512-byte pages whose last row ends on overflow pages, so that reading the
// row fails.
func breakLastPageLink(t *testing.T, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const pageSize = 512
	secondLastPage := content[len(content)-2*pageSize:]
	copy(secondLastPage, "\xff\xff\xff\xff")
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunReadsNoMoreRowsThanTheLimit(t *testing.T) {
	path := sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a); INSERT INTO t VALUES (1), (printf('%.*c', 5000, 'x'));")
	breakLastPageLink(t, path)
	file := openFile(t, path)
	for _, statement := range []string{"SELECT a FROM t LIMIT 1", "SELECT a FROM t WHERE a = 1 LIMIT 1"} {
		if got, err := runText(file, statement); err != nil || got != "1\n" {
			t.Errorf("Run(%q) = %q, %v, want only the first row", statement, got, err)
		}
	}
	if got, err := runText(file, "SELECT a FROM t"); err == nil {
		t.Errorf("Run() without a limit = %q, want an error", got)
	}
}
