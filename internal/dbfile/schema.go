package dbfile

import (
	"fmt"
	"math"
)

// ObjectType is the kind of a schema object.
type ObjectType string

const (
	// TableObject is the type of tables, including virtual tables.
	TableObject ObjectType = "table"
	// IndexObject is the type of indexes.
	IndexObject ObjectType = "index"
)

// Object is a table, index, view or trigger in the schema of a database.
type Object struct {
	Type ObjectType
	Name string
	// TableName is the table that an index or a trigger belongs to. For other objects, it's the same as Name.
	TableName string
	// RootPage is 0 for objects without a b-tree, such as views and virtual tables.
	RootPage uint32
	// SQL is the statement that creates the object. It's empty for the indexes that SQLite creates for constraints.
	SQL string
}

// schemaRootPage is the root of the table that holds the schema.
const schemaRootPage = 1

// ReadObjects reads the objects in the schema, in the order that SQLite stores them.
func (f *File) ReadObjects() ([]Object, error) {
	var objects []Object
	for row, err := range f.Rows(schemaRootPage) {
		if err != nil {
			return nil, fmt.Errorf("read the schema: %w", err)
		}
		object, err := newObject(row.Values)
		if err != nil {
			return nil, fmt.Errorf("read the schema: %w", err)
		}
		objects = append(objects, object)
	}
	return objects, nil
}

// newObject returns the object that a row of the schema table describes.
func newObject(values []Value) (Object, error) {
	const columnCount = 5
	if len(values) != columnCount {
		return Object{}, fmt.Errorf("%w: a row has %d columns, want %d", ErrCorrupt, len(values), columnCount)
	}
	objectType, hasType := values[0].(string)
	name, hasName := values[1].(string)
	tableName, hasTableName := values[2].(string)
	// SQLite can store NULL for an object without a b-tree.
	rootPage, hasRootPage := values[3].(int64)
	if values[3] == nil {
		hasRootPage = true
	}
	sql, hasSQL := values[4].(string)
	if values[4] == nil {
		hasSQL = true
	}
	if !hasType || !hasName || !hasTableName || !hasRootPage || !hasSQL || rootPage < 0 || rootPage > math.MaxUint32 {
		return Object{}, fmt.Errorf("%w: a row has an invalid value", ErrCorrupt)
	}
	return Object{
		Type:      ObjectType(objectType),
		Name:      name,
		TableName: tableName,
		RootPage:  uint32(rootPage),
		SQL:       sql,
	}, nil
}
