# Contribute to SQLite reader

Bug reports, suggestions, and pull requests are welcome. Before you start a
large change, [open an issue][issues] to discuss it.

## Set up the project

1.  Install the following tools:

    *   [Go](https://go.dev/doc/install), at the version in [`go.mod`](go.mod)
        or later.
    *   [golangci-lint][golangci-lint], at the version in
        [`ci.yml`](.github/workflows/ci.yml).
    *   The [`sqlite3` command-line shell][sqlite3]. The tests use it to create
        databases and to compare results.
    *   `make`. On Linux, also install a C compiler, which the race detector in
        `make test` needs.

1.  Clone the repository:

    ```sh
    git clone https://github.com/thirathawat/sqlite-reader.git
    cd sqlite-reader
    ```

## Code layout

The following table describes the packages:

| Package | Responsibility |
| --- | --- |
| `main` | Reads arguments and prints results |
| `internal/dbfile` | Reads pages, b-trees, and records, as the [SQLite file format][file-format] defines them |
| `internal/sql` | Parses `SELECT`, `CREATE TABLE`, and `CREATE INDEX` statements |
| `internal/query` | Finds, compares, and converts the values that a query returns |
| `internal/sqlitetest` | Runs `sqlite3` for the tests |

The `dbfile` and `sql` packages don't depend on each other. The `query` package
connects them.

## Make a change

1.  Add a test that fails without your change. If `sqlite3` can answer the same
    query, compare the results.
1.  Make the change. Use only the standard library.
1.  If the behavior or a command changes, update the [README](README.md).
1.  Run the same checks as CI:

    ```sh
    make test
    make lint
    make vuln
    ```

1.  Open a pull request that explains what changes and why.

[file-format]: https://www.sqlite.org/fileformat.html
[golangci-lint]: https://golangci-lint.run/docs/welcome/install/
[issues]: https://github.com/thirathawat/sqlite-reader/issues
[sqlite3]: https://www.sqlite.org/download.html
