// Command sqlite-reader reads SQLite database files without changing them.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/thirathawat/sqlite-reader/internal/dbfile"
	"github.com/thirathawat/sqlite-reader/internal/query"
	"github.com/thirathawat/sqlite-reader/internal/sql"
)

const usage = `Read a SQLite database file without changing it.

Usage:
  sqlite-reader tables FILE       Print the names of the tables
  sqlite-reader schema FILE       Print the SQL statements that create the schema
  sqlite-reader query FILE SQL    Print the result of a SELECT statement
  sqlite-reader help              Print this help
`

// errUsage marks an error in the command-line arguments.
var errUsage = errors.New("run \"sqlite-reader help\" for usage")

func main() {
	err := run(os.Args[1:], os.Stdout)
	if err == nil {
		return
	}
	fmt.Fprintln(os.Stderr, "sqlite-reader:", err)
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	os.Exit(1)
}

// run runs the command in args and writes its result to output.
func run(args []string, output io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("missing command: %w", errUsage)
	}
	command, args := args[0], args[1:]
	switch command {
	case "help", "-h", "-help", "--help":
		_, err := io.WriteString(output, usage)
		return err
	case "tables":
		if err := checkArgCount(command, args, 1); err != nil {
			return err
		}
		return readDatabase(args[0], output, printTables)
	case "schema":
		if err := checkArgCount(command, args, 1); err != nil {
			return err
		}
		return readDatabase(args[0], output, printSchema)
	case "query":
		if err := checkArgCount(command, args, 2); err != nil {
			return err
		}
		return readDatabase(args[0], output, func(file *dbfile.File, output io.Writer) error {
			return printQuery(file, args[1], output)
		})
	default:
		return fmt.Errorf("unknown command %q: %w", command, errUsage)
	}
}

func checkArgCount(command string, args []string, want int) error {
	if len(args) != want {
		return fmt.Errorf("%s needs %d argument(s), got %d: %w", command, want, len(args), errUsage)
	}
	return nil
}

// readDatabase opens the database file at path and calls printResult with it.
func readDatabase(path string, output io.Writer, printResult func(*dbfile.File, io.Writer) error) (err error) {
	file, err := dbfile.Open(path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	buffered := bufio.NewWriter(output)
	err = printResult(file, buffered)
	// After a failed write, Flush returns the same error again.
	if flushErr := buffered.Flush(); err == nil {
		err = flushErr
	}
	return err
}

// printTables prints the name of each table in alphabetical order.
func printTables(file *dbfile.File, output io.Writer) error {
	objects, err := file.ReadObjects()
	if err != nil {
		return err
	}
	var names []string
	for _, object := range objects {
		if object.Type == dbfile.TableObject && !isInternal(object) {
			names = append(names, object.Name)
		}
	}
	slices.Sort(names)
	for _, name := range names {
		if _, err := fmt.Fprintln(output, name); err != nil {
			return err
		}
	}
	return nil
}

// printSchema prints the statement that creates each object, in the order that the file stores them.
func printSchema(file *dbfile.File, output io.Writer) error {
	objects, err := file.ReadObjects()
	if err != nil {
		return err
	}
	for _, object := range objects {
		if isInternal(object) {
			continue
		}
		if _, err := fmt.Fprintln(output, sql.Terminate(object.SQL)); err != nil {
			return err
		}
	}
	return nil
}

// printQuery prints each row of a query's result on a line, with a vertical bar between values.
func printQuery(file *dbfile.File, statement string, output io.Writer) error {
	rows, err := query.Run(file, statement)
	if err != nil {
		return err
	}
	for row, err := range rows {
		if err != nil {
			return err
		}
		texts := make([]string, len(row))
		for i, value := range row {
			texts[i] = query.Text(value)
		}
		if _, err := fmt.Fprintln(output, strings.Join(texts, "|")); err != nil {
			return err
		}
	}
	return nil
}

// isInternal reports whether SQLite created an object for its own use. SQLite reserves this prefix.
func isInternal(object dbfile.Object) bool {
	return strings.HasPrefix(object.Name, "sqlite_")
}
