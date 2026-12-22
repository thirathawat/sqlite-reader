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
)

const usage = `Read a SQLite database file without changing it.

Usage:
  sqlite-reader tables FILE     Print the names of the tables
  sqlite-reader schema FILE     Print the SQL statements that create the schema
  sqlite-reader help            Print this help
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
		return readDatabase(command, args, output, printTables)
	case "schema":
		return readDatabase(command, args, output, printSchema)
	default:
		return fmt.Errorf("unknown command %q: %w", command, errUsage)
	}
}

// readDatabase opens the file in args for a command that takes no other argument, and calls printResult.
func readDatabase(command string, args []string, output io.Writer, printResult func(*dbfile.File, io.Writer) error) (err error) {
	if len(args) != 1 {
		return fmt.Errorf("%s takes 1 argument, got %d: %w", command, len(args), errUsage)
	}
	file, err := dbfile.Open(args[0])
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
		if _, err := fmt.Fprintln(output, terminateStatement(object.SQL)); err != nil {
			return err
		}
	}
	return nil
}

// terminateStatement ends a statement with a semicolon, on its own line if the last line might have a comment.
func terminateStatement(statement string) string {
	lastLine := statement[strings.LastIndex(statement, "\n")+1:]
	if strings.Contains(lastLine, "--") {
		return statement + "\n;"
	}
	return statement + ";"
}

// isInternal reports whether SQLite created an object for its own use. SQLite reserves this prefix.
func isInternal(object dbfile.Object) bool {
	return strings.HasPrefix(object.Name, "sqlite_")
}
