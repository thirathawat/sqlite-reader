# SQLite reader

[![CI][ci-badge]][ci]
[![License: MIT][license-badge]](LICENSE)

`sqlite-reader` is a command-line tool that lists the tables in a
[SQLite](https://www.sqlite.org/) database file, prints its schema, and runs
`SELECT` statements on it. The tool opens the file for reading only, so it never
changes your data. It's written in Go, parses the
[SQLite file format][file-format] itself, and uses only the standard library.

## Before you begin

Install the following tools:

*   [Go](https://go.dev/doc/install) 1.27.5 or later.
*   The [`sqlite3` command-line shell][sqlite3], to create the database in the
    example. The tool itself doesn't need it.

## Get started

To install the tool and query an example database, do the following:

1.  Install the command:

    ```sh
    go install github.com/thirathawat/sqlite-reader@latest
    ```

    Go installs it in `$(go env GOPATH)/bin` unless you set `GOBIN`. Make sure
    that the directory is in your `PATH`.

1.  Create a database with a table of books:

    ```sh
    sqlite3 library.db "
      CREATE TABLE books (
        id INTEGER PRIMARY KEY, title TEXT, author TEXT, year INTEGER);
      CREATE INDEX books_author ON books (author);
      INSERT INTO books VALUES
        (1, 'Frankenstein', 'Mary Shelley', 1818),
        (2, 'The Last Man', 'Mary Shelley', 1826),
        (3, 'Emma', 'Jane Austen', 1815);"
    ```

1.  Find the books by one author:

    ```sh
    sqlite-reader query library.db \
      "SELECT title, year FROM books WHERE author = 'Mary Shelley'"
    ```

    The output is the following:

    ```none
    Frankenstein|1818
    The Last Man|1826
    ```

## Commands

The following table describes the commands. Replace `FILE` with the path of a
database file, and `SQL` with a `SELECT` statement:

| Command | Arguments | Output |
| --- | --- | --- |
| `tables` | `FILE` | The name of each table, sorted by byte value, so `B` comes before `a` |
| `schema` | `FILE` | The SQL statements that create the tables, indexes, views, and triggers |
| `query` | `FILE SQL` | The result of a `SELECT` statement |
| `help` | None | A summary of the commands |

The `tables` and `schema` commands leave out the objects whose names start with
`sqlite_`, which SQLite reserves for itself. They include the tables in which a
virtual table, such as an FTS5 table, stores its data.

If a command fails, the tool prints the reason to standard error. The exit
status is `2` if the command is missing or unknown, or has the wrong number of
arguments. It's `1` for any other error, such as an unsupported statement.

## Write a query

The `query` command accepts one statement on one table, in the following form:

```none
SELECT {* | COUNT(*) | COLUMN, ...} FROM TABLE
    [WHERE CONDITION [AND CONDITION ...]]
    [LIMIT COUNT]
```

Replace the following:

*   `COLUMN`: the name of a column, or `rowid` for the row ID.
*   `TABLE`: the name of a table.
*   `CONDITION`: a comparison between a column and a value, such as
    `year >= 1820`, or a check for `NULL`, such as `year IS NOT NULL`. A
    comparison uses `=`, `!=`, `<`, `<=`, `>`, or `>=`.
*   `COUNT`: the largest number of rows to return.

Put text values in single quotes. If a name has spaces or other special
characters, or is a reserved word such as `order`, put the name in double
quotes. If the shell argument is also in double quotes, escape the quotes of the
name, as in `\"book title\"`.

Comparisons follow SQLite's rules for [type affinity][affinity] and the built-in
[collations][collations] `BINARY`, `NOCASE`, and `RTRIM`.

The tool returns rows in the order of their row IDs. SQLite can choose another
order, so a query with `LIMIT` can return other rows than `sqlite3` returns.

### Find rows faster

By default, the tool reads the whole table to find the rows. It reads only the
matching rows if the query has an `=` condition on one of the following:

*   The row ID, or the `INTEGER PRIMARY KEY` column that stands for it.
*   A column with an index that you created on that column alone. The index
    can't be descending or partial, or have a collation of its own.

The tool doesn't use the indexes that SQLite creates for `UNIQUE` and
`PRIMARY KEY` constraints.

### Read the output

The `query` command prints each row on a line, with a vertical bar (`|`) between
values. It doesn't escape values, so a value that has a vertical bar or a line
break looks like more than one value or row. The following table shows how it
prints each type of value:

| Type | Output | Example |
| --- | --- | --- |
| `NULL` | Nothing | |
| Integer | Decimal digits | `1818` |
| Real | The fewest digits that identify the number, with a decimal point. Infinity is `Inf` or `-Inf` | `170.0` |
| Text | The text, unchanged | `Emma` |
| Blob | The bytes, unchanged | |

## Limitations

The tool doesn't support the following, and reports an error instead of
returning a result that might be wrong:

*   Databases with changes that are only in a separate [write-ahead log][wal],
    or with an unfinished change in a rollback journal. To apply or undo those
    changes, close the programs that use the database. If the error persists,
    open the database with `sqlite3` and run
    `PRAGMA wal_checkpoint(TRUNCATE);`.
*   Databases that store text as UTF-16.
*   Queries on views, virtual tables, `WITHOUT ROWID` tables, and tables with
    generated columns.
*   Comparisons between a text column and a floating-point number, because
    versions of SQLite convert the number to text in different ways. Write the
    number as text instead, such as `price = '5.5'`.
*   Rows that are older than a column whose default isn't a literal, such as a
    column that `ALTER TABLE` added with `DEFAULT (-(5))`.
*   Other SQL features, such as `ORDER BY`, `OR`, `JOIN`, and functions other
    than `COUNT(*)`.

The tool doesn't lock the file. If another program changes the database while a
command runs, the result can be wrong. To query a database that's in use, copy
it, and then query the copy. The following command makes a copy:

```sh
sqlite3 FILE ".backup COPY_FILE"
```

Replace the following:

*   `FILE`: the path of the database.
*   `COPY_FILE`: a path for the copy.

## Contribute

To report a bug or suggest a change, [open an issue][issues]. To work on the
code, see [Contribute to SQLite reader](CONTRIBUTING.md). To report a
vulnerability, follow the [security policy](SECURITY.md).

SQLite reader is an independent project. It isn't affiliated with the SQLite
project.

## License

This project is available under the [MIT License](LICENSE).

[affinity]: https://www.sqlite.org/datatype3.html#type_conversions_prior_to_comparison
[ci]: https://github.com/thirathawat/sqlite-reader/actions/workflows/ci.yml
[ci-badge]: https://github.com/thirathawat/sqlite-reader/actions/workflows/ci.yml/badge.svg?branch=main
[collations]: https://www.sqlite.org/datatype3.html#collating_sequences
[file-format]: https://www.sqlite.org/fileformat.html
[issues]: https://github.com/thirathawat/sqlite-reader/issues
[license-badge]: https://img.shields.io/badge/license-MIT-blue.svg
[sqlite3]: https://www.sqlite.org/cli.html
[wal]: https://www.sqlite.org/wal.html
