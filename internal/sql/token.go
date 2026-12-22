// Package sql parses the parts of SQLite's SQL dialect that reading a table needs.
package sql

import (
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

type tokenKind int

const (
	// tokenEnd follows the last token of a statement.
	tokenEnd tokenKind = iota
	// tokenWord is a keyword or a name without quotes.
	tokenWord
	tokenQuotedName
	tokenString
	// tokenBlob is a blob literal. Its text has the decoded bytes.
	tokenBlob
	tokenNumber
	tokenSymbol
)

type token struct {
	kind tokenKind
	text string
	// start and end are the positions of the token in its statement.
	start, end int
}

// isKeyword reports whether t is one of keywords.
func (t token) isKeyword(keywords ...string) bool {
	return t.kind == tokenWord && slices.ContainsFunc(keywords, func(keyword string) bool { return IsSameName(t.text, keyword) })
}

func (t token) isSymbol(symbol string) bool {
	return t.kind == tokenSymbol && t.text == symbol
}

// isName reports whether t can be the name of a table or a column.
func (t token) isName() bool {
	return t.kind == tokenWord || t.kind == tokenQuotedName
}

// isNameOrString reports whether t can be a name in a column definition, where SQLite also accepts a string.
func (t token) isNameOrString() bool {
	return t.isName() || t.kind == tokenString
}

// String returns t as an error message shows it.
func (t token) String() string {
	if t.kind == tokenEnd {
		return "the end of the statement"
	}
	return fmt.Sprintf("%q", t.text)
}

var (
	spacePattern  = regexp.MustCompile(`^(?s:[ \t\n\v\f\r\x{feff}]+|--[^\n]*|/\*.*?(?:\*/|$))+`)
	hexPattern    = regexp.MustCompile(`^0[xX][0-9a-fA-F]+(?:_[0-9a-fA-F]+)*`)
	numberPattern = regexp.MustCompile(`^(?:[0-9]+(?:_[0-9]+)*(?:\.(?:[0-9]+(?:_[0-9]+)*)?)?|\.[0-9]+(?:_[0-9]+)*)(?:[eE][+-]?[0-9]+(?:_[0-9]+)*)?`)
	symbolPattern = regexp.MustCompile(`^(?:==|!=|<>|<=|>=|\|\||.)`)
)

// tokenize splits a statement into tokens without spaces and comments. As in SQLite, a comment can end with the
// statement. The last token is always a tokenEnd.
func tokenize(statement string) ([]token, error) {
	var tokens []token
	position := 0
	for {
		position += len(spacePattern.FindString(statement[position:]))
		if position == len(statement) {
			return append(tokens, token{kind: tokenEnd}), nil
		}
		next, length, err := scanToken(statement[position:])
		if err != nil {
			return nil, err
		}
		next.start, next.end = position, position+length
		tokens = append(tokens, next)
		position = next.end
	}
}

// Terminate adds a semicolon to the end of a statement. If the statement ends in a comment, it ends the comment first,
// so that the semicolon isn't part of it.
func Terminate(statement string) string {
	for _, terminator := range []string{";", "\n;", "*/;"} {
		tokens, err := tokenize(statement + terminator)
		if err == nil && len(tokens) > 1 && tokens[len(tokens)-2].isSymbol(";") {
			return statement + terminator
		}
	}
	return statement + ";"
}

// scanToken returns the token at the start of a statement and its length in bytes.
func scanToken(statement string) (next token, length int, err error) {
	switch first := statement[0]; {
	case first == '\'':
		return scanQuoted(statement, tokenString)
	case first == '"', first == '`', first == '[':
		return scanQuoted(statement, tokenQuotedName)
	case (first == 'x' || first == 'X') && strings.HasPrefix(statement[1:], "'"):
		return scanBlob(statement)
	}

	number := hexPattern.FindString(statement)
	if number == "" {
		number = numberPattern.FindString(statement)
	}
	if number != "" {
		if wordLength(statement[len(number):]) > 0 {
			return token{}, 0, fmt.Errorf("invalid number that starts with %q", number)
		}
		return token{kind: tokenNumber, text: number}, len(number), nil
	}
	if word := statement[:wordLength(statement)]; word != "" {
		return token{kind: tokenWord, text: word}, len(word), nil
	}
	symbol := symbolPattern.FindString(statement)
	return token{kind: tokenSymbol, text: symbol}, len(symbol), nil
}

// scanQuoted scans a string or a quoted name. Two closing quotes in a row stand for one, except for brackets.
func scanQuoted(statement string, kind tokenKind) (next token, length int, err error) {
	quote := statement[:1]
	if quote == "[" {
		end := strings.Index(statement, "]")
		if end < 0 {
			return token{}, 0, errors.New("a [ never ends")
		}
		return token{kind: kind, text: statement[1:end]}, end + 1, nil
	}

	var text strings.Builder
	rest := statement[1:]
	for {
		part, afterQuote, isClosed := strings.Cut(rest, quote)
		if !isClosed {
			return token{}, 0, fmt.Errorf("a %s never ends", quote)
		}
		text.WriteString(part)
		if !strings.HasPrefix(afterQuote, quote) {
			return token{kind: kind, text: text.String()}, len(statement) - len(afterQuote), nil
		}
		text.WriteString(quote)
		rest = afterQuote[1:]
	}
}

func scanBlob(statement string) (next token, length int, err error) {
	digits, length, err := scanQuoted(statement[1:], tokenString)
	if err != nil {
		return token{}, 0, err
	}
	blob, err := hex.DecodeString(digits.text)
	if err != nil {
		return token{}, 0, fmt.Errorf("invalid blob: %w", err)
	}
	return token{kind: tokenBlob, text: string(blob)}, length + 1, nil
}

// wordLength returns the length in bytes of the word at the start of text.
func wordLength(text string) int {
	length := strings.IndexFunc(text, func(r rune) bool {
		isWordRune := 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9' ||
			r == '_' || r == '$' || r >= utf8.RuneSelf
		return !isWordRune
	})
	if length < 0 {
		return len(text)
	}
	return length
}
