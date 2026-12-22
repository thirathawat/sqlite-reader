package query

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

// filter is a condition on a column of a table.
type filter struct {
	column   int
	operator sql.Operator
	// value is the value to compare with, after the conversion that the column needs.
	value   dbfile.Value
	collate collation
}

// newFilters returns the filters for the conditions of a query.
func (t table) newFilters(conditions []sql.Condition) ([]filter, error) {
	filters := make([]filter, len(conditions))
	for i, condition := range conditions {
		index, err := t.columnIndex(condition.Column)
		if err != nil {
			return nil, err
		}
		column := t.column(index)
		filters[i] = filter{column: index, operator: condition.Operator}
		if condition.Operator == sql.IsNull || condition.Operator == sql.IsNotNull {
			continue
		}
		filters[i].value, err = comparisonValue(condition.Value, column.Affinity)
		if err != nil {
			return nil, fmt.Errorf("compare column %s: %w", column.Name, err)
		}
		filters[i].collate, err = newCollation(column.Collation)
		if err != nil {
			return nil, fmt.Errorf("compare column %s: %w", column.Name, err)
		}
	}
	return filters, nil
}

// comparisonValue converts a literal before a comparison with a column of the given affinity.
func comparisonValue(literal dbfile.Value, affinity sql.Affinity) (dbfile.Value, error) {
	if _, isFloat := literal.(float64); isFloat && affinity == sql.TextAffinity {
		// Versions of SQLite convert the same number to texts with different digits, so no result is right for all of them.
		return nil, errors.New("the column has text, so write the number as a string in single quotes")
	}
	if affinity == sql.RealAffinity {
		// Integers and floating-point numbers compare by their exact values, so the literal must not become a float.
		affinity = sql.NumericAffinity
	}
	return convert(literal, affinity), nil
}

// matches reports whether the filter's condition is true for a value of its column.
func (f filter) matches(value dbfile.Value) bool {
	switch f.operator {
	case sql.IsNull:
		return value == nil
	case sql.IsNotNull:
		return value != nil
	}
	if value == nil || f.value == nil {
		return false
	}
	order := compare(value, f.value, f.collate)
	switch f.operator {
	case sql.Equal:
		return order == 0
	case sql.NotEqual:
		return order != 0
	case sql.Less:
		return order < 0
	case sql.LessOrEqual:
		return order <= 0
	case sql.Greater:
		return order > 0
	case sql.GreaterOrEqual:
		return order >= 0
	default:
		panic(fmt.Sprintf("unknown operator %d", f.operator))
	}
}

// collation returns the form of a text that decides its order.
type collation func(text string) string

func newCollation(name string) (collation, error) {
	switch name {
	case sql.BinaryCollation:
		return func(text string) string { return text }, nil
	case "nocase":
		return sql.LowerASCII, nil
	case "rtrim":
		return func(text string) string { return strings.TrimRight(text, " ") }, nil
	default:
		return nil, fmt.Errorf("the collation %s isn't supported", name)
	}
}

// compare returns the order of two values that aren't NULL: numbers, then text, and then blobs.
func compare(a, b dbfile.Value, collate collation) int {
	if order := cmp.Compare(storageRank(a), storageRank(b)); order != 0 {
		return order
	}
	switch a := a.(type) {
	case string:
		return strings.Compare(collate(a), collate(b.(string)))
	case int64:
		if float, ok := b.(float64); ok {
			return compareIntegerWithFloat(a, float)
		}
		return cmp.Compare(a, b.(int64))
	case float64:
		if integer, ok := b.(int64); ok {
			return -compareIntegerWithFloat(integer, a)
		}
		return cmp.Compare(a, b.(float64))
	default:
		return bytes.Compare(a.([]byte), b.([]byte))
	}
}

// storageRank returns the position of a value's storage class in the order of all values that aren't NULL.
func storageRank(value dbfile.Value) int {
	switch value.(type) {
	case int64, float64:
		return 0
	case string:
		return 1
	default:
		return 2
	}
}

// compareIntegerWithFloat compares the exact values. Converting a large integer to a float would round it.
func compareIntegerWithFloat(integer int64, float float64) int {
	switch {
	case float < math.MinInt64:
		return 1
	case float >= math.MaxInt64:
		return -1
	}
	whole, fraction := math.Modf(float)
	if order := cmp.Compare(integer, int64(whole)); order != 0 {
		return order
	}
	return cmp.Compare(0, fraction)
}
