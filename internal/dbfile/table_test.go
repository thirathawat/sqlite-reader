package dbfile

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

// readRows returns the rows of a table, or the first error.
func readRows(file *File, table string) ([]Row, error) {
	objects, err := file.ReadObjects()
	if err != nil {
		return nil, err
	}
	for _, object := range objects {
		if object.Name != table {
			continue
		}
		var rows []Row
		for row, err := range file.Rows(object.RootPage) {
			if err != nil {
				return nil, err
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	return nil, fmt.Errorf("no table %s", table)
}

func TestRowsDecodesEveryStorageClass(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE t (a);
		INSERT INTO t (rowid, a) VALUES
			(-9223372036854775808, NULL), (-1, 0), (1, 1), (2, -128), (3, 32767), (4, -8388608),
			(5, 2147483647), (6, -140737488355328), (7, 9223372036854775807), (8, -9223372036854775808),
			(9, 1.5), (10, 1e999), (11, ''), (12, 'สวัสดี'), (13, x''), (14, x'00ff'), (9223372036854775807, 2);`)
	want := []Row{
		{ID: math.MinInt64, Values: []Value{nil}},
		{ID: -1, Values: []Value{int64(0)}},
		{ID: 1, Values: []Value{int64(1)}},
		{ID: 2, Values: []Value{int64(-128)}},
		{ID: 3, Values: []Value{int64(32767)}},
		{ID: 4, Values: []Value{int64(-8388608)}},
		{ID: 5, Values: []Value{int64(2147483647)}},
		{ID: 6, Values: []Value{int64(-140737488355328)}},
		{ID: 7, Values: []Value{int64(math.MaxInt64)}},
		{ID: 8, Values: []Value{int64(math.MinInt64)}},
		{ID: 9, Values: []Value{1.5}},
		{ID: 10, Values: []Value{math.Inf(1)}},
		{ID: 11, Values: []Value{""}},
		{ID: 12, Values: []Value{"สวัสดี"}},
		{ID: 13, Values: []Value{[]byte{}}},
		{ID: 14, Values: []Value{[]byte{0x00, 0xff}}},
		{ID: math.MaxInt64, Values: []Value{int64(2)}},
	}
	got, err := readRows(openFile(t, path), "t")
	if err != nil {
		t.Fatalf("Rows() error = %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Rows() = %#v, want %#v", got, want)
	}
}

func TestRowsReadsPayloadsOfEveryLength(t *testing.T) {
	const rowCount = 2200
	tests := map[string]string{
		"smallest pages":     "PRAGMA page_size = 512;",
		"pages with reserve": "PRAGMA page_size = 512;\n.filectrl reserve_bytes 32\n",
		"default pages":      "PRAGMA page_size = 4096;",
		"largest pages":      "PRAGMA page_size = 65536;",
		"incremental vacuum": "PRAGMA page_size = 1024; PRAGMA auto_vacuum = incremental;",
	}
	for name, settings := range tests {
		t.Run(name, func(t *testing.T) {
			// Each text starts with its length, so mixing up two rows changes the result.
			path := sqlitetest.Create(t, settings+fmt.Sprintf(`
				CREATE TABLE t (a);
				WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < %d)
				INSERT INTO t SELECT substr(i || printf('%%.*c', i, 'x'), 1, i) FROM n;
				INSERT INTO t VALUES (printf('%%.*c', 200000, 'y'));`, rowCount))
			rows, err := readRows(openFile(t, path), "t")
			if err != nil {
				t.Fatalf("Rows() error = %v", err)
			}
			if len(rows) != rowCount+1 {
				t.Fatalf("Rows() yielded %d rows, want %d", len(rows), rowCount+1)
			}
			for i, row := range rows {
				want := (fmt.Sprint(i+1) + strings.Repeat("x", i+1))[:i+1]
				if i == rowCount {
					want = strings.Repeat("y", 200_000)
				}
				if row.ID != int64(i+1) || len(row.Values) != 1 || row.Values[0] != want {
					t.Fatalf("Rows() row %d = %.80v, want ID %d and a text of %d bytes", i+1, row, i+1, len(want))
				}
			}
		})
	}
}

func TestRowsStopsWhenTheCallerDoes(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a); INSERT INTO t VALUES (1), (2), (3);")
	count := 0
	for range openFile(t, path).Rows(2) {
		count++
		break
	}
	if count != 1 {
		t.Errorf("Rows() yielded %d rows after a break, want 1", count)
	}
}

func TestReadObjectsReadsSchemaOverSeveralPages(t *testing.T) {
	const tableCount = 60
	var script strings.Builder
	script.WriteString("PRAGMA page_size = 512;")
	for i := range tableCount {
		fmt.Fprintf(&script, "CREATE TABLE t%d (a UNIQUE);", i)
	}
	script.WriteString("CREATE INDEX i ON t0 (a); CREATE VIEW v AS SELECT 1;")
	path := sqlitetest.Create(t, script.String())

	objects, err := openFile(t, path).ReadObjects()
	if err != nil {
		t.Fatalf("ReadObjects() error = %v", err)
	}
	var got strings.Builder
	for _, o := range objects {
		fmt.Fprintf(&got, "%s|%s|%s|%d|%s\n", o.Type, o.Name, o.TableName, o.RootPage, o.SQL)
	}
	if want := sqlitetest.Run(t, path, "SELECT * FROM sqlite_schema;"); got.String() != want {
		t.Errorf("ReadObjects() =\n%s\nwant\n%s", got.String(), want)
	}
}

// TestRowsRejectsCorruptPages has a case for each check, on a file whose table has several leaf pages.
func TestRowsRejectsCorruptPages(t *testing.T) {
	const pageSize, root, leaf = 512, 2, 3
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 500)
		INSERT INTO t SELECT 'row ' || i FROM n;`)
	valid := readFile(t, path)
	if valid[(root-1)*pageSize] != byte(interiorTablePage) || valid[(leaf-1)*pageSize] != byte(leafTablePage) {
		t.Fatal("the test file has another layout than the cases need")
	}
	cellOffset := func(page []byte, index int) int {
		return int(binary.BigEndian.Uint16(page[leafPageHeaderSize+index*cellPointerSize:]))
	}
	tests := map[string]func(root, leaf []byte){
		"page below itself":   func(rootPage, _ []byte) { binary.BigEndian.PutUint32(rootPage[rightmostChildOffset:], root) },
		"page number 0":       func(rootPage, _ []byte) { binary.BigEndian.PutUint32(rootPage[rightmostChildOffset:], 0) },
		"page after the end":  func(rootPage, _ []byte) { binary.BigEndian.PutUint32(rootPage[rightmostChildOffset:], 1<<20) },
		"unknown page kind":   func(_, leafPage []byte) { leafPage[0] = 1 },
		"leaf without rows":   func(_, leafPage []byte) { leafPage[cellCountOffset+1] = 0 },
		"too many cells":      func(_, leafPage []byte) { clear(leafPage[1:]); leafPage[3], leafPage[4] = 0xff, 0xff },
		"cell after the page": func(_, leafPage []byte) { leafPage[leafPageHeaderSize] = 0xff },
		"repeated row":        func(_, leafPage []byte) { copy(leafPage[leafPageHeaderSize+2:], leafPage[leafPageHeaderSize:][:2]) },
		"payload over the file": func(_, leafPage []byte) {
			// The last cell comes first on the page, so the 9 bytes of the size fit.
			lastCell := cellOffset(leafPage, int(leafPage[cellCountOffset+1])-1)
			copy(leafPage[lastCell:], "\xff\xff\xff\xff\xff\xff\xff\xff\xff")
		},
		// A cell has the payload size, the row ID, the record header size and the serial type, with one byte for each.
		"text that ends early": func(_, leafPage []byte) { leafPage[cellOffset(leafPage, 0)+3] -= 2 },
		"text that ends late":  func(_, leafPage []byte) { leafPage[cellOffset(leafPage, 0)+3] += 2 },
		"record header size":   func(_, leafPage []byte) { leafPage[cellOffset(leafPage, 0)+2] = 0 },
	}
	for name, corrupt := range tests {
		t.Run(name, func(t *testing.T) {
			content := append([]byte(nil), valid...)
			corrupt(content[(root-1)*pageSize:root*pageSize], content[(leaf-1)*pageSize:leaf*pageSize])
			path := filepath.Join(t.TempDir(), "corrupt.db")
			writeFile(t, path, content)
			if _, err := readRows(openFile(t, path), "t"); !errors.Is(err, ErrCorrupt) {
				t.Errorf("Rows() error = %v, want %v", err, ErrCorrupt)
			}
		})
	}
}

func TestRowsRejectsCellInsidePageHeader(t *testing.T) {
	path := sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a); INSERT INTO t VALUES ('a'), ('b'), ('c');")
	content := readFile(t, path)
	const lastPointer = 512 + leafPageHeaderSize + 2*cellPointerSize
	// The end of the header and the pointers happen to look like a row without values.
	binary.BigEndian.PutUint16(content[lastPointer:], 5)
	writeFile(t, path, content)
	if rows, err := readRows(openFile(t, path), "t"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Rows() = %v, %v, want %v", rows, err, ErrCorrupt)
	}
}

func TestReadTreePageChecksWhereCellsStart(t *testing.T) {
	path := sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a); INSERT INTO t VALUES ('a');")
	valid := readFile(t, path)
	// Page 1 starts with the file header. Both pages have one cell, so one pointer follows the page header.
	const pageSize = 512
	tests := map[string]struct {
		number, pageHeader int
	}{
		"page 1":     {number: 1, pageHeader: headerSize},
		"other page": {number: 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			endOfPointers := tt.pageHeader + leafPageHeaderSize + cellPointerSize
			for offset, wantErr := range map[int]bool{endOfPointers - 1: true, endOfPointers: false} {
				content := append([]byte(nil), valid...)
				pointer := (tt.number-1)*pageSize + tt.pageHeader + leafPageHeaderSize
				binary.BigEndian.PutUint16(content[pointer:], uint16(offset))
				path := filepath.Join(t.TempDir(), "changed.db")
				writeFile(t, path, content)
				_, err := openFile(t, path).newTreeWalk().readTreePage(uint32(tt.number), 0)
				if gotErr := errors.Is(err, ErrCorrupt); gotErr != wantErr {
					t.Errorf("readTreePage() with a cell at %d: error = %v, want a corruption error: %t", offset, err, wantErr)
				}
			}
		})
	}
}

func TestReadPayloadRejectsSizeOverTheMaximum(t *testing.T) {
	// Without an open file, going on to the overflow pages gives another error.
	walk := (&File{size: 1 << 40, pageSize: 512, usableSize: 512}).newTreeWalk()
	if _, err := walk.readPayload(bytes.Repeat([]byte{1}, 512), maxPayloadSize+1, 100); !errors.Is(err, ErrCorrupt) {
		t.Errorf("readPayload() error = %v, want %v", err, ErrCorrupt)
	}
}

func TestRowsRejectsTreeWithTooManyLevels(t *testing.T) {
	const pageSize = 512
	path := sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a); INSERT INTO t VALUES (NULL);")
	content := readFile(t, path)
	// Each interior page leads to the next interior page and to a leaf page with one row. The last one has two leaf pages.
	const interiorCount = maxTreeDepth
	leafNumber := func(level int) int { return 2 + interiorCount + level }
	content = append(content[:pageSize], make([]byte, 2*interiorCount*pageSize+pageSize)...)
	page := func(number int) []byte { return content[(number-1)*pageSize:][:pageSize] }
	const cellStart = 400
	for level := range interiorCount {
		interior := page(2 + level)
		interior[0], interior[cellCountOffset+1] = byte(interiorTablePage), 1
		child := 2 + level + 1
		if level == interiorCount-1 {
			child = leafNumber(interiorCount)
		}
		binary.BigEndian.PutUint32(interior[rightmostChildOffset:], uint32(leafNumber(level)))
		binary.BigEndian.PutUint16(interior[interiorPageHeaderSize:], cellStart)
		binary.BigEndian.PutUint32(interior[cellStart:], uint32(child))
		interior[cellStart+pageNumberSize] = byte(interiorCount - level)
	}
	for level := range interiorCount + 1 {
		leaf := page(leafNumber(level))
		leaf[0], leaf[cellCountOffset+1] = byte(leafTablePage), 1
		binary.BigEndian.PutUint16(leaf[leafPageHeaderSize:], cellStart)
		copy(leaf[cellStart:], []byte{2, byte(interiorCount + 1 - level), 2, 0})
	}
	writeFile(t, path, content)
	if rows, err := readRows(openFile(t, path), "t"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Rows() returned %d rows and the error %v, want %v", len(rows), err, ErrCorrupt)
	}
}

func TestRowsRejectsReservedSerialType(t *testing.T) {
	path := sqlitetest.Create(t, "PRAGMA page_size = 512; CREATE TABLE t (a); INSERT INTO t VALUES (NULL);")
	content := readFile(t, path)
	page := content[512:]
	cell := page[binary.BigEndian.Uint16(page[leafPageHeaderSize:]):]
	// Like NULL, a value of this type has no content, so nothing else about the record is wrong.
	const serialTypeOffset = 3
	cell[serialTypeOffset] = 10
	writeFile(t, path, content)
	if rows, err := readRows(openFile(t, path), "t"); !errors.Is(err, ErrCorrupt) {
		t.Errorf("Rows() = %v, %v, want %v", rows, err, ErrCorrupt)
	}
}

func TestRowsReadsNaNAsNull(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a); INSERT INTO t VALUES (1.5);")
	content := readFile(t, path)
	stored := binary.BigEndian.AppendUint64(nil, math.Float64bits(1.5))
	nan := binary.BigEndian.AppendUint64(nil, math.Float64bits(math.NaN()))
	writeFile(t, path, bytes.Replace(content, stored, nan, 1))
	rows, err := readRows(openFile(t, path), "t")
	if err != nil {
		t.Fatalf("Rows() error = %v", err)
	}
	if want := []Row{{ID: 1, Values: []Value{nil}}}; !reflect.DeepEqual(rows, want) {
		t.Errorf("Rows() = %v, want %v", rows, want)
	}
}

func TestRowsYieldsIndependentBlobs(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a, b); INSERT INTO t VALUES (x'01', x'02');")
	rows, err := readRows(openFile(t, path), "t")
	if err != nil {
		t.Fatalf("Rows() error = %v", err)
	}
	_ = append(rows[0].Values[0].([]byte), 0xff)
	if got := rows[0].Values[1].([]byte); !bytes.Equal(got, []byte{2}) {
		t.Errorf("the second blob is %x after an append to the first, want 02", got)
	}
}

func TestReadObjectsAcceptsNullRootPage(t *testing.T) {
	path := sqlitetest.Create(t, `CREATE VIEW v AS SELECT 1; PRAGMA writable_schema = on; UPDATE sqlite_schema SET rootpage = NULL;`)
	objects, err := openFile(t, path).ReadObjects()
	if err != nil {
		t.Fatalf("ReadObjects() error = %v", err)
	}
	if want := []Object{{Type: "view", Name: "v", TableName: "v", SQL: "CREATE VIEW v AS SELECT 1"}}; !slices.Equal(objects, want) {
		t.Errorf("ReadObjects() = %v, want %v", objects, want)
	}
}

func TestRowsRejectsOverflowPagesWithCycle(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		INSERT INTO t VALUES (printf('%.*c', 1500, 'x') || printf('%.*c', 1500, 'y'));`)
	content := readFile(t, path)
	const overflowPage = 3
	binary.BigEndian.PutUint32(content[(overflowPage-1)*512:], overflowPage)
	writeFile(t, path, content)
	if _, err := readRows(openFile(t, path), "t"); err == nil {
		t.Error("Rows() error = nil, want an error for an overflow page that follows itself")
	}
}

// TestCorruptFilesDoNotPanic changes one byte at a time. It looks for a panic or a hang in places that
// TestRowsRejectsCorruptPages has no case for.
func TestCorruptFilesDoNotPanic(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a, b);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 40)
		INSERT INTO t SELECT i, printf('%.*c', i * 20, 'x') FROM n;`)
	valid := readFile(t, path)
	corruptPath := filepath.Join(t.TempDir(), "corrupt.db")
	failedReads := 0
	for offset := range valid {
		// Every sixth byte keeps the test fast and still reaches each kind of field.
		if offset >= 1024 && offset%6 != 0 {
			continue
		}
		for _, value := range []byte{0x00, 0x7f, 0xff} {
			content := append([]byte(nil), valid...)
			content[offset] = value
			writeFile(t, corruptPath, content)
			file, err := Open(corruptPath)
			if err != nil {
				continue
			}
			if _, err := readRows(file, "t"); err != nil {
				failedReads++
			}
			if err := file.Close(); err != nil {
				t.Errorf("Close() error = %v", err)
			}
		}
	}
	// Some changes leave a readable file, but if none fails, the changes don't reach the reader.
	if failedReads == 0 {
		t.Error("Rows() read every corrupt file, want errors for some")
	}
}

// rootPages returns the root page of each object by its name.
func rootPages(t *testing.T, file *File) map[string]uint32 {
	t.Helper()
	objects, err := file.ReadObjects()
	if err != nil {
		t.Fatalf("ReadObjects() error = %v", err)
	}
	pages := make(map[string]uint32)
	for _, object := range objects {
		pages[object.Name] = object.RootPage
	}
	return pages
}

func TestRowReaderFindsEveryRow(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (-1000) UNION ALL SELECT i + 2 FROM n WHERE i < 1000)
		INSERT INTO t (rowid, a) SELECT i, 'row ' || i FROM n;`)
	file := openFile(t, path)
	reader := file.NewRowReader(rootPages(t, file)["t"])
	for id := int64(-1001); id <= 1001; id++ {
		row, ok, err := reader.ReadRow(id)
		if err != nil {
			t.Fatalf("ReadRow(%d) error = %v", id, err)
		}
		if exists := id%2 == 0; ok != exists {
			t.Errorf("ReadRow(%d) found the row: %t, want %t", id, ok, exists)
		}
		if ok && (row.ID != id || row.Values[0] != fmt.Sprintf("row %d", id)) {
			t.Errorf("ReadRow(%d) = %+v, want the row with that ID", id, row)
		}
	}
}

func TestRowReaderReadsRowsInAnyOrder(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 100)
		INSERT INTO t SELECT i || printf('%.*c', 600, 'x') FROM n;`)
	file := openFile(t, path)
	reader := file.NewRowReader(rootPages(t, file)["t"])
	for _, id := range []int64{50, 50, 100, 1, 2, 2, 51, 53, 52} {
		row, ok, err := reader.ReadRow(id)
		if err != nil || !ok || row.ID != id || !strings.HasPrefix(row.Values[0].(string), fmt.Sprintf("%dx", id)) {
			t.Errorf("ReadRow(%d) = %.20v, %t, %v, want the row with that ID", id, row, ok, err)
		}
	}
}

func TestRowReaderReadsNextRowFromTheSamePage(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 500) INSERT INTO t SELECT i FROM n;`)
	file := openFile(t, path)
	const root, pageSize = 2, 512
	reader := file.NewRowReader(root)
	if _, _, err := reader.ReadRow(1); err != nil {
		t.Fatalf("ReadRow(1) error = %v", err)
	}
	content := readFile(t, path)
	clear(content[(root-1)*pageSize : root*pageSize])
	writeFile(t, path, content)
	if row, ok, err := reader.ReadRow(2); err != nil || !ok || row.ID != 2 {
		t.Errorf("ReadRow(2) = %+v, %t, %v, want the row without reading the root again", row, ok, err)
	}
	if row, _, err := reader.ReadRow(500); err == nil {
		t.Errorf("ReadRow(500) = %+v, want an error for the broken root", row)
	}
}

func TestRowReaderReadsRowAgainAfterAnError(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 100)
		INSERT INTO t SELECT printf('%.*c', 600, 'x') FROM n;`)
	content := readFile(t, path)
	const root, pageSize = 2, 512
	page := content[(root-1)*pageSize : root*pageSize]
	firstCell := binary.BigEndian.Uint16(page[interiorPageHeaderSize:])
	binary.BigEndian.PutUint32(page[firstCell:], 0xffffffff)
	writeFile(t, path, content)
	reader := openFile(t, path).NewRowReader(root)
	for _, step := range []struct {
		id      int64
		wantErr error
	}{{100, nil}, {1, ErrCorrupt}, {100, nil}} {
		if _, _, err := reader.ReadRow(step.id); !errors.Is(err, step.wantErr) {
			t.Errorf("ReadRow(%d) error = %v, want %v", step.id, err, step.wantErr)
		}
	}
}

func TestRowReaderRejectsOverflowPageThatIsTheLeaf(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		INSERT INTO t VALUES (1), (printf('%.*c', 600, 'x'));`)
	content := readFile(t, path)
	const root, pageSize = 2, 512
	leaf := content[(root-1)*pageSize : root*pageSize]
	overflowLink := bytes.LastIndex(leaf, []byte{0, 0, 0, root + 1})
	if overflowLink < 0 {
		t.Fatal("the leaf has no link to the overflow page")
	}
	binary.BigEndian.PutUint32(leaf[overflowLink:], root)
	writeFile(t, path, content)
	reader := openFile(t, path).NewRowReader(root)
	if _, _, err := reader.ReadRow(1); err != nil {
		t.Fatalf("ReadRow(1) error = %v", err)
	}
	if _, _, err := reader.ReadRow(2); !errors.Is(err, ErrCorrupt) {
		t.Errorf("ReadRow(2) error = %v, want %v", err, ErrCorrupt)
	}
}

func TestRowReaderRejectsTreeWithCycle(t *testing.T) {
	path := sqlitetest.Create(t, `PRAGMA page_size = 512; CREATE TABLE t (a);
		WITH RECURSIVE n (i) AS (VALUES (1) UNION ALL SELECT i + 1 FROM n WHERE i < 500) INSERT INTO t SELECT i FROM n;`)
	content := readFile(t, path)
	const root, rightmostChild = 2, 512 + 8
	binary.BigEndian.PutUint32(content[rightmostChild:], root)
	writeFile(t, path, content)
	if row, _, err := openFile(t, path).NewRowReader(root).ReadRow(500); !errors.Is(err, ErrCorrupt) {
		t.Errorf("ReadRow(500) = %+v, %v, want the error %v", row, err, ErrCorrupt)
	}
}
