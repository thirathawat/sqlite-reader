package query

import (
	"fmt"
	"iter"
	"slices"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

// rowIDColumn is the index of the row ID, which isn't one of the table's columns.
const rowIDColumn = -1

// table is a table whose rows a query can read.
type table struct {
	file     *dbfile.File
	rootPage uint32
	columns  []sql.Column
	indexes  []dbfile.Object
}

// openTable finds a table by its name, which isn't case-sensitive.
func openTable(file *dbfile.File, name string) (table, error) {
	objects, err := file.ReadObjects()
	if err != nil {
		return table{}, err
	}
	index := slices.IndexFunc(objects, func(o dbfile.Object) bool {
		return o.Type == dbfile.TableObject && sql.IsSameName(o.Name, name)
	})
	if index < 0 {
		return table{}, fmt.Errorf("no such table: %s", name)
	}
	columns, err := sql.ParseCreateTable(objects[index].SQL)
	if err != nil {
		return table{}, fmt.Errorf("read the columns of %s: %w", name, err)
	}
	indexes := slices.DeleteFunc(slices.Clone(objects), func(o dbfile.Object) bool {
		return o.Type != dbfile.IndexObject || !sql.IsSameName(o.TableName, name)
	})
	return table{file: file, rootPage: objects[index].RootPage, columns: columns, indexes: indexes}, nil
}

// columnIndexes returns the indexes of the columns that a query returns.
func (t table) columnIndexes(query sql.Select) ([]int, error) {
	if query.Result == sql.AllColumns {
		indexes := make([]int, len(t.columns))
		for i := range indexes {
			indexes[i] = i
		}
		return indexes, nil
	}
	indexes := make([]int, len(query.Columns))
	for i, name := range query.Columns {
		index, err := t.columnIndex(name)
		if err != nil {
			return nil, err
		}
		indexes[i] = index
	}
	return indexes, nil
}

// columnIndex returns the index of a column, or rowIDColumn for the names that SQLite gives to the row ID.
func (t table) columnIndex(name string) (int, error) {
	index := slices.IndexFunc(t.columns, func(c sql.Column) bool { return sql.IsSameName(c.Name, name) })
	if index >= 0 {
		return index, nil
	}
	isRowIDName := func(rowIDName string) bool { return sql.IsSameName(rowIDName, name) }
	if slices.ContainsFunc([]string{"rowid", "oid", "_rowid_"}, isRowIDName) {
		return rowIDColumn, nil
	}
	return 0, fmt.Errorf("no such column: %s", name)
}

// matchingRows returns the rows of the table that match every filter.
func (t table) matchingRows(filters []filter) iter.Seq2[dbfile.Row, error] {
	return func(yield func(dbfile.Row, error) bool) {
		for row, err := range t.candidateRows(filters) {
			isMatch := false
			if err == nil {
				isMatch, err = t.matchesAll(row, filters)
			}
			if err != nil {
				yield(dbfile.Row{}, err)
				return
			}
			if isMatch && !yield(row, nil) {
				return
			}
		}
	}
}

// matchesAll reports whether a row matches every filter.
func (t table) matchesAll(row dbfile.Row, filters []filter) (bool, error) {
	for _, filter := range filters {
		value, err := t.value(row, filter.column)
		if err != nil {
			return false, err
		}
		if !filter.matches(value) {
			return false, nil
		}
	}
	return true, nil
}

// count returns one row with the number of rows in a sequence.
func count(rows iter.Seq2[dbfile.Row, error]) iter.Seq2[[]dbfile.Value, error] {
	return func(yield func([]dbfile.Value, error) bool) {
		var count int64
		for _, err := range rows {
			if err != nil {
				yield(nil, err)
				return
			}
			count++
		}
		yield([]dbfile.Value{count}, nil)
	}
}

// selectColumns returns the values of rows in the columns at indexes.
func (t table) selectColumns(rows iter.Seq2[dbfile.Row, error], indexes []int) iter.Seq2[[]dbfile.Value, error] {
	return func(yield func([]dbfile.Value, error) bool) {
		for row, err := range rows {
			if err != nil {
				yield(nil, err)
				return
			}
			values, err := t.values(row, indexes)
			if !yield(values, err) || err != nil {
				return
			}
		}
	}
}

func (t table) values(row dbfile.Row, indexes []int) ([]dbfile.Value, error) {
	values := make([]dbfile.Value, len(indexes))
	for i, index := range indexes {
		value, err := t.value(row, index)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	return values, nil
}

// column returns the column at index.
func (t table) column(index int) sql.Column {
	if index == rowIDColumn {
		return sql.Column{Name: "rowid", Affinity: sql.IntegerAffinity, Collation: sql.BinaryCollation, IsRowID: true}
	}
	return t.columns[index]
}

// value returns the value of a row in the column at index.
func (t table) value(row dbfile.Row, index int) (dbfile.Value, error) {
	column := t.column(index)
	if column.IsRowID {
		return row.ID, nil
	}
	if index < len(row.Values) {
		value := row.Values[index]
		// To save space, SQLite stores whole numbers in these columns as integers.
		if integer, ok := value.(int64); ok && column.Affinity == sql.RealAffinity {
			return float64(integer), nil
		}
		return value, nil
	}
	if column.HasComputedDefault {
		return nil, fmt.Errorf("the row with ID %d is older than the column %s, whose default isn't a literal", row.ID, column.Name)
	}
	return convert(column.Default, column.Affinity), nil
}
