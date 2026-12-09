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
├── docs/
│   ├── ARCHITECTURE.md    this file
│   └── REQUIREMENTS.md    scope, requirements and milestones
└── README.md              project overview
```
