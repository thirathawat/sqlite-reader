package sql

import (
	"fmt"
	"slices"
	"strings"
)

// parser reads the tokens of a statement from left to right.
type parser struct {
	tokens []token
}

func newParser(statement string) (*parser, error) {
	tokens, err := tokenize(statement)
	if err != nil {
		return nil, err
	}
	return &parser{tokens: tokens}, nil
}

// peek returns the token at offset after the next one. After the last token, it returns a tokenEnd.
func (p *parser) peek(offset int) token {
	return p.tokens[min(offset, len(p.tokens)-1)]
}

// next returns the next token and moves past it. It stays on the tokenEnd.
func (p *parser) next() token {
	next := p.tokens[0]
	if next.kind != tokenEnd {
		p.tokens = p.tokens[1:]
	}
	return next
}

// takeKeyword moves past the next token if it's keyword, and reports whether it did.
func (p *parser) takeKeyword(keyword string) bool {
	return p.take(p.peek(0).isKeyword(keyword))
}

// takeSymbol moves past the next token if it's symbol, and reports whether it did.
func (p *parser) takeSymbol(symbol string) bool {
	return p.take(p.peek(0).isSymbol(symbol))
}

func (p *parser) take(isMatch bool) bool {
	if isMatch {
		p.next()
	}
	return isMatch
}

// unexpected returns an error that says what the statement needs in place of the next token.
func (p *parser) unexpected(want string) error {
	return fmt.Errorf("found %s where the statement needs %s", p.peek(0), want)
}

func (p *parser) parseTableName() (string, error) {
	return p.parseName("a table name", reservedWords)
}

func (p *parser) parseColumnName() (string, error) {
	return p.parseName("a column name", slices.Concat(reservedWords, expressionWords))
}

// parseName parses a name, which can't be one of the reserved words unless it has quotes.
func (p *parser) parseName(want string, reserved []string) (string, error) {
	name := p.peek(0)
	if !name.isName() {
		return "", p.unexpected(want)
	}
	// SQLite reads a word that starts with $ as a parameter.
	if name.isKeyword(reserved...) || name.kind == tokenWord && strings.HasPrefix(name.text, "$") {
		return "", fmt.Errorf("%w (to use %s as a name, put it in double quotes)", p.unexpected(want), name)
	}
	return p.next().text, nil
}
