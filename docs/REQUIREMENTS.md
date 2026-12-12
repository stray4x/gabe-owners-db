# Requirements

What gabe-owners-db must be able to do. This is the scope document: every
feature below is either in a milestone or explicitly out of scope.

## Goal

A small, working, single-node relational database written in Go, modelled on
PostgreSQL's architecture. The point is to understand how every layer of a
DBMS works — from the wire protocol down to pages on disk — by building a
simplified version of each one.

Secondary goal: re-implement selected layers in Rust later and benchmark both
implementations on the same workload. This is why the on-disk format and the
layer interfaces must be specified independently of the Go code.

## Guiding principles

- **Working end to end first, deep later.** Every milestone ends with a
  database you can start, query and restart.
- **PostgreSQL as the reference.** Heap + secondary indexes pointing at TIDs,
  8 KB slotted pages, WAL, MVCC with `xmin`/`xmax`. Where we simplify, we say
  so.
- **Observable.** `EXPLAIN` from the first milestone; internal counters
  (buffer hits/misses, pages read/written) from the second.
- **Verifiable against PostgreSQL.** Query results are compared with a real
  PostgreSQL running the same statements.

## Functional requirements

### 1. Data model

| ID | Requirement |
|---|---|
| DM-1 | Tables with named, typed columns. |
| DM-2 | Types: `INT` (64-bit signed), `FLOAT` (64-bit IEEE 754, PostgreSQL's `double precision`), `TEXT` (UTF-8), `BOOL`. Literals with a decimal point are `FLOAT`; mixing `INT` and `FLOAT` in arithmetic gives `FLOAT`; `INT / INT` stays integer division, as in PostgreSQL. `NaN` sorts above every other value, including in indexes, as in PostgreSQL. |
| DM-3 | `NULL` for every type, with SQL three-valued logic in expressions. |
| DM-4 | Constraints: `NOT NULL`; `UNIQUE` and `PRIMARY KEY`, each over one or more columns. `UNIQUE` and `PRIMARY KEY` are enforced through a unique B+ tree index, as in PostgreSQL; rows stay in the heap in insertion order, not ordered by the key. |
| DM-5 | A row must fit in one page (no TOAST). Inserting a larger row is an error. TOAST may be added later as a separate milestone. |
| DM-6 | Every stored row has a header with the number of columns it holds and a null bitmap (one bit per column); values of `NULL` columns are not stored. A column added later reads as its stored default (or `NULL`) in rows written before it existed; a dropped column is marked as dropped in the catalog and skipped when reading. |

### 2. SQL

| ID | Statement / feature |
|---|---|
| SQL-1 | `CREATE TABLE` (columns may have `NOT NULL` and a constant `DEFAULT`), `DROP TABLE [IF EXISTS]`; the catalog tables cannot be dropped or altered |
| SQL-2 | `CREATE [UNIQUE] INDEX ... ON t (col [, col ...])`, `DROP INDEX` — composite indexes included |
| SQL-3 | `INSERT INTO t [(cols)] VALUES (...), (...)` |
| SQL-4 | `SELECT` with column list or `*`, column aliases; `SELECT DISTINCT` (implemented as grouping by all output columns) |
| SQL-5 | `WHERE` with `=`, `<>`, `<`, `<=`, `>`, `>=`, `AND`, `OR`, `NOT`, `IS [NOT] NULL`, `IN (value list)`, `LIKE` (with `%` and `_`), arithmetic on `INT`. A `LIKE 'prefix%'` predicate can use a B+ tree index as a range scan. |
| SQL-6 | `ORDER BY` (multiple keys, `ASC`/`DESC`), `LIMIT`, `OFFSET` |
| SQL-7 | `INNER JOIN ... ON` and `LEFT JOIN ... ON` over two or more tables |
| SQL-8 | `GROUP BY` with `COUNT`, `SUM`, `MIN`, `MAX`, `AVG` (returns `FLOAT`; PostgreSQL returns `NUMERIC` for integers); `HAVING` |
| SQL-9 | `UPDATE ... SET ... WHERE`, `DELETE FROM ... WHERE` |
| SQL-10 | `BEGIN`, `COMMIT`, `ROLLBACK` |
| SQL-11 | `EXPLAIN` and `EXPLAIN ANALYZE` |
| SQL-12 | Maintenance: `VACUUM [t]`, `ANALYZE [t]`, `CHECKPOINT` |
| SQL-13 | Errors are reported with a message and a PostgreSQL-compatible SQLSTATE code. A failed statement never leaves partial changes: before M4 this is best effort (constraints and row size are checked before writing); from M4 every statement runs in a transaction and is rolled back on error. |
| SQL-14 | `ALTER TABLE`: `ADD COLUMN [DEFAULT ...]`, `DROP COLUMN`, `RENAME COLUMN` change only the catalog (no table rewrite); `DROP COLUMN` also drops indexes on that column. `ALTER COLUMN ... TYPE` rewrites every row and rebuilds the table's indexes. Once there are concurrent connections, schema changes take an exclusive lock on the table. |

### 3. Query processing

| ID | Requirement |
|---|---|
| QP-1 | Parser produces an AST; analyzer resolves names and types through the catalog. |
| QP-2 | Executor uses the iterator (Volcano) model: every operator implements `Open/Next/Close`. |
| QP-3 | Operators: SeqScan, IndexScan, Filter, Project, NestedLoopJoin, HashJoin, Sort, HashAggregate, Limit. |
| QP-4 | Blocking operators respect a per-operator memory limit (`work_mem`). Sort spills to disk as an external merge sort; HashJoin spills by partitioning both inputs on the join key. HashAggregate returns an error when it exceeds the limit. Operators are first built in memory only; spilling is added within the same milestone. |
| QP-5 | Planner, stage 1: rule-based (use an index when `WHERE` matches its leading columns). |
| QP-6 | Planner, stage 2: cost-based, using statistics from `ANALYZE` (row count, number of distinct values, most common values with their frequencies, histogram) to choose access paths, join order and join algorithm. Join order is chosen by dynamic programming over all orders for a small number of tables. |

### 4. Storage and indexes

| ID | Requirement |
|---|---|
| ST-1 | One data directory per database; one file per table and per index. |
| ST-2 | 8 KB slotted pages, layout modelled on PostgreSQL's `bufpage.h`. |
| ST-3 | Table storage is an unordered heap; rows are addressed by TID (page number, slot number). |
| ST-4 | Indexes are B+ trees mapping key → TID, built on the same slotted pages as the heap, with leaves linked left to right. Supports equality, range and leftmost-prefix lookups on composite keys; inserts split full pages up to the root; deletes remove the entry without merging pages (empty pages are reclaimed by `VACUUM`). In a non-unique index the pair (key, TID) is treated as the key, so every entry is unique. Concurrent access to the tree arrives in M6. |
| ST-5 | Until M4, inserts go into the last page of the heap, and a new page is added when the row does not fit; space freed by deletes is not reused. From M4, a free space map tracks free space per page, so space freed by `VACUUM` is reused by later inserts. |
| ST-6 | Buffer pool with a fixed number of frames, pin/unpin, dirty tracking and clock-sweep eviction. |
| ST-7 | The system catalog is stored in ordinary heap tables: tables, columns (including a dropped flag), indexes, and from M7 statistics. The schemas of the catalog tables are hard-coded and they live in files with fixed numbers, which is how the database bootstraps. A small control file holds the next free relation number (and from M5 the last checkpoint position). Catalog tables can be read with an ordinary `SELECT`. |
| ST-8 | The on-disk format is documented in `docs/format.md` precisely enough to write a compatible reader in another language. The document grows with the code: each milestone adds the formats it introduces (page, row, index node, WAL record, control file). |

### 5. Transactions and concurrency

| ID | Requirement |
|---|---|
| TX-1 | ACID transactions; a statement outside `BEGIN` runs as its own transaction (autocommit). If a statement fails inside `BEGIN`, the transaction enters the aborted state and every following command is rejected until `ROLLBACK`, as in PostgreSQL. |
| TX-2 | MVCC: transaction IDs are 32-bit, as in PostgreSQL, and the counter lives in the control file. Each row version carries `xmin`/`xmax`; `DELETE` only sets `xmax`; `UPDATE` writes a new version and adds an entry for it to every index of the table (no HOT). A transaction status file stores 2 bits per transaction (in progress, committed, aborted); `ROLLBACK` only marks the transaction aborted there. A snapshot is taken at `BEGIN` and visibility is decided from `xmin`, `xmax`, the status file and the snapshot. |
| TX-3 | Isolation level: snapshot isolation (PostgreSQL's `REPEATABLE READ`); the snapshot is taken once per transaction. A row's `xmax` set by a running transaction acts as a row lock: a second writer waits for that transaction to finish, then proceeds if it aborted, or fails with SQLSTATE `40001` if it committed. After waiting longer than a timeout, a waiter builds the waits-for graph; if it finds a cycle, one transaction fails with `40P01` (deadlock detected). Write skew is possible, as in PostgreSQL at this level. |
| TX-4 | Readers never block writers and writers never block readers. |
| TX-5 | Multiple concurrent connections, one goroutine per connection. Shared in-memory structures are protected by latches: an `RWMutex` per buffer pool frame and a mutex on the page table; latches are always taken in a fixed order, so they cannot deadlock. The B+ tree uses optimistic latch crabbing (shared latches on the way down, exclusive on the leaf, restart with exclusive latches if a split is needed); no Lehman–Yao. A table lock manager has two modes: shared for ordinary statements, exclusive for `ALTER TABLE` and `DROP`. All tests run with `-race`, plus a multi-goroutine stress test that checks tree and index consistency. |
| TX-6 | `VACUUM [t]` removes row versions that no current snapshot can see: it collects their TIDs, deletes their index entries first, then frees and compacts their heap slots, updates the free space map, freezes old rows (TX-7), reclaims empty index pages and truncates empty pages at the end of the table file. From M6 it runs alongside other queries without blocking them, and an autovacuum goroutine starts it when a table's dead-row count passes a threshold. No `VACUUM FULL`. |
| TX-7 | Transaction ID wraparound is handled as in PostgreSQL: IDs are compared circularly; `VACUUM` marks old rows visible to every transaction as frozen; the catalog stores the oldest unfrozen ID of every table; the database warns, and then refuses new write transactions, when the counter comes close to that ID; the transaction status file is truncated below it. A setting sets the counter's starting value, so wraparound can be tested without billions of transactions. |

### 6. Durability and recovery

| ID | Requirement |
|---|---|
| DR-1 | Physical write-ahead log in fixed-size segment files. Every record carries its LSN (byte position in the log), transaction ID, type, relation, page number, payload and a checksum. Every page header stores the LSN of its last change; the buffer pool writes a dirty page only after the WAL is on disk up to that LSN. |
| DR-2 | `COMMIT` returns only after the WAL is `fsync`ed up to its commit record. A setting turns this off for benchmarks (like `synchronous_commit = off`): recent commits may then be lost on power failure, but the database stays consistent. |
| DR-3 | Crash recovery replays the WAL from the redo point of the last checkpoint. A record is applied only if the page's LSN is lower than the record's, so replay is idempotent and survives a crash during recovery. There is no undo phase: transactions without a commit record are marked aborted in the transaction status file, and MVCC makes their rows invisible (`VACUUM` removes them later). The status file itself is rebuilt from commit and abort records. |
| DR-4 | A checkpoint records the current LSN as its redo point, writes all dirty pages while other transactions keep running, then stores the redo point in the control file; WAL segments before it are deleted. Checkpoints run on `CHECKPOINT` and automatically when the WAL grows past a configured size. Spreading checkpoint writes over time is a later optimisation. |
| DR-5 | After a crash at any point, a restart yields exactly the committed transactions (with `fsync` on). |
| DR-6 | Torn pages: the first change to a page after a checkpoint writes a full image of the page to the WAL, and redo restores the page from that image before applying later records. Every page header carries a checksum, verified when the page is read. |

### 7. Interfaces

| ID | Requirement |
|---|---|
| IF-1 | One binary with subcommands: `gabedb init <dir>` creates a new database (catalog tables and control file, like `initdb`); `gabedb repl <dir>` opens the data directory in-process and runs an interactive shell; `gabedb serve <dir>` runs the server (from M6). The shell prints results as tables and supports `\dt` (list tables), `\d <table>` (columns and indexes) and `\q`. |
| IF-2 | PostgreSQL wire protocol v3, simple query flow only. The server answers an SSLRequest with "no"; values are sent in text format with the column type (`int8`, `float8`, `text`, `bool`) in the row description. Plain SQL works from `psql`, but its meta-commands (`\d` and others) do not, because they query PostgreSQL's `pg_catalog`. `pgx` works in simple protocol mode (`QueryExecModeSimpleProtocol`). |
| IF-3 | Configuration from a `key = value` file, overridden by command-line flags: data directory, port, buffer pool size, `work_mem`, `fsync` on/off, WAL size that triggers a checkpoint, deadlock timeout, autovacuum threshold, starting transaction ID (for wraparound tests). |

### 8. Users and privileges

| ID | Requirement |
|---|---|
| AU-1 | `CREATE USER name PASSWORD '...'`, `ALTER USER name PASSWORD '...'`, `DROP USER name` (fails while the user owns tables). Users and password hashes are stored in a catalog table; passwords are never stored in plain text. |
| AU-2 | The server authenticates every connection with SCRAM-SHA-256, so the password never travels over the network. |
| AU-3 | `gabedb init` creates a superuser with a password given at init time. The superuser bypasses all privilege checks. `gabedb repl` opens the files directly and runs as the superuser, as PostgreSQL's single-user mode does: whoever can read the files can read the data anyway. |
| AU-4 | Every table has an owner (its creator), who may do anything with it, including `ALTER`, `DROP` and granting privileges. `GRANT` and `REVOKE` give or take `SELECT`, `INSERT`, `UPDATE`, `DELETE` on a table to or from a user; privileges are stored in the catalog. |
| AU-5 | The analyzer checks privileges for every table a statement touches and fails with SQLSTATE `42501` (insufficient privilege). |

## Non-functional requirements

| ID | Requirement |
|---|---|
| NF-1 | Linux only (so `fsync` has one, known meaning), Go 1.26+. Database code uses the standard library only, except `jackc/pgproto3` for the wire protocol. Test code may also use `pgx`; it is imported only from `_test.go` files, so it never ends up in the `gabedb` binary. Docker is needed only to regenerate the expected results of differential tests (NF-4). |
| NF-2 | Every layer is its own Go package and imports only the layers below it (Go's ban on import cycles enforces this). Layers talk through narrow interfaces, so each can be tested alone and swapped for another implementation. Each interface is designed in the milestone that introduces the layer; the file layer is an interface from M1, so a fault-injecting implementation can replace it. For the Rust re-implementation the interface and `docs/format.md` act as the contract; the Rust code is a separate program, not linked through cgo. |
| NF-3 | Five kinds of tests. (1) Example tests, table-driven, from M1. (2) Model-based tests: random operations run against a layer and against a trivially correct model (e.g. a Go map) and compared after every step, with the random seed printed on failure — from M1 for the heap, from M2 for the B+ tree and the buffer pool. (3) Fuzzing with `go test -fuzz` of the parser and of decoding rows and WAL records: any input gives a result or an error, never a panic — from M1. (4) Crash tests, from M5 (below). (5) Every test runs with `-race` from M1; the stress test of TX-5 is added in M6. Crash tests of two kinds, each repeated hundreds of times with different crash points; the client records which commits were acknowledged, and after restart every acknowledged transaction must be fully present and every other one fully present or fully absent: killing the process with `kill -9` during writes, and a fault-injecting file layer (behind the same interface as the real one) that simulates power loss by dropping everything not `fsync`ed and tearing page writes. |
| NF-4 | Differential tests, from M1: SQL scenarios run against gabe-owners-db and are compared with expected results recorded from PostgreSQL (golden files kept in the repository). `go test -update` regenerates them from PostgreSQL in Docker, started with `--locale=C` so text sorts byte by byte, as ours does; the runner rewrites `INT` to `BIGINT` for PostgreSQL. Results without `ORDER BY` are sorted before comparing; values are compared in their text form, except values PostgreSQL returns as `numeric`, which are compared as numbers (so our `3.5` matches PostgreSQL's `3.5000000000000000` for `7 / 2.0`); the expected results come from PostgreSQL 18.6; errors are compared by SQLSTATE, not message. Until M6 scenarios call the database as a Go package, from M6 through the server. A random query generator is optional, for later. |
| NF-5 | Benchmarks on two levels: per-layer benchmarks with `testing.B` (from M2; these are compared with Rust in M8) and whole-database benchmarks through the server (from M6). A workload generator writes a file of operations from a seed, so Go and Rust run exactly the same operations; it controls key order (sequential or random), the operation mix (inserts, point lookups, ranges, updates) and the access distribution (uniform or Zipf). Metrics: throughput, latency p50/p99/p99.9, memory, bytes written to disk per operation. Modes: warm cache, cold cache, `fsync` on and off. Runs are warmed up and repeated, the median is reported together with machine, Go version and commit, and results are kept in `docs/benchmarks/`. |
| NF-6 | CI on GitHub Actions from M1, on every push and pull request: `gofmt` check, `go vet`, `go test -race` in short mode (fuzz tests on their saved inputs only, a few crash iterations). No long-running checks and no benchmarks in CI. Long checks (hundreds of crash iterations, extended fuzzing, regenerating golden files from PostgreSQL) are run only manually, locally, with one command; nothing runs them automatically. |

## Out of scope

Replication and distribution; roles, groups and privilege inheritance;
column-level privileges; TLS; per-host authentication rules (`pg_hba.conf`); multiple
databases or schemas; the extended query protocol (prepared statements);
`RIGHT` and `FULL` outer joins, subqueries, CTEs, window functions; views, triggers, stored
functions; foreign keys and `CHECK` constraints; TOAST; types beyond
`INT`/`FLOAT`/`TEXT`/`BOOL` (in particular `NUMERIC`); `SERIALIZABLE` isolation; `SAVEPOINT`; platforms other
than Linux.

Any of these may move into scope later, but only by editing this document.

## Known differences from PostgreSQL

Deliberate differences, kept so the type system stays small. Differential
tests (NF-4) must avoid or account for them.

- `INT`, and its synonyms `INTEGER` and `INT8`, is always 64-bit; in PostgreSQL
  `INTEGER` is 32-bit.
- A literal with a decimal point or an exponent is a `FLOAT` (`float8`); in
  PostgreSQL it is a `NUMERIC`. Consequences: `5.5 % 2` is an error (there is
  no `%` for `FLOAT`, PostgreSQL gives 1.5); `1.50` stored in a `TEXT` column
  becomes `'1.5'` (PostgreSQL keeps `'1.50'`); `7 / 2.0` prints `3.5`
  (PostgreSQL prints `3.5000000000000000`).
- An integer literal outside the 64-bit range is an error; in PostgreSQL it
  becomes a `NUMERIC`.
- `AVG` returns `FLOAT`; for integers PostgreSQL returns `NUMERIC` (SQL-8).
- Text is compared byte by byte, as PostgreSQL does only with `--locale=C`.
- `EXPLAIN` prints our own operators (`Project`, `Filter`, `SeqScan`), not PostgreSQL's plan nodes.

## Milestones

Each milestone ends with a demo that must pass before the next one starts.

| # | Milestone | Covers | Done when |
|---|---|---|---|
| M1 | End-to-end slice | DM-1..3, 4 (`NOT NULL`), 5, 6, SQL-1, 3, 4, 5 (no index), 11 (`EXPLAIN`), 14 (`ADD`/`DROP`/`RENAME COLUMN`), QP-1, 2, ST-1..3, 7, IF-1 | Create a table, insert rows, add a column, query with `WHERE`, restart the process, data is still there and old rows show the new column's default. |
| M2 | Buffer pool and indexes | DM-4 (`UNIQUE`, `PRIMARY KEY`), SQL-2, 14 (`ALTER COLUMN ... TYPE`), ST-4, 6, 8, QP-5, NF-5 (per-layer benchmarks) | `EXPLAIN` shows an IndexScan for an indexed lookup; buffer counters show cache hits; changing a column's type keeps its index usable. |
| M3 | Full executor | SQL-4 (`DISTINCT`), SQL-6..9, QP-3, 4 | Joins, aggregates and sorts larger than `work_mem` return the same results as PostgreSQL. |
| M4 | Transactions | SQL-10, 13, TX-1..4, 6, 7, SQL-12 (`VACUUM`), ST-5 (free space map) | In a test, two interleaved transactions see consistent snapshots; a write–write conflict aborts; `VACUUM` reclaims space; a test starting near the end of the ID range passes wraparound without losing rows. |
| M5 | WAL and recovery | DR-1..6, SQL-12 (`CHECKPOINT`) | Crash tests (`kill -9` and simulated power loss) pass repeatedly; uncommitted transactions are invisible after recovery. |
| M6 | Server and concurrency | IF-2, 3, TX-5, TX-6 (concurrent `VACUUM`, autovacuum), AU-1..5, NF-5 (workload generator, whole-database benchmarks) | `psql` connects with a password; a user without `SELECT` on a table gets `42501`; concurrent clients run a mixed workload without corruption; autovacuum keeps table size stable under a steady update load. |
| M7 | Cost-based planner | QP-6, SQL-12 (`ANALYZE`), ST-7 (statistics table) | After `ANALYZE`, the planner changes its plan when data distribution changes. |
| M8 | Rust comparison | NF-5, ST-8 | Rust B+ tree reads the same files and is benchmarked against Go on the same workload. |
