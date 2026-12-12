# Architecture

The layers of the database, how its packages depend on each other, and the
structure of the repository. The layer diagram is the target design; the
package dependencies and the repository tree describe only what exists and are
updated together with the code.

## Layers

The target design. Each layer uses only the layers below it.

```
┌──────────────────────────────────────────────────────┐
│  REPL / server (wire protocol, users)                │
├──────────────────────────────────────────────────────┤
│  parser → analyzer → planner → executor              │
├──────────────────────────┬───────────────────────────┤
│  heap, B+ tree           │  transactions (MVCC,      │
│  (access methods)        │  locks)                   │
├──────────────────────────┴───────────────────────────┤
│  buffer pool                       WAL               │
├──────────────────────────────────────────────────────┤
│  files                                               │
└──────────────────────────────────────────────────────┘
```

## Repository

```
gabe-owners-db/
├── .github/
│   └── workflows/
│       └── ci.yml         CI: gofmt, go vet, go test -race
├── cmd/
│   └── gabedb/            the gabedb binary: init, repl; serve is a stub for now
├── docs/
│   ├── ARCHITECTURE.md    this file
│   ├── REQUIREMENTS.md    scope, requirements and milestones
│   └── format.md          on-disk format, byte by byte
├── internal/
│   ├── catalog/           control file, catalog tables, creating, finding, dropping and altering tables, init
│   ├── engine/            runs SQL text: parse, analyze, plan, execute; results with command tags
│   ├── query/
│   │   ├── analyzer/      checks a parsed statement against the catalog, resolves names and types; prints expressions back as SQL
│   │   ├── executor/      Volcano operators (SeqScan, Filter, Project), expression evaluation, EXPLAIN output
│   │   ├── parser/        SQL text to AST: lexer and recursive-descent parser
│   │   └── planner/       analyzed query to a tree of operators
│   ├── repl/              interactive shell: splits input at ";", prints results and errors like psql; \dt, \d, \?
│   ├── sqlerr/            error type with a PostgreSQL SQLSTATE code, shared by the SQL layers
│   ├── storage/
│   │   ├── heap/          table file: insert returns a TID, get and delete by TID, scan in TID order
│   │   ├── page/          slotted page; TID; reading and writing page N of a file
│   │   ├── tuple/         row format: encoding values to bytes and decoding them with a schema
│   │   └── vfs/           file layer: FS and File interfaces, file locks, on-disk and in-memory implementations
│   └── types/             column types and values: INT, FLOAT, TEXT, BOOL, NULL; comparison; text form; parsing and casts
├── tests/
│   ├── acceptance/        milestone criteria end to end, with the real binary in separate processes
│   └── sql/               differential tests: SQL scenarios in testdata/*.sql, PostgreSQL's results in *.golden
├── .gitignore
├── go.mod                 Go module github.com/stray4x/gabe-owners-db; pgx is used only by tests
├── go.sum
├── Makefile               build, run, test, fmt, vet, check (same as CI), test-long, update-golden, clean
└── README.md              project overview
```

## Package dependencies

Who imports whom inside the module, as `go list` reports it.

The diagram keeps only the edges that are not implied by others: an arrow
`A → B` means A imports B, and A may also import anything below B. Read it
top-down as the path of a query: the binary starts the shell, the shell calls
the engine, and so on down to the files.

```mermaid
graph TD
    gabedb["cmd/gabedb"] --> repl
    repl --> engine
    engine --> planner["query/planner"]
    planner --> executor["query/executor"]
    executor --> analyzer["query/analyzer"]
    analyzer --> catalog
    analyzer --> parser["query/parser"]
    parser --> sqlerr
    catalog --> heap["storage/heap"]
    catalog --> tuple["storage/tuple"]
    heap --> page["storage/page"]
    page --> vfs["storage/vfs"]
    tuple --> types
    sqlerr --> types
```
