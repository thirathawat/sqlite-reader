package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/thirathawat/sqlite-reader/internal/sqlitetest"
)

// TestMain runs the command itself if a test starts this program again to check the exit status.
func TestMain(m *testing.M) {
	if os.Getenv(runCommandVariable) != "" {
		main()
		return
	}
	os.Exit(m.Run())
}

const runCommandVariable = "SQLITE_READER_TEST_RUN_COMMAND"

func TestExitStatus(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a);")
	tests := map[string]struct {
		args []string
		want int
	}{
		"success":           {args: []string{"tables", path}, want: 0},
		"unreadable file":   {args: []string{"tables", path + ".missing"}, want: 1},
		"invalid arguments": {args: []string{"tables"}, want: 2},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], tt.args...)
			cmd.Env = append(os.Environ(), runCommandVariable+"=1")
			output, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if err != nil && !errors.As(err, &exitErr) {
				t.Fatal(err)
			}
			if got := cmd.ProcessState.ExitCode(); got != tt.want {
				t.Errorf("sqlite-reader %q exited with status %d, want %d; it printed %s", tt.args, got, tt.want, output)
			}
		})
	}
}

// failingWriter fails every write.
type failingWriter struct{}

var errWrite = errors.New("disk full")

func (failingWriter) Write([]byte) (int, error) {
	return 0, errWrite
}

func TestRunReportsWriteErrorOnce(t *testing.T) {
	tests := map[string]string{
		"output that fits in a buffer":        "x",
		"output that is larger than a buffer": strings.Repeat("x", 100_000),
	}
	for name, text := range tests {
		t.Run(name, func(t *testing.T) {
			path := sqlitetest.Create(t, "CREATE TABLE t (a DEFAULT '"+text+"');")
			err := run([]string{"schema", path}, failingWriter{})
			if !errors.Is(err, errWrite) || strings.Count(err.Error(), errWrite.Error()) != 1 {
				t.Errorf("run(schema) error = %v, want %v once", err, errWrite)
			}
		})
	}
}

func TestRunTables(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE pears (id INTEGER PRIMARY KEY AUTOINCREMENT);
		CREATE TABLE "crab apples" (a UNIQUE);
		CREATE INDEX pears_id ON pears (id);
		CREATE VIEW fruit AS SELECT id FROM pears;`)
	var output strings.Builder
	if err := run([]string{"tables", path}, &output); err != nil {
		t.Fatalf("run(tables) error = %v", err)
	}
	if want := "crab apples\npears\n"; output.String() != want {
		t.Errorf("run(tables) printed %q, want %q", output.String(), want)
	}
}

func TestRunSchema(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE pears (id INTEGER PRIMARY KEY AUTOINCREMENT, a UNIQUE);
		CREATE INDEX pears_a ON pears (a);
		CREATE VIEW fruit AS SELECT id FROM pears;
		CREATE TRIGGER pears_added AFTER INSERT ON pears BEGIN SELECT 1; END;
		CREATE VIEW noted AS SELECT 1 -- a note
		;`)
	var output strings.Builder
	if err := run([]string{"schema", path}, &output); err != nil {
		t.Fatalf("run(schema) error = %v", err)
	}
	want := `CREATE TABLE pears (id INTEGER PRIMARY KEY AUTOINCREMENT, a UNIQUE);
CREATE INDEX pears_a ON pears (a);
CREATE VIEW fruit AS SELECT id FROM pears;
CREATE TRIGGER pears_added AFTER INSERT ON pears BEGIN SELECT 1; END;
CREATE VIEW noted AS SELECT 1 -- a note
;
`
	if output.String() != want {
		t.Errorf("run(schema) printed\n%s\nwant\n%s", output.String(), want)
	}
}

func TestRunQuery(t *testing.T) {
	path := sqlitetest.Create(t, `
		CREATE TABLE pears (id INTEGER PRIMARY KEY, name TEXT, weight REAL, note);
		INSERT INTO pears VALUES (1, 'Conference', 170, NULL), (2, 'Nashi', 210.5, 'crisp');`)
	var output strings.Builder
	if err := run([]string{"query", path, "SELECT * FROM pears"}, &output); err != nil {
		t.Fatalf("run(query) error = %v", err)
	}
	if want := "1|Conference|170.0|\n2|Nashi|210.5|crisp\n"; output.String() != want {
		t.Errorf("run(query) printed %q, want %q", output.String(), want)
	}
}

func TestRunQueryReportsInvalidStatement(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a);")
	err := run([]string{"query", path, "DROP TABLE t"}, &strings.Builder{})
	if err == nil || errors.Is(err, errUsage) {
		t.Errorf("run(query) error = %v, want an error about the statement", err)
	}
}

func TestRunPrintsHelp(t *testing.T) {
	for _, arg := range []string{"help", "-h", "-help", "--help"} {
		var output strings.Builder
		if err := run([]string{arg}, &output); err != nil {
			t.Errorf("run(%s) error = %v", arg, err)
		}
		for _, command := range []string{"tables FILE", "schema FILE", "query FILE SQL", "help"} {
			if !strings.Contains(output.String(), "sqlite-reader "+command) {
				t.Errorf("run(%s) printed %q, want a line for %q", arg, output.String(), command)
			}
		}
	}
}

func TestRunRejectsInvalidArguments(t *testing.T) {
	path := sqlitetest.Create(t, "CREATE TABLE t (a);")
	tests := map[string][]string{
		"no command":      {},
		"unknown command": {"dump", path},
		"no file":         {"tables"},
		"extra argument":  {"schema", path, "t"},
		"no statement":    {"query", path},
		"split statement": {"query", path, "SELECT", "*"},
	}
	for name, args := range tests {
		t.Run(name, func(t *testing.T) {
			var output strings.Builder
			if err := run(args, &output); !errors.Is(err, errUsage) {
				t.Errorf("run(%q) error = %v, want a usage error", args, err)
			}
			if output.Len() > 0 {
				t.Errorf("run(%q) printed %q, want nothing", args, output.String())
			}
		})
	}
}

func TestRunReportsUnreadableFile(t *testing.T) {
	err := run([]string{"tables", filepath.Join(t.TempDir(), "missing.db")}, &strings.Builder{})
	if err == nil || errors.Is(err, errUsage) {
		t.Errorf("run(tables) error = %v, want an error about the file", err)
	}
}
