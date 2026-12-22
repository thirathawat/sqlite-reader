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
				yield(Row{}, fmt.Errorf("%w: the row IDs %d and %d are out of order", ErrCorrupt, lastID, row.ID))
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
		yield(Row{}, fmt.Errorf("%w: page %d isn't part of a table", ErrCorrupt, number))
		return false
	}
}

// RowReader reads the rows of a table by their IDs. If the IDs increase, it reads rows on the same page faster. It isn't
// safe for concurrent use.
type RowReader struct {
	file     *File
	rootPage uint32
	// lastWalk ended on a leaf page. nextCells are the cells on that page that ReadRow hasn't passed yet.
	lastWalk  treeWalk
	nextCells [][]byte
}

// NewRowReader returns a reader for the table with its root at rootPage.
func (f *File) NewRowReader(rootPage uint32) *RowReader {
	return &RowReader{file: f, rootPage: rootPage}
}

// ReadRow reads the row with an ID. If there is no such row, ok is false.
func (r *RowReader) ReadRow(id int64) (row Row, ok bool, err error) {
	row, ok, err = r.readFromNextCells(id)
	if ok || err != nil {
		return row, ok, err
	}
	walk := r.file.newTreeWalk()
	number := r.rootPage
	for depth := 0; ; depth++ {
		page, err := walk.readTreePage(number, depth)
		if err != nil {
			return Row{}, false, err
		}
		switch page.kind {
		case leafTablePage:
			r.lastWalk, r.nextCells = walk, page.cells
			return r.readFromNextCells(id)
		case interiorTablePage:
			number, err = page.childWithRow(id)
			if err != nil {
				return Row{}, false, err
			}
		default:
			return Row{}, false, fmt.Errorf("%w: page %d isn't part of a table", ErrCorrupt, number)
		}
	}
}

// readFromNextCells reads the row with an ID if one of the next cells has it.
func (r *RowReader) readFromNextCells(id int64) (row Row, ok bool, err error) {
	for len(r.nextCells) > 0 {
		cell := r.nextCells[0]
		_, afterSize, err := cutVarint(cell)
		if err != nil {
			return Row{}, false, err
		}
		cellID, _, err := cutVarint(afterSize)
		if err != nil {
			return Row{}, false, err
		}
		if int64(cellID) > id {
			return Row{}, false, nil
		}
		r.nextCells = r.nextCells[1:]
		if int64(cellID) == id {
			row, err := r.lastWalk.decodeRow(cell)
			return row, err == nil, err
		}
	}
	return Row{}, false, nil
}

// childWithRow returns the page below an interior table page that has the row with an ID, if the row exists.
func (p treePage) childWithRow(id int64) (uint32, error) {
	for _, cell := range p.cells {
		child, rest, err := cutPageNumber(cell)
		if err != nil {
			return 0, err
		}
		maxID, _, err := cutVarint(rest)
		if err != nil {
			return 0, err
		}
		if id <= int64(maxID) {
			return child, nil
		}
	}
	return p.rightmostChild, nil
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
