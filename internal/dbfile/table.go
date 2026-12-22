package dbfile

import (
	"fmt"
	"iter"
)

// Row is a row of a table. Values has the values that the file stores, in the order of the table's columns. It
// leaves out virtual generated columns, and ends early if the row is older than the last columns.
type Row struct {
	ID     int64
	Values []Value
}

// Rows returns the rows of the table with its root at rootPage, in the order of their IDs. The sequence ends after
// the first error.
func (f *File) Rows(rootPage uint32) iter.Seq2[Row, error] {
	return func(yield func(Row, error) bool) {
		isFirst, lastID := true, int64(0)
		f.newTreeWalk().yieldRows(rootPage, 0, func(row Row, err error) bool {
			if err == nil && !isFirst && row.ID <= lastID {
				yield(Row{}, fmt.Errorf("%w: the row IDs %d and %d are out of order", errCorrupt, lastID, row.ID))
				return false
			}
			isFirst, lastID = false, row.ID
			return yield(row, err)
		})
	}
}

// yieldRows yields the rows on a page and below it, and reports whether to go on.
func (w treeWalk) yieldRows(number uint32, depth int, yield func(Row, error) bool) bool {
	page, err := w.readTreePage(number, depth)
	if err != nil {
		yield(Row{}, err)
		return false
	}

	switch page.kind {
	case leafTablePage:
		for _, cell := range page.cells {
			row, err := w.decodeRow(cell)
			if err != nil {
				yield(Row{}, fmt.Errorf("decode a row on page %d: %w", number, err))
				return false
			}
			if !yield(row, nil) {
				return false
			}
		}
		return true
	case interiorTablePage:
		for _, cell := range page.cells {
			child, _, err := cutPageNumber(cell)
			if err != nil {
				yield(Row{}, err)
				return false
			}
			if !w.yieldRows(child, depth+1, yield) {
				return false
			}
		}
		return w.yieldRows(page.rightmostChild, depth+1, yield)
	default:
		yield(Row{}, fmt.Errorf("%w: page %d isn't part of a table", errCorrupt, number))
		return false
	}
}

// decodeRow decodes a cell of a table leaf page, which has the payload size, the row ID and the payload.
func (w treeWalk) decodeRow(cell []byte) (Row, error) {
	size, cell, err := cutVarint(cell)
	if err != nil {
		return Row{}, err
	}
	id, cell, err := cutVarint(cell)
	if err != nil {
		return Row{}, err
	}
	payload, err := w.readPayload(cell, size, w.file.maxLocalTableSize())
	if err != nil {
		return Row{}, err
	}
	values, err := decodeRecord(payload)
	if err != nil {
		return Row{}, err
	}
	return Row{ID: int64(id), Values: values}, nil
}
