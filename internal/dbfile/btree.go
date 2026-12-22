package dbfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// pageKind is the type of a b-tree page.
type pageKind byte

const (
	interiorIndexPage pageKind = 0x02
	interiorTablePage pageKind = 0x05
	leafIndexPage     pageKind = 0x0a
	leafTablePage     pageKind = 0x0d
)

const (
	cellCountOffset        = 3
	rightmostChildOffset   = 8
	leafPageHeaderSize     = 8
	interiorPageHeaderSize = 12
	cellPointerSize        = 2
	pageNumberSize         = 4
)

// maxTreeDepth is the largest number of levels that SQLite allows in a b-tree.
const maxTreeDepth = 20

// ErrCorrupt is the error for a file whose content breaks the rules of the file format.
var ErrCorrupt = errors.New("the database file is corrupt")

// treePage is a page of a b-tree.
type treePage struct {
	kind pageKind
	// cells holds the content of the page in key order. Each one runs from the start of the cell to the end of the page.
	cells [][]byte
	// rightmostChild is the page with the keys after the last cell. Only interior pages have one.
	rightmostChild uint32
}

// treeWalk reads the pages of one b-tree and their overflow pages. It fails on a page that it already read, because
// only a corrupt file leads to a page twice, and following it could repeat content or take forever.
type treeWalk struct {
	file    *File
	visited map[uint32]bool
}

func (f *File) newTreeWalk() treeWalk {
	return treeWalk{file: f, visited: make(map[uint32]bool)}
}

// readPage returns the usable bytes of a page.
func (w treeWalk) readPage(number uint32) ([]byte, error) {
	if w.visited[number] {
		return nil, fmt.Errorf("%w: page %d is used twice", ErrCorrupt, number)
	}
	w.visited[number] = true
	return w.file.readPage(number)
}

// readTreePage reads a page at a depth below the root, which is at depth 0.
func (w treeWalk) readTreePage(number uint32, depth int) (treePage, error) {
	if depth >= maxTreeDepth {
		return treePage{}, fmt.Errorf("%w: a b-tree has more than %d levels", ErrCorrupt, maxTreeDepth)
	}
	data, err := w.readPage(number)
	if err != nil {
		return treePage{}, err
	}
	header := data
	if number == 1 {
		header = data[headerSize:]
	}

	page := treePage{kind: pageKind(header[0])}
	pointers := header[leafPageHeaderSize:]
	if page.kind == interiorTablePage || page.kind == interiorIndexPage {
		page.rightmostChild = binary.BigEndian.Uint32(header[rightmostChildOffset:])
		pointers = header[interiorPageHeaderSize:]
	}
	cellCount := int(binary.BigEndian.Uint16(header[cellCountOffset:]))
	if cellCount == 0 && depth > 0 {
		return treePage{}, fmt.Errorf("%w: page %d is empty but isn't the root of its tree", ErrCorrupt, number)
	}
	// No cell can start after the pointers if they don't fit on the page, so the loop stops at the first one.
	endOfPointers := len(data) - len(pointers) + cellCount*cellPointerSize
	page.cells = make([][]byte, cellCount)
	for i := range page.cells {
		offset := int(binary.BigEndian.Uint16(pointers[i*cellPointerSize:]))
		if offset < endOfPointers || offset > len(data) {
			return treePage{}, fmt.Errorf("%w: a cell of page %d starts in the wrong place", ErrCorrupt, number)
		}
		page.cells[i] = data[offset:]
	}
	return page, nil
}

// cutPageNumber splits b into the page number at its start and the rest.
func cutPageNumber(b []byte) (number uint32, rest []byte, err error) {
	if len(b) < pageNumberSize {
		return 0, nil, fmt.Errorf("%w: a page number is cut off", ErrCorrupt)
	}
	return binary.BigEndian.Uint32(b), b[pageNumberSize:], nil
}

// maxPayloadSize is the size of the largest row or index entry that SQLite can store.
const maxPayloadSize = math.MaxInt32

// readPayload returns a payload of size bytes that starts in cell. A payload over maxLocalSize continues on a chain
// of overflow pages.
func (w treeWalk) readPayload(cell []byte, size uint64, maxLocalSize int) ([]byte, error) {
	// This check also limits the memory and the pages that a corrupt size can use.
	if size > uint64(min(w.file.size, maxPayloadSize)) {
		return nil, fmt.Errorf("%w: a payload of %d bytes is too large", ErrCorrupt, size)
	}
	localSize := int(size)
	if localSize > maxLocalSize {
		localSize = w.file.overflowingLocalSize(localSize, maxLocalSize)
	}
	if localSize > len(cell) {
		return nil, fmt.Errorf("%w: a payload ends outside its page", ErrCorrupt)
	}
	if localSize == int(size) {
		return cell[:localSize], nil
	}

	payload := make([]byte, localSize, size)
	copy(payload, cell)
	next, _, err := cutPageNumber(cell[localSize:])
	if err != nil {
		return nil, err
	}
	for len(payload) < int(size) {
		page, err := w.readPage(next)
		if err != nil {
			return nil, fmt.Errorf("read the rest of a payload: %w", err)
		}
		next = binary.BigEndian.Uint32(page)
		content := page[pageNumberSize:]
		payload = append(payload, content[:min(len(content), int(size)-len(payload))]...)
	}
	return payload, nil
}

// maxLocalTableSize is the size of the largest payload that a table leaf cell holds without overflow pages.
func (f *File) maxLocalTableSize() int {
	return f.usableSize - 35
}

// maxLocalIndexSize is the size of the largest payload that an index cell holds without overflow pages.
func (f *File) maxLocalIndexSize() int {
	return (f.usableSize-12)*64/255 - 23
}

// overflowingLocalSize returns how much of a payload with overflow pages stays in its cell. The file format chooses it
// so that the last overflow page is full if possible.
func (f *File) overflowingLocalSize(size, maxLocalSize int) int {
	minLocalSize := (f.usableSize-12)*32/255 - 23
	localSize := minLocalSize + (size-minLocalSize)%(f.usableSize-pageNumberSize)
	if localSize > maxLocalSize {
		return minLocalSize
	}
	return localSize
}
