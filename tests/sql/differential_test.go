// Package sqltest runs SQL scenarios on gabe-owners-db and compares the results with PostgreSQL's, kept in golden files.
package sqltest

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/engine"
	"github.com/stray4x/gabe-owners-db/internal/repl"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

var update = flag.Bool("update", false, "regenerate the golden files from the PostgreSQL server at $PG_DSN")

// TestDifferential runs every testdata/*.sql scenario on our database and checks it against testdata/*.golden.
func TestDifferential(t *testing.T) {
	scenarios, err := filepath.Glob("testdata/*.sql")
	if err != nil || len(scenarios) == 0 {
		t.Fatalf("no scenarios in testdata: %v", err)
	}
	var pg *pgconn.PgConn
	if *update {
		pg = connect(t)
	}
	for _, path := range scenarios {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".sql"), func(t *testing.T) {
			script, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			stmts := statements(string(script))
			golden := strings.TrimSuffix(path, ".sql") + ".golden"
			if *update {
				if err := os.WriteFile(golden, []byte(formatGolden(runPostgres(t, pg, stmts))), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			text, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v; run make update-golden", err)
			}
			want, err := parseGolden(string(text))
			if err != nil {
				t.Fatalf("%s: %v", golden, err)
			}
			got := runOurs(t, stmts)
			if len(want) != len(got) {
				t.Fatalf("%s has %d statements, the scenario %d; run make update-golden", golden, len(want), len(got))
			}
			for i := range want {
				if want[i].SQL != got[i].SQL {
					t.Fatalf("statement %d differs from %s; run make update-golden", i+1, golden)
				}
				if diff := sameResult(want[i], got[i]); diff != "" {
					t.Errorf("%s\n  we give %s", got[i].SQL, diff)
				}
			}
		})
	}
}

// statement is the text that runs, exactly as written, and the one-line form the golden file shows.
type statement struct {
	text, line string
}

// statements drops comment lines, then splits a scenario into statements.
func statements(script string) []statement {
	var kept []string
	for _, line := range strings.Split(script, "\n") {
		if !strings.HasPrefix(strings.TrimSpace(line), "--") {
			kept = append(kept, line)
		}
	}
	var out []statement
	for _, s := range repl.SplitStatements(strings.Join(kept, "\n")) {
		if line := strings.Join(strings.Fields(s), " "); line != "" {
			out = append(out, statement{text: strings.TrimSpace(s), line: line})
		}
	}
	return out
}

func runOurs(t *testing.T, stmts []statement) []result {
	fsys := vfs.NewMem()
	if err := catalog.Init(fsys); err != nil {
		t.Fatal(err)
	}
	db, err := engine.Open(fsys)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	results := make([]result, len(stmts))
	for i, st := range stmts {
		results[i] = result{SQL: st.line}
		res, err := db.Exec(st.text)
		if err != nil {
			results[i].Error = string(sqlerr.From(err).Code)
			continue
		}
		r := res[0]
		if r.Columns == nil {
			results[i].Tag = r.Tag
			continue
		}
		results[i].Query = true
		for _, c := range r.Columns {
			results[i].Columns = append(results[i].Columns, column{Name: c.Name, Type: pgTypeName(c.Type)})
		}
		for _, row := range r.Rows {
			cells := make([]string, len(row))
			for j, v := range row {
				cells[j] = nullCell
				if !v.IsNull() {
					cells[j] = v.String()
				}
			}
			results[i].Rows = append(results[i].Rows, cells)
		}
	}
	return results
}

// connect opens the PostgreSQL at $PG_DSN, waiting for it while a fresh container starts up.
func connect(t *testing.T) *pgconn.PgConn {
	dsn := os.Getenv("PG_DSN")
	if dsn == "" {
		t.Fatal("-update needs PG_DSN, for example postgres://postgres:gabedb@localhost:55432/postgres; run make update-golden")
	}
	deadline := time.Now().Add(60 * time.Second)
	for {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		conn, err := pgconn.Connect(ctx, dsn)
		cancel()
		if err == nil {
			t.Cleanup(func() { conn.Close(context.Background()) })
			return conn
		}
		if time.Now().After(deadline) {
			t.Fatalf("connecting to PostgreSQL: %v", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// runPostgres runs a scenario on an empty public schema, one statement at a time, as autocommit statements.
func runPostgres(t *testing.T, conn *pgconn.PgConn, stmts []statement) []result {
	ctx := context.Background()
	if _, err := conn.Exec(ctx, "DROP SCHEMA public CASCADE; CREATE SCHEMA public").ReadAll(); err != nil {
		t.Fatalf("resetting the schema: %v", err)
	}
	results := make([]result, len(stmts))
	for i, st := range stmts {
		results[i] = readPostgres(conn.Exec(ctx, toPostgres(st.text)))
		results[i].SQL = st.line
	}
	return results
}

// readPostgres reads one statement's result; it reads the columns before the rows, since pgconn's ReadAll keeps them only when there are rows.
func readPostgres(mrr *pgconn.MultiResultReader) result {
	var r result
	if mrr.NextResult() {
		rr := mrr.ResultReader()
		for _, fd := range rr.FieldDescriptions() {
			r.Columns = append(r.Columns, column{Name: fd.Name, Type: oidName(fd.DataTypeOID)})
		}
		for rr.NextRow() {
			cells := make([]string, len(rr.Values()))
			for j, v := range rr.Values() {
				cells[j] = nullCell
				if v != nil {
					cells[j] = string(v)
				}
			}
			r.Rows = append(r.Rows, cells)
		}
		tag, err := rr.Close()
		r.Tag = tag.String()
		r.Query = strings.HasPrefix(r.Tag, "SELECT ")
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			r.Error = pgErr.Code
		}
	}
	err := mrr.Close()
	var pgErr *pgconn.PgError
	if r.Error == "" && errors.As(err, &pgErr) {
		r.Error = pgErr.Code
	}
	if r.Error != "" || !r.Query {
		r.Columns, r.Rows, r.Query = nil, nil, false
	}
	if r.Query {
		r.Tag = ""
	}
	return r
}

// intType matches INT and INTEGER as whole words, which are 64-bit for us and BIGINT in PostgreSQL.
var intType = regexp.MustCompile(`(?i)\b(int|integer)\b`)

// toPostgres rewrites our dialect where it differs: in CREATE and ALTER TABLE, INT becomes BIGINT.
func toPostgres(sql string) string {
	lower := strings.ToLower(sql)
	if strings.HasPrefix(lower, "create table") || strings.HasPrefix(lower, "alter table") {
		return intType.ReplaceAllString(sql, "bigint")
	}
	return sql
}

func pgTypeName(t types.Type) string {
	return oidName(uint32(t))
}

func oidName(oid uint32) string {
	switch oid {
	case 16:
		return "bool"
	case 20:
		return "int8"
	case 21:
		return "int2"
	case 23:
		return "int4"
	case 25:
		return "text"
	case 700:
		return "float4"
	case 701:
		return "float8"
	case 1700:
		return "numeric"
	}
	return "oid" + strconv.FormatUint(uint64(oid), 10)
}
