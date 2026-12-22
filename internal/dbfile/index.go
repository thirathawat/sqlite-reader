package dbfile

import (
	"fmt"
	"iter"
)

// IndexRowIDs returns the IDs of the rows with a key in the index with its root at rootPage. For the first value of an
// entry, order returns a negative number if the key comes after the entry in the index, 0 if the entry has the key, and
// a positive number otherwise. The sequence reads only the pages that can have the key, and ends after the first error.
func (f *File) IndexRowIDs(rootPage uint32, order func(first Value) int) iter.Seq2[int64, error] {
	return func(yield func(int64, error) bool) {
		f.newTreeWalk().yieldRowIDs(rootPage, 0, order, yield)
	}
}

// yieldRowIDs yields the row IDs from the entries with the key on a page and below it, and reports whether to go on.
func (w treeWalk) yieldRowIDs(number uint32, depth int, order func(Value) int, yield func(int64, error) bool) bool {
	page, err := w.readTreePage(number, depth)
	if err == nil && page.kind != leafIndexPage && page.kind != interiorIndexPage {
		err = fmt.Errorf("%w: page %d isn't part of an index", ErrCorrupt, number)
	}
	if err != nil {
		yield(0, err)
		return false
	}

	for _, cell := range page.cells {
		var child uint32
		if page.kind == interiorIndexPage {
			child, cell, err = cutPageNumber(cell)
			if err != nil {
				yield(0, err)
				return false
			}
		}
		first, rowID, err := w.decodeIndexEntry(cell)
		if err != nil {
			yield(0, fmt.Errorf("decode an index entry on page %d: %w", number, err))
			return false
		}
		position := order(first)
		if position < 0 {
			continue
		}
		if page.kind == interiorIndexPage && !w.yieldRowIDs(child, depth+1, order, yield) {
			return false
		}
		if position > 0 || !yield(rowID, nil) {
			return false
		}
	}
	return page.kind == leafIndexPage || w.yieldRowIDs(page.rightmostChild, depth+1, order, yield)
}

// decodeIndexEntry decodes an index cell without its child page. Its record has the indexed values and then the row ID.
func (w treeWalk) decodeIndexEntry(cell []byte) (first Value, rowID int64, err error) {
	size, cell, err := cutVarint(cell)
	if err != nil {
		return nil, 0, err
	}
	payload, err := w.readPayload(cell, size, w.file.maxLocalIndexSize())
	if err != nil {
		return nil, 0, err
	}
	values, err := decodeRecord(payload)
	if err != nil {
		return nil, 0, err
	}
	if len(values) < 2 {
		return nil, 0, fmt.Errorf("%w: an index entry has %d values, want at least 2", ErrCorrupt, len(values))
	}
	rowID, ok := values[len(values)-1].(int64)
	if !ok {
		return nil, 0, fmt.Errorf("%w: an index entry has no row ID", ErrCorrupt)
	}
	return values[0], rowID, nil
}
