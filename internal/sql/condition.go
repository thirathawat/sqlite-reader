package sql

import "fmt"

// Operator is the operator of a condition.
type Operator int

// The operators that a condition can have.
const (
	Equal Operator = iota
	NotEqual
	Less
	LessOrEqual
	Greater
	GreaterOrEqual
	IsNull
	IsNotNull
)

// comparisonOperators has the operators that take a value.
var comparisonOperators = map[string]Operator{
	"=":  Equal,
	"==": Equal,
	"!=": NotEqual,
	"<>": NotEqual,
	"<":  Less,
	"<=": LessOrEqual,
	">":  Greater,
	">=": GreaterOrEqual,
}

// Condition is a condition on a column in a WHERE clause.
type Condition struct {
	Column   string
	Operator Operator
	// Value is the value to compare with: nil, int64, float64, string or []byte. It's nil for IsNull and IsNotNull.
	Value any
}

// parseWhere parses an optional WHERE clause, which has one or more conditions with AND between them.
func (p *parser) parseWhere() ([]Condition, error) {
	if !p.takeKeyword("WHERE") {
		return nil, nil
	}
	var conditions []Condition
	for {
		condition, err := p.parseCondition()
		if err != nil {
			return nil, err
		}
		conditions = append(conditions, condition)
		if !p.takeKeyword("AND") {
			return conditions, nil
		}
	}
}

func (p *parser) parseCondition() (Condition, error) {
	column, err := p.parseColumnName()
	if err != nil {
		return Condition{}, err
	}
	if p.takeKeyword("IS") {
		operator := IsNull
		if p.takeKeyword("NOT") {
			operator = IsNotNull
		}
		if !p.takeKeyword("NULL") {
			return Condition{}, p.unexpected("NULL")
		}
		return Condition{Column: column, Operator: operator}, nil
	}

	symbol := p.peek(0)
	operator, isOperator := comparisonOperators[symbol.text]
	if symbol.kind != tokenSymbol || !isOperator {
		return Condition{}, p.unexpected("a comparison")
	}
	p.next()
	value, err := p.parseValue()
	if err != nil {
		return Condition{}, err
	}
	return Condition{Column: column, Operator: operator, Value: value}, nil
}

// parseValue parses a string, a blob, NULL or a number with an optional sign.
func (p *parser) parseValue() (any, error) {
	if p.takeKeyword("NULL") {
		return nil, nil
	}
	sign := ""
	if isSign(p.peek(0)) {
		sign = p.next().text
	}
	literal := p.peek(0)
	switch {
	case literal.kind == tokenNumber:
		p.next()
		number, ok := parseNumberLiteral(sign, literal.text)
		if !ok {
			return nil, fmt.Errorf("invalid number %s", literal)
		}
		return number, nil
	case literal.kind == tokenString && sign == "":
		return p.next().text, nil
	case literal.kind == tokenBlob && sign == "":
		return []byte(p.next().text), nil
	default:
		return nil, p.unexpected("a number, a string in single quotes, a blob, or NULL")
	}
}
