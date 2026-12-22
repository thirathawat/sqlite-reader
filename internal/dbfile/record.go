package dbfile

import (
	"encoding/binary"
	"fmt"
	"math"
	"slices"
)

// Value is a value of a SQLite storage class: nil, int64, float64, string or []byte.
type Value any

// Serial types that tell how a record stores a value.
const (
	serialNull      = 0
	serialInt48     = 5
	serialInt64     = 6
	serialFloat     = 7
	serialZero      = 8
	serialOne       = 9
	serialFirstBlob = 12
)

// decodeRecord returns the values in a record, which is a header with their serial types followed by their content.
func decodeRecord(record []byte) ([]Value, error) {
	size, afterSize, err := cutVarint(record)
	if err != nil {
		return nil, err
	}
	sizeLength := len(record) - len(afterSize)
	if size < uint64(sizeLength) || size > uint64(len(record)) {
		return nil, fmt.Errorf("%w: a record header has the wrong size", errCorrupt)
	}

	types, content := record[sizeLength:size], record[size:]
	var values []Value
	for len(types) > 0 {
		var serialType uint64
		serialType, types, err = cutVarint(types)
		if err != nil {
			return nil, err
		}
		contentSize := contentSize(serialType)
		if contentSize > uint64(len(content)) {
			return nil, fmt.Errorf("%w: a value ends outside its record", errCorrupt)
		}
		value, err := decodeValue(serialType, content[:contentSize])
		if err != nil {
			return nil, err
		}
		values = append(values, value)
		content = content[contentSize:]
	}
	if len(content) > 0 {
		return nil, fmt.Errorf("%w: a record is longer than its values", errCorrupt)
	}
	return values, nil
}

// contentSize returns the number of bytes that a value of serialType uses in a record.
func contentSize(serialType uint64) uint64 {
	switch {
	case serialType >= serialFirstBlob:
		return (serialType - serialFirstBlob) / 2
	case serialType == serialInt48:
		return 6
	case serialType == serialInt64, serialType == serialFloat:
		return 8
	case serialType < serialInt48:
		return serialType
	default:
		return 0
	}
}

func decodeValue(serialType uint64, content []byte) (Value, error) {
	switch {
	case serialType >= serialFirstBlob && serialType%2 == 0:
		return slices.Clip(content), nil
	case serialType >= serialFirstBlob:
		return string(content), nil
	case serialType == serialNull:
		return nil, nil
	case serialType == serialFloat:
		float := math.Float64frombits(binary.BigEndian.Uint64(content))
		if math.IsNaN(float) {
			return nil, nil
		}
		return float, nil
	case serialType == serialZero:
		return int64(0), nil
	case serialType == serialOne:
		return int64(1), nil
	case serialType <= serialInt64:
		return decodeInteger(content), nil
	default:
		return nil, fmt.Errorf("%w: a value has the reserved serial type %d", errCorrupt, serialType)
	}
}

// decodeInteger decodes a big-endian two's-complement integer of at least one byte.
func decodeInteger(content []byte) int64 {
	value := int64(int8(content[0]))
	for _, b := range content[1:] {
		value = value<<8 | int64(b)
	}
	return value
}

// maxVarintLength is the length of the longest varint. All 8 bits of its last byte belong to the value.
const maxVarintLength = 9

// cutVarint splits b into the big-endian varint at its start and the rest.
func cutVarint(b []byte) (value uint64, rest []byte, err error) {
	for i, next := range b[:min(len(b), maxVarintLength)] {
		if i == maxVarintLength-1 {
			return value<<8 | uint64(next), b[maxVarintLength:], nil
		}
		value = value<<7 | uint64(next&0x7f)
		if hasMore := next&0x80 != 0; !hasMore {
			return value, b[i+1:], nil
		}
	}
	return 0, nil, fmt.Errorf("%w: a number is cut off", errCorrupt)
}
