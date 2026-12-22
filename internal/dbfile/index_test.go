package dbfile

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

func TestIndexRowIDsFindsEveryKey(t *testing.T) {
	// The longest keys continue on overflow pages, and every third row has the same key as two others.
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (0) UNION ALL SELECT i + 1 FROM n WHERE i < 899)
		INSERT INTO t SELECT printf('%03d', i % 300) || printf('%.*c', i % 300 + 1, 'x') FROM n;
		CREATE INDEX t_a ON t (a);`)
	file := openFile(t, path)
	root := rootPages(t, file)["t_a"]
	for i := -1; i <= 300; i++ {
		target := fmt.Sprintf("%03d", i) + strings.Repeat("x", i+1)
		var want []int64
		if i >= 0 && i < 300 {
			want = []int64{int64(i + 1), int64(i + 301), int64(i + 601)}
		}
		var got []int64
		for id, err := range file.IndexRowIDs(root, func(key Value) int { return strings.Compare(key.(string), target) }) {
			if err != nil {
				t.Fatalf("IndexRowIDs(%.3q) error = %v", target, err)
			}
			got = append(got, id)
		}
		if !slices.Equal(got, want) {
			t.Errorf("IndexRowIDs(%.3q) = %v, want %v", target, got, want)
		}
	}
}

func TestIndexRowIDsRejectsTable(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a); INSERT INTO t VALUES (1);")
	file := openFile(t, path)
	for id, err := range file.IndexRowIDs(rootPages(t, file)["t"], func(Value) int { return 0 }) {
		if err == nil {
			t.Errorf("IndexRowIDs() on a table yielded %d, want an error", id)
		}
	}
}
