# Gabe Owners DB (GO DB)

A small relational database written from scratch in Go, modelled on PostgreSQL, to learn how databases work inside.

Milestone M1 is done: tables stored in pages on disk, `CREATE`/`DROP`/`ALTER TABLE`, `INSERT`, `SELECT` with `WHERE`,
`IN`, `LIKE` and `EXPLAIN`, and an interactive shell. Query results are checked against PostgreSQL 18.6.
Scope and milestones: [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md).

## Quick start

Needs Go 1.26+ on Linux.

```sh
make build
./bin/gabedb init mydb
./bin/gabedb repl mydb
```

```
gabedb=> create table users (id int not null, name text, score float);
CREATE TABLE
gabedb=> insert into users values (1, 'Ann', 9.5), (2, 'Bob', null);
INSERT 0 2
gabedb=> select name from users where score > 5;
 name
------
 Ann
(1 row)

gabedb=> \d users
            Table "users"
 Column | Type  | Nullable | Default
--------+-------+----------+---------
 id     | INT   | not null |
 name   | TEXT  |          |
 score  | FLOAT |          |
(3 rows)

gabedb=> \q
```

Type `\?` in the shell for its commands. The shell has no line editing; for arrow keys and history run it as
`rlwrap ./bin/gabedb repl mydb`.

## Development

| Command | What it does |
|---|---|
| `make check` | The same checks as CI: `gofmt`, `go vet`, all tests with the race detector. |
| `make test-long` | All tests without `-short`, then every fuzz target for 30 s. Run by hand. |
| `make update-golden` | Regenerates the expected results in `tests/sql` from PostgreSQL in Docker. Run by hand. |

How the code is organised: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md). The on-disk format, byte by byte:
[docs/format.md](docs/format.md).
