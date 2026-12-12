# Architecture

The layers of the database and the structure of the repository. The layer
diagram is the target design; the repository tree lists only what exists and
is updated together with the code.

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
│   ├── catalog/           control file, catalog tables, creating and finding tables, init
│   ├── engine/            runs SQL text: parse, analyze, plan, execute; results with command tags
│   ├── query/
│   │   ├── analyzer/      checks a parsed statement against the catalog, resolves names and types; prints expressions back as SQL
│   │   ├── executor/      Volcano operators (SeqScan, Filter, Project), expression evaluation, EXPLAIN output
│   │   ├── parser/        SQL text to AST: lexer and recursive-descent parser
│   │   └── planner/       analyzed query to a tree of operators
│   ├── repl/              interactive shell: splits input at ";", prints results and errors like psql
│   ├── sqlerr/            error type with a PostgreSQL SQLSTATE code, shared by the SQL layers
│   ├── storage/
│   │   ├── heap/          table file: insert returns a TID, get by TID, scan in TID order
│   │   ├── page/          slotted page; TID; reading and writing page N of a file
│   │   ├── tuple/         row format: encoding values to bytes and decoding them with a schema
│   │   └── vfs/           file layer: FS and File interfaces, file locks, on-disk and in-memory implementations
│   └── types/             column types and values: INT, FLOAT, TEXT, BOOL, NULL; comparison; text form
├── .gitignore
├── go.mod                 Go module github.com/stray4x/gabe-owners-db
├── Makefile               build, run, test, fmt, vet, check (same as CI), clean
└── README.md              project overview
```
