// Package query answers SELECT statements from a database file.
package query

import (
	"iter"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

// Run returns the result of a SELECT statement. Rows of a table are in the order of their IDs. The sequence reads the
// file while the caller ranges over it, and ends after the first error.
func Run(file *dbfile.File, statement string) (iter.Seq2[[]dbfile.Value, error], error) {
	query, err := sql.ParseSelect(statement)
	if err != nil {
		return nil, err
	}
	table, err := openTable(file, query.Table)
	if err != nil {
		return nil, err
	}
	filters, err := table.newFilters(query.Where)
	if err != nil {
		return nil, err
	}
	rows := table.matchingRows(filters)
	if query.Result == sql.RowCount {
		return limitRows(count(rows), query.Limit), nil
	}
	columns, err := table.columnIndexes(query)
	if err != nil {
		return nil, err
	}
	return limitRows(table.selectColumns(rows, columns), query.Limit), nil
}

// limitRows returns the first rows of a sequence, up to limit.
func limitRows(rows iter.Seq2[[]dbfile.Value, error], limit int64) iter.Seq2[[]dbfile.Value, error] {
	return func(yield func([]dbfile.Value, error) bool) {
		if limit == 0 {
			return
		}
		var count int64
		for row, err := range rows {
			count++
			// Stopping here, before the next row, doesn't read a row that the result doesn't need.
			if !yield(row, err) || count == limit {
				return
			}
		}
	}
}
