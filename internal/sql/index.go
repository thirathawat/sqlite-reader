package sql

// IndexedColumn returns the name of the column in a CREATE INDEX statement if the index has every row of its table, in
// ascending order of that one column and with the column's own collation. For any other index, ok is false.
func IndexedColumn(statement string) (column string, ok bool) {
	tokens, err := tokenize(statement)
	if err != nil {
		return "", false
	}
	// The statement ends in this form: ON table (column [ASC])
	on := indexKeyword(tokens, "ON")
	const listOffset = 3
	if on < 0 || len(tokens) <= on+listOffset {
		return "", false
	}
	columns, rest, err := splitList(tokens[on+listOffset:])
	if err != nil || len(columns) != 1 || rest[0].kind != tokenEnd {
		return "", false
	}
	terms := columns[0]
	isPlain := len(terms) == 1 || len(terms) == 2 && terms[1].isKeyword("ASC")
	if !isPlain || !terms[0].isName() || terms[0].isKeyword(reservedColumnWords...) {
		return "", false
	}
	return terms[0].text, true
}
