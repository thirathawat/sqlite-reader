package sql

import (
	"fmt"
	"math"
)

// ResultKind is what a query returns.
type ResultKind int

const (
	// AllColumns returns every column of each row.
	AllColumns ResultKind = iota
	// NamedColumns returns the columns that the query lists.
	NamedColumns
	// RowCount returns the number of rows.
	RowCount
)

// Select is a query on one table.
type Select struct {
	Table  string
	Result ResultKind
	// Columns has the names in the query. It's empty unless Result is NamedColumns.
	Columns []string
	// Where has the conditions. A row must match all of them. It's empty without a WHERE clause.
	Where []Condition
	// Limit is the largest number of rows to return. Without a LIMIT clause, it's math.MaxInt64.
	Limit int64
}

// ParseSelect parses a SELECT statement with this form:
//
//	SELECT {* | COUNT(*) | column, ...} FROM table [WHERE condition [AND condition ...]] [LIMIT count]
func ParseSelect(statement string) (Select, error) {
	p, err := newParser(statement)
	if err != nil {
		return Select{}, err
	}
	query, err := p.parseSelect()
	if err != nil {
		return Select{}, err
	}
	for p.takeSymbol(";") {
	}
	if p.peek(0).kind != tokenEnd {
		return Select{}, fmt.Errorf("found %s, which isn't supported here", p.peek(0))
	}
	return query, nil
}

func (p *parser) parseSelect() (Select, error) {
	if !p.takeKeyword("SELECT") {
		return Select{}, p.unexpected("SELECT")
	}
	var query Select
	var err error
	query.Result, query.Columns, err = p.parseResult()
	if err != nil {
		return Select{}, err
	}
	if !p.takeKeyword("FROM") {
		return Select{}, p.unexpected("FROM")
	}
	query.Table, err = p.parseTableName()
	if err != nil {
		return Select{}, err
	}
	query.Where, err = p.parseWhere()
	if err != nil {
		return Select{}, err
	}
	query.Limit, err = p.parseLimit()
	if err != nil {
		return Select{}, err
	}
	return query, nil
}

func (p *parser) parseResult() (ResultKind, []string, error) {
	if p.takeSymbol("*") {
		return AllColumns, nil, nil
	}
	if p.peek(0).isKeyword("COUNT") && p.peek(1).isSymbol("(") {
		p.next()
		p.next()
		if !p.takeSymbol("*") || !p.takeSymbol(")") {
			return 0, nil, p.unexpected("COUNT(*)")
		}
		return RowCount, nil, nil
	}

	var columns []string
	for {
		column, err := p.parseColumnName()
		if err != nil {
			return 0, nil, err
		}
		columns = append(columns, column)
		if !p.takeSymbol(",") {
			return NamedColumns, columns, nil
		}
	}
}

// parseLimit parses an optional LIMIT clause.
func (p *parser) parseLimit() (int64, error) {
	if !p.takeKeyword("LIMIT") {
		return math.MaxInt64, nil
	}
	const want = "a number of rows"
	if p.peek(0).kind != tokenNumber {
		return 0, p.unexpected(want)
	}
	text := p.next().text
	number, ok := parseNumberLiteral("", text)
	limit, isInteger := number.(int64)
	if !ok || !isInteger || limit < 0 {
		return 0, fmt.Errorf("found %q where the statement needs %s", text, want)
	}
	return limit, nil
}
