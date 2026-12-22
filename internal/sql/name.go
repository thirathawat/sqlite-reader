package sql

import "slices"

// reservedWords has the keywords that SQLite never reads as a name without quotes.
var reservedWords = []string{
	"ADD", "ALL", "ALTER", "AND", "AS", "AUTOINCREMENT", "BETWEEN", "CASE", "CHECK", "COLLATE", "COMMIT", "CONSTRAINT",
	"CREATE", "DEFAULT", "DEFERRABLE", "DELETE", "DISTINCT", "DROP", "ELSE", "ESCAPE", "EXCEPT", "EXISTS", "FOREIGN",
	"FROM", "GROUP", "HAVING", "IN", "INDEX", "INSERT", "INTERSECT", "INTO", "IS", "ISNULL", "JOIN", "LIMIT", "NOT",
	"NOTHING", "NOTNULL", "NULL", "ON", "OR", "ORDER", "PRIMARY", "REFERENCES", "RETURNING", "SELECT", "SET", "TABLE",
	"THEN", "TO", "TRANSACTION", "UNION", "UNIQUE", "UPDATE", "USING", "VALUES", "WHEN", "WHERE",
}

// reservedColumnWords has the keywords that SQLite never reads as the name of a column without quotes. Some of them can be
// the name of a table, but have another meaning in an expression.
var reservedColumnWords = slices.Concat(reservedWords, []string{"CAST", "CURRENT_DATE", "CURRENT_TIME", "CURRENT_TIMESTAMP", "RAISE"})

// IsSameName reports whether two names of tables or columns are the same. SQLite ignores the case of ASCII letters only.
func IsSameName(a, b string) bool {
	return LowerASCII(a) == LowerASCII(b)
}

// LowerASCII returns text with its ASCII letters in lower case. SQLite leaves other letters as they are.
func LowerASCII(text string) string {
	lower := []byte(text)
	for i, b := range lower {
		if 'A' <= b && b <= 'Z' {
			lower[i] = b + ('a' - 'A')
		}
	}
	return string(lower)
}
