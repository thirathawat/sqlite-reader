package query

import (
	"fmt"
	"iter"
	"slices"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

// candidateRows returns at least the rows that match every filter, in the order of their IDs. If a row ID or an index
// can find them, it reads only the rows that match that filter.
func (t table) candidateRows(filters []filter) iter.Seq2[dbfile.Row, error] {
	if slices.ContainsFunc(filters, t.isImpossible) {
		return func(func(dbfile.Row, error) bool) {}
	}
	for _, filter := range filters {
		if id, ok := filter.value.(int64); ok && filter.operator == sql.Equal && t.column(filter.column).IsRowID {
			return t.rowWithID(id)
		}
	}
	for _, filter := range filters {
		if filter.operator != sql.Equal {
			continue
		}
		if rootPage, ok := t.indexOn(t.column(filter.column)); ok {
			return t.indexedRows(rootPage, filter)
		}
	}
	return t.file.Rows(t.rootPage)
}

// isImpossible reports whether no row can match a filter: nothing is equal to NULL, and a row ID is always an integer.
func (t table) isImpossible(filter filter) bool {
	if filter.operator != sql.Equal {
		return false
	}
	_, isInteger := filter.value.(int64)
	return filter.value == nil || t.column(filter.column).IsRowID && !isInteger
}

// indexOn returns the root page of an index that can find the rows with a value in column.
func (t table) indexOn(column sql.Column) (rootPage uint32, ok bool) {
	i := slices.IndexFunc(t.indexes, func(index dbfile.Object) bool {
		name, ok := sql.IndexedColumn(index.SQL)
		return ok && sql.IsSameName(name, column.Name)
	})
	if i < 0 {
		return 0, false
	}
	return t.indexes[i].RootPage, true
}

// rowWithID returns the row with an ID, or no rows.
func (t table) rowWithID(id int64) iter.Seq2[dbfile.Row, error] {
	return func(yield func(dbfile.Row, error) bool) {
		row, ok, err := t.file.NewRowReader(t.rootPage).ReadRow(id)
		if ok || err != nil {
			yield(row, err)
		}
	}
}

// indexedRows returns the rows that the index at rootPage has for the value of a filter.
func (t table) indexedRows(rootPage uint32, filter filter) iter.Seq2[dbfile.Row, error] {
	return func(yield func(dbfile.Row, error) bool) {
		reader := t.file.NewRowReader(t.rootPage)
		var lastID int64
		isFirst := true
		for id, err := range t.file.IndexRowIDs(rootPage, filter.orderInIndex) {
			var row dbfile.Row
			if err == nil && !isFirst && id <= lastID {
				err = fmt.Errorf("%w: an index has the row ID %d after %d", dbfile.ErrCorrupt, id, lastID)
			}
			if err == nil {
				row, err = t.readIndexedRow(reader, id, filter)
			}
			if !yield(row, err) || err != nil {
				return
			}
			lastID, isFirst = id, false
		}
	}
}

// readIndexedRow reads the row that an index has for the value of a filter, and checks that the row matches.
func (t table) readIndexedRow(reader *dbfile.RowReader, id int64, filter filter) (dbfile.Row, error) {
	row, ok, err := reader.ReadRow(id)
	if err != nil {
		return dbfile.Row{}, err
	}
	if !ok {
		return dbfile.Row{}, fmt.Errorf("%w: an index has the missing row ID %d", dbfile.ErrCorrupt, id)
	}
	if t.column(filter.column).HasComputedDefault && filter.column >= len(row.Values) {
		// The row is older than the column, so its value isn't known. matchesAll excludes the row or reports the error.
		return row, nil
	}
	value, err := t.value(row, filter.column)
	if err != nil {
		return dbfile.Row{}, err
	}
	if !filter.matches(value) {
		return dbfile.Row{}, fmt.Errorf("%w: an index has another value than the row with ID %d", dbfile.ErrCorrupt, id)
	}
	return row, nil
}

// orderInIndex compares a value in an index with the filter's value, which isn't NULL.
func (f filter) orderInIndex(value dbfile.Value) int {
	// An index has NULL before all other values.
	if value == nil {
		return -1
	}
	return compare(value, f.value, f.collate)
}
