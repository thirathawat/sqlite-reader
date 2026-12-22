// Package sqlitetest builds test databases and reads expected results with the sqlite3 command.
package sqlitetest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Create runs a script in a new database and returns the path of its file.
func Create(t *testing.T, script string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	// Builds of sqlite3 have different defaults. Some refuse to change the schema table, and some add pages for auto-vacuum.
	Run(t, path, ".dbconfig defensive off\nPRAGMA auto_vacuum = none;\n"+script)
	return path
}

// Run runs a script in the database at path and returns what sqlite3 prints.
func Run(t *testing.T, path, script string) string {
	t.Helper()
	cmd := exec.Command("sqlite3", "-batch", "-bail", "-init", os.DevNull, path)
	cmd.Stdin = strings.NewReader(script)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err != nil {
		t.Fatalf("run sqlite3 (install it to run the tests): %v\n%s", err, stderr.String())
	}
	return string(output)
}
