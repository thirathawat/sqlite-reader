package dbfile

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

func openFile(t *testing.T, path string) *File {
	t.Helper()
	file, err := Open(path)
	if err != nil {
		t.Fatalf("Open(%q) error = %v", path, err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Errorf("Close() error = %v", err)
		}
	})
	return file
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func writeFile(t *testing.T, path string, content []byte) {
	t.Helper()
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestOpenRejectsUnreadableHeaders(t *testing.T) {
	valid := readFile(t, sqlitetest.Create(t, "CREATE TABLE t (a);"))
	withByte := func(offset int, value byte) []byte {
		content := append([]byte(nil), valid...)
		content[offset] = value
		return content
	}
	smallPages := readFile(t, sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a);"))
	smallPages[20] = 33
	tests := map[string][]byte{
		"too few usable bytes":            smallPages,
		"fewer pages than the header has": valid[:len(valid)-4096],
		"empty file":                      {},
		"file shorter than the header":    valid[:99],
		"other file type":                 withByte(0, 'X'),
		"page size not a power of two":    withByte(17, 3),
		"page size below the minimum":     withByte(16, 1),
		"file format from a newer SQLite": withByte(19, 3),
		"UTF-16 little-endian text":       withByte(59, 2),
		"UTF-16 big-endian text":          withByte(59, 3),
	}
	for name, content := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "test.db")
			writeFile(t, path, content)
			if file, err := Open(path); err == nil {
				t.Errorf("Open() = %+v, want an error", file)
			}
		})
	}
}

func TestOpenReportsPendingChangesBeforeShortFile(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a);")
	content := readFile(t, path)
	writeFile(t, path, content[:len(content)-4096])
	writeFile(t, path+"-wal", []byte("the missing page"))
	// SQLite can recover this database, so the error must not say that it's corrupt.
	if _, err := Open(path); err == nil || errors.Is(err, errCorrupt) {
		t.Errorf("Open() error = %v, want an error about the WAL", err)
	}
}

func TestOpenIgnoresOutdatedPageCount(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a);")
	content := readFile(t, path)
	content[pageCountOffset] = 1
	content[pageCountVersionOffset]++
	writeFile(t, path, content)
	if objects, err := openFile(t, path).ReadObjects(); err != nil || len(objects) != 1 {
		t.Errorf("ReadObjects() = %v, %v, want one table", objects, err)
	}
}

func TestOpenAcceptsUnsetTextEncoding(t *testing.T) {
	path := sqlitetest.Create(t, "PRAGMA user_version = 5;")
	objects, err := openFile(t, path).ReadObjects()
	if err != nil || len(objects) != 0 {
		t.Errorf("ReadObjects() = %v, %v, want no objects", objects, err)
	}
}

func TestOpenRejectsMissingFile(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing.db")); err == nil {
		t.Error("Open() error = nil, want an error")
	}
}

func TestOpenChecksForChangesOutsideTheFile(t *testing.T) {
	tests := map[string]struct {
		suffix  string
		content string
		wantErr bool
	}{
		"WAL with changes":         {suffix: "-wal", content: "changes", wantErr: true},
		"empty WAL":                {suffix: "-wal"},
		"journal to roll back":     {suffix: "-journal", content: "\xd9\xd5\x05\xf9", wantErr: true},
		"empty journal":            {suffix: "-journal"},
		"journal marked as unused": {suffix: "-journal", content: "\x00\x00\x00\x00"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			path := sqlitetest.Create(t, "CREATE TABLE t (a);")
			writeFile(t, path+tt.suffix, []byte(tt.content))
			link := filepath.Join(t.TempDir(), "link.db")
			if err := os.Symlink(path, link); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{path, link} {
				file, err := Open(name)
				if gotErr := err != nil; gotErr != tt.wantErr {
					t.Errorf("Open(%q) error = %v, want an error: %t", name, err, tt.wantErr)
				}
				if err == nil {
					if err := file.Close(); err != nil {
						t.Errorf("Close() error = %v", err)
					}
				}
			}
		})
	}
}
