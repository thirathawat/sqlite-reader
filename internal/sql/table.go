package sql

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Affinity is the storage class that SQLite prefers for the values of a column.
type Affinity int

const (
	// BlobAffinity keeps values as they are.
	BlobAffinity Affinity = iota
	// TextAffinity converts numbers to text.
	TextAffinity
	// NumericAffinity converts text that looks like a number.
	NumericAffinity
	// IntegerAffinity works like NumericAffinity.
	IntegerAffinity
	// RealAffinity works like NumericAffinity, and converts integers to floating-point numbers.
	RealAffinity
)

// BinaryCollation is the default collation, which compares text by its bytes.
const BinaryCollation = "binary"

// Column is a column of a table.
type Column struct {
	Name     string
	Affinity Affinity
	// Collation is the name, in lower case, of the rule that compares text in the column.
	Collation string
	// IsRowID is true if the column is an alias for the row ID. The file stores NULL in its place.
	IsRowID bool
	// Default is the value of the column in rows that are older than the column: nil, int64, float64, string or []byte.
	Default any
	// HasComputedDefault is true if the default isn't a literal. In that case, Default is nil.
	HasComputedDefault bool
}

// ParseCreateTable returns the columns of a table from the CREATE TABLE statement in its schema. It returns an error for
// tables that store their rows in another way: virtual tables, tables without row IDs and tables with generated columns.
func ParseCreateTable(statement string) ([]Column, error) {
	tokens, err := tokenize(statement)
	if err != nil {
		return nil, err
	}
	if len(tokens) > 1 && tokens[1].isKeyword("VIRTUAL") {
		return nil, errors.New("virtual tables aren't supported")
	}
	start := slices.IndexFunc(tokens, func(t token) bool { return t.isSymbol("(") })
	if start < 0 {
		return nil, errors.New("the table has no list of columns")
	}
	definitions, options, err := splitList(tokens[start+1:])
	if err != nil {
		return nil, err
	}
	if indexKeyword(options, "WITHOUT") >= 0 {
		return nil, errors.New("tables without row IDs aren't supported")
	}
	isStrict := indexKeyword(options, "STRICT") >= 0

	columnCount := slices.IndexFunc(definitions, isTableConstraint)
	if columnCount < 0 {
		columnCount = len(definitions)
	}
	keyName, hasKey := primaryKeyColumn(definitions[columnCount:])
	columns := make([]Column, columnCount)
	for i, definition := range definitions[:columnCount] {
		columns[i], err = newColumn(statement, definition, isStrict)
		if err != nil {
			return nil, err
		}
		if hasKey && IsSameName(columns[i].Name, keyName) && declaredType(statement, definition).canBeRowID {
			columns[i].IsRowID = true
		}
	}
	return columns, nil
}

// splitList splits the tokens after an opening parenthesis at the commas up to the closing one. It returns the tokens
// after that separately.
func splitList(tokens []token) (items [][]token, rest []token, err error) {
	depth, start := 0, 0
	for i, t := range tokens {
		switch {
		case t.isSymbol("("):
			depth++
		case t.isSymbol(")") && depth > 0:
			depth--
		case t.isSymbol(")"):
			return append(items, tokens[start:i]), tokens[i+1:], nil
		case t.isSymbol(",") && depth == 0:
			items = append(items, tokens[start:i])
			start = i + 1
		}
	}
	return nil, nil, errors.New("a list never ends")
}

// indexKeyword returns the index of the first of keywords outside parentheses, or -1.
func indexKeyword(tokens []token, keywords ...string) int {
	depth := 0
	for i, t := range tokens {
		switch {
		case t.isSymbol("("):
			depth++
		case t.isSymbol(")"):
			depth--
		case depth == 0 && t.isKeyword(keywords...):
			return i
		}
	}
	return -1
}

func isTableConstraint(definition []token) bool {
	return len(definition) > 0 && definition[0].isKeyword("CONSTRAINT", "PRIMARY", "UNIQUE", "CHECK", "FOREIGN")
}

// primaryKeyColumn returns the name of the only column in the primary key of table constraints. If the constraints have
// no such key, ok is false.
func primaryKeyColumn(constraints [][]token) (name string, ok bool) {
	for _, constraint := range constraints {
		primary := indexKeyword(constraint, "PRIMARY")
		// The key has this form: PRIMARY KEY (column ...)
		const listOffset = 3
		if primary < 0 || len(constraint) < primary+listOffset {
			continue
		}
		columns, _, err := splitList(constraint[primary+listOffset:])
		if err != nil || len(columns) != 1 {
			continue
		}
		// The name can be in extra parentheses.
		column := slices.IndexFunc(columns[0], func(t token) bool { return !t.isSymbol("(") })
		if column >= 0 {
			return columns[0][column].text, true
		}
	}
	return "", false
}

func newColumn(statement string, definition []token, isStrict bool) (Column, error) {
	if len(definition) == 0 || !definition[0].isNameOrString() {
		return Column{}, errors.New("a column has no name")
	}
	if len(definition) > 1 && !definition[1].isNameOrString() {
		return Column{}, fmt.Errorf("found %s after the name of the column %s", definition[1], definition[0].text)
	}
	column := Column{Name: definition[0].text, Collation: BinaryCollation}
	if indexKeyword(definition[1:], "AS") >= 0 {
		return Column{}, fmt.Errorf("the generated column %s isn't supported", column.Name)
	}

	declared := declaredType(statement, definition)
	column.Affinity = affinityOf(declared.name)
	if isStrict && declared.name == "any" {
		column.Affinity = BlobAffinity
	}
	if primary := indexKeyword(definition, "PRIMARY"); primary >= 0 && declared.canBeRowID {
		// For historical reasons, SQLite doesn't use the row ID for a key that is descending here.
		isDescending := len(definition) > primary+2 && definition[primary+2].isKeyword("DESC")
		column.IsRowID = !isDescending
	}
	if collation := lastClause(definition, "COLLATE"); len(collation) > 0 {
		column.Collation = LowerASCII(collation[0].text)
	}
	if expression := lastClause(definition, "DEFAULT"); len(expression) > 0 {
		value, ok := defaultLiteral(expression, column.Affinity)
		if ok {
			column.Default = value
		} else {
			column.HasComputedDefault = true
		}
	}
	return column, nil
}

// columnType is the declared type of a column.
type columnType struct {
	// name is in lower case. It's an empty string if the column has no type.
	name string
	// canBeRowID reports whether a primary key of this type is an alias for the row ID.
	canBeRowID bool
}

// declaredType returns the type of a column as SQLite reads it, which is the text of the statement from the first to the
// last word of the type, with any comments in it.
func declaredType(statement string, definition []token) columnType {
	words := definition[1:]
	if end := indexKeyword(words, "CONSTRAINT", "PRIMARY", "NOT", "NULL", "UNIQUE", "CHECK", "DEFAULT", "COLLATE",
		"REFERENCES", "DEFERRABLE"); end >= 0 {
		words = words[:end]
	}
	if len(words) == 0 {
		return columnType{}
	}
	first, last := words[0], words[len(words)-1]
	text := withoutGeneratedAlways(LowerASCII(statement[first.start:last.end]))
	if first.kind == tokenWord {
		return columnType{name: text, canBeRowID: text == "integer"}
	}
	// SQLite removes the first and the last byte of a type that starts with a quote, even if other words follow a name in
	// brackets. If there's another quote between them, it reads only the name, and the type can't be the row ID.
	// The text has both bytes, because newColumn makes sure that a type starts with a word or a quote.
	name := text[1 : len(text)-1]
	canBeRowID := name == "integer"
	if strings.ContainsAny(name, "\"'`[") {
		name = LowerASCII(first.text)
	}
	if name == "" {
		// An empty name in quotes gives the column another affinity than no type.
		name = `""`
	}
	return columnType{name: name, canBeRowID: canBeRowID}
}

// withoutGeneratedAlways returns the text of a type without GENERATED ALWAYS at its end. Like SQLite, it also removes
// ALWAYS alone, but only from a text that is at least as long as both words.
func withoutGeneratedAlways(typeText string) string {
	text, hasAlways := strings.CutSuffix(typeText, "always")
	if !hasAlways || len(typeText) < len("generated always") {
		return typeText
	}
	text = strings.TrimRight(text, spaces)
	return strings.TrimRight(strings.TrimSuffix(text, "generated"), spaces)
}

// affinityOf applies the rules in https://www.sqlite.org/datatype3.html#determination_of_column_affinity.
func affinityOf(typeName string) Affinity {
	containsAny := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(part string) bool { return strings.Contains(typeName, part) })
	}
	switch {
	case containsAny("int"):
		return IntegerAffinity
	case containsAny("char", "clob", "text"):
		return TextAffinity
	case typeName == "", containsAny("blob"):
		return BlobAffinity
	case containsAny("real", "floa", "doub"):
		return RealAffinity
	default:
		return NumericAffinity
	}
}

// lastClause returns the tokens after the last use of a keyword that starts a clause of a column definition. If the
// definition doesn't have the clause, it returns nil. In SQLite, a later clause replaces an earlier one.
func lastClause(definition []token, keyword string) []token {
	var clause []token
	for {
		i := indexKeyword(definition, keyword)
		if i < 0 {
			return clause
		}
		// In the foreign key action SET DEFAULT, the keyword doesn't start a clause.
		isAction := i > 0 && definition[i-1].isKeyword("SET")
		definition = definition[i+1:]
		if !isAction && len(definition) > 0 {
			clause = definition
		}
	}
}

// defaultLiteral returns the literal at the start of tokens, which can be in parentheses. If there is no such literal, ok is
// false.
func defaultLiteral(tokens []token, affinity Affinity) (value any, ok bool) {
	depth := slices.IndexFunc(tokens, func(t token) bool { return !t.isSymbol("(") })
	if depth < 0 {
		return nil, false
	}
	value, rest, ok := cutLiteral(tokens[depth:], affinity)
	if !ok || len(rest) < depth {
		return nil, false
	}
	// A literal must be the only thing in its parentheses. Otherwise, it's a part of an expression.
	isWhole := !slices.ContainsFunc(rest[:depth], func(t token) bool { return !t.isSymbol(")") })
	return value, isWhole
}

// cutLiteral splits tokens into the literal at their start and the rest. If they don't start with a literal, ok is false.
func cutLiteral(tokens []token, affinity Affinity) (value any, rest []token, ok bool) {
	first, rest := tokens[0], tokens[1:]
	switch {
	case isSign(first) && len(rest) > 0 && rest[0].kind == tokenNumber:
		value, ok := numberDefault(first.text, rest[0].text, affinity)
		return value, rest[1:], ok
	case first.kind == tokenNumber:
		value, ok := numberDefault("", first.text, affinity)
		return value, rest, ok
	case first.kind == tokenBlob:
		return []byte(first.text), rest, true
	case first.isKeyword("NULL"):
		return nil, rest, true
	case first.isKeyword("TRUE"):
		return int64(1), rest, true
	case first.isKeyword("FALSE"):
		return int64(0), rest, true
	case first.isKeyword("CURRENT_TIME", "CURRENT_DATE", "CURRENT_TIMESTAMP"):
		return nil, nil, false
	case first.isNameOrString():
		return first.text, rest, true
	default:
		return nil, nil, false
	}
}

func numberDefault(sign, digits string, affinity Affinity) (value any, ok bool) {
	value, ok = parseNumberLiteral(sign, digits)
	if _, isFloat := value.(float64); isFloat && affinity == TextAffinity {
		// SQLite keeps the digits as the schema writes them, such as 7.50.
		return strings.TrimPrefix(sign, "+") + withoutSeparators(digits), ok
	}
	return value, ok
}

func isSign(t token) bool {
	return t.isSymbol("+") || t.isSymbol("-")
}
