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
│   └── gabedb/            the gabedb binary: init, repl, serve (stubs for now)
├── docs/
│   ├── ARCHITECTURE.md    this file
│   ├── REQUIREMENTS.md    scope, requirements and milestones
│   └── format.md          on-disk format, byte by byte
├── internal/
│   └── storage/
│       ├── page/          slotted page; reading and writing page N of a file
│       └── vfs/           file layer: FS and File interfaces, on-disk and in-memory implementations
├── .gitignore
├── go.mod                 Go module github.com/stray4x/gabe-owners-db
├── Makefile               build, run, test, fmt, vet, check (same as CI), clean
└── README.md              project overview
```
