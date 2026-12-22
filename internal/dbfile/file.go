// Package dbfile reads the schema, tables and indexes in a SQLite database file.
//
// It follows the format that https://www.sqlite.org/fileformat.html describes, and takes no locks, so another
// program must not change the file at the same time.
package dbfile

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	headerSize  = 100
	headerMagic = "SQLite format 3\x00"

	pageSizeOffset     = 16
	readVersionOffset  = 19
	reservedSizeOffset = 20
	changeCountOffset  = 24
	pageCountOffset    = 28
	textEncodingOffset = 56
	// pageCountVersionOffset has the change count of the last change that updated the page count.
	pageCountVersionOffset = 92

	minPageSize = 512
	maxPageSize = 65536
	// encodedMaxPageSize stands for maxPageSize, which doesn't fit in its 2-byte field.
	encodedMaxPageSize = 1
	// minUsableSize is the smallest page size without reserved bytes that SQLite allows.
	minUsableSize = 480

	// maxReadVersion is the newest file format that this package reads.
	maxReadVersion = 2
)

// Values of the text encoding field.
const (
	encodingUnset = 0
	encodingUTF8  = 1
)

// File is an open database file. Its methods are safe for concurrent use, except for Close.
type File struct {
	file     *os.File
	size     int64
	pageSize int
	// usableSize is the page size without the bytes that extensions reserve at the end of each page.
	usableSize int
}

// Open opens the database file at path. It returns an error if the database has changes that are only in a
// separate WAL or journal file, because reading the database file alone would give wrong results.
func Open(path string) (*File, error) {
	// This comes first because a file with pending changes can look corrupt.
	if err := checkPendingChanges(path); err != nil {
		return nil, err
	}
	osFile, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	file, err := newFile(osFile)
	if err != nil {
		return nil, errors.Join(err, osFile.Close())
	}
	return file, nil
}

// Close closes the file.
func (f *File) Close() error {
	return f.file.Close()
}

// readPage returns the usable bytes of a page. Page numbers start at 1.
func (f *File) readPage(number uint32) ([]byte, error) {
	if number == 0 {
		return nil, fmt.Errorf("%w: a page number is 0", ErrCorrupt)
	}
	page := make([]byte, f.usableSize)
	_, err := f.file.ReadAt(page, (int64(number)-1)*int64(f.pageSize))
	if errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%w: page %d is after the end of the file", ErrCorrupt, number)
	}
	if err != nil {
		return nil, fmt.Errorf("read page %d: %w", number, err)
	}
	return page, nil
}

func newFile(osFile *os.File) (*File, error) {
	stat, err := osFile.Stat()
	if err != nil {
		return nil, err
	}
	header := make([]byte, headerSize)
	if _, err := osFile.ReadAt(header, 0); err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if stat.Size() == 0 {
		return nil, errors.New("the file is empty")
	}
	if string(header[:len(headerMagic)]) != headerMagic || stat.Size() < headerSize {
		return nil, errors.New("not a SQLite database")
	}

	pageSize := int(binary.BigEndian.Uint16(header[pageSizeOffset:]))
	if pageSize == encodedMaxPageSize {
		pageSize = maxPageSize
	}
	usableSize := pageSize - int(header[reservedSizeOffset])
	if isPowerOfTwo := pageSize&(pageSize-1) == 0; !isPowerOfTwo || pageSize < minPageSize || usableSize < minUsableSize {
		return nil, fmt.Errorf("invalid page size %d with %d reserved bytes", pageSize, header[reservedSizeOffset])
	}
	if version := header[readVersionOffset]; version > maxReadVersion {
		return nil, fmt.Errorf("unsupported file format version %d", version)
	}
	if encoding := binary.BigEndian.Uint32(header[textEncodingOffset:]); encoding != encodingUnset && encoding != encodingUTF8 {
		return nil, errors.New("unsupported text encoding: only UTF-8 databases are supported")
	}
	// Old versions of SQLite don't update the page count, so it's valid only if it belongs to the last change.
	hasPageCount := binary.BigEndian.Uint32(header[pageCountVersionOffset:]) == binary.BigEndian.Uint32(header[changeCountOffset:])
	pageCount := int64(binary.BigEndian.Uint32(header[pageCountOffset:]))
	if hasPageCount && pageCount*int64(pageSize) > stat.Size() {
		return nil, fmt.Errorf("%w: the file is shorter than its %d pages", ErrCorrupt, pageCount)
	}
	return &File{file: osFile, size: stat.Size(), pageSize: pageSize, usableSize: usableSize}, nil
}

// checkPendingChanges returns an error if the WAL or the rollback journal of a database holds changes.
func checkPendingChanges(path string) error {
	// SQLite names these files after the database file, not after a symbolic link to it.
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}

	stat, err := os.Stat(path + "-wal")
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err == nil && stat.Size() > 0 {
		return fmt.Errorf("recent changes might be only in %s-wal: close the programs that use the database, "+
			"or run PRAGMA wal_checkpoint(TRUNCATE) with sqlite3", path)
	}

	isHot, err := isHotJournal(path + "-journal")
	if err != nil {
		return err
	}
	if isHot {
		return fmt.Errorf("%s-journal holds an unfinished change: wait for it to finish, "+
			"or open the database with sqlite3 to recover it", path)
	}
	return nil
}

// isHotJournal reports whether the journal at path has a change to roll back. SQLite clears the start of a journal
// that it keeps for later use.
func isHotJournal(path string) (bool, error) {
	journal, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	start := make([]byte, 1)
	n, err := journal.Read(start)
	if errors.Is(err, io.EOF) {
		err = nil
	}
	return n == 1 && start[0] != 0, errors.Join(err, journal.Close())
}
