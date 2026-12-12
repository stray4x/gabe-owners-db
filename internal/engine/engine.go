// Package engine is the single entry point that runs SQL text: parse, analyze, plan, execute.
package engine

import (
	"errors"
	"fmt"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/query/executor"
	"github.com/stray4x/gabe-owners-db/internal/query/parser"
	"github.com/stray4x/gabe-owners-db/internal/query/planner"
	"github.com/stray4x/gabe-owners-db/internal/sqlerr"
	"github.com/stray4x/gabe-owners-db/internal/storage/heap"
	"github.com/stray4x/gabe-owners-db/internal/storage/page"
	"github.com/stray4x/gabe-owners-db/internal/storage/tuple"
	"github.com/stray4x/gabe-owners-db/internal/storage/vfs"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

// Engine is an open database; it is not safe for concurrent use until M6.
type Engine struct {
	cat *catalog.Catalog
}

// Result is the outcome of one statement: a command tag as PostgreSQL prints it and, for queries, the rows.
type Result struct {
	Tag     string
	Columns []Column
	Rows    [][]types.Value
}

// Column is one column of a query result.
type Column struct {
	Name string
	Type types.Type
}

// Open opens the database stored in fsys.
func Open(fsys vfs.FS) (*Engine, error) {
	cat, err := catalog.Open(fsys)
	if err != nil {
		return nil, err
	}
	return &Engine{cat: cat}, nil
}

// Close closes the database.
func (e *Engine) Close() error {
	return e.cat.Close()
}

// Exec runs every statement in sql in order and stops at the first error, returning the results so far.
func (e *Engine) Exec(sql string) ([]*Result, error) {
	stmts, err := parser.Parse(sql)
	if err != nil {
		return nil, sqlError(err)
	}
	var results []*Result
	for _, st := range stmts {
		res, err := e.exec(st)
		if err != nil {
			return results, sqlError(err)
		}
		results = append(results, res)
	}
	return results, nil
}

// sqlError gives every error a SQLSTATE: corruption anywhere in storage is XX001, other unexpected errors XX000.
func sqlError(err error) *sqlerr.Error {
	var serr *sqlerr.Error
	if errors.As(err, &serr) {
		return serr
	}
	for _, corrupt := range []error{page.ErrCorrupt, heap.ErrCorrupt, tuple.ErrCorrupt, catalog.ErrCorrupt} {
		if errors.Is(err, corrupt) {
			return sqlerr.Wrap(sqlerr.DataCorrupted, sqlerr.NoPos, err)
		}
	}
	return sqlerr.From(err)
}

func (e *Engine) exec(st parser.Statement) (*Result, error) {
	analyzed, err := analyzer.Analyze(e.cat, st)
	if err != nil {
		return nil, err
	}
	switch st := analyzed.(type) {
	case *analyzer.CreateTable:
		return e.createTable(st)
	case *analyzer.Insert:
		return e.insert(st)
	case *analyzer.Select:
		return e.query(st)
	case *analyzer.Explain:
		return explain(st, e.cat), nil
	}
	return nil, fmt.Errorf("engine: unsupported statement %T", analyzed)
}

func (e *Engine) createTable(st *analyzer.CreateTable) (*Result, error) {
	_, err := e.cat.CreateTable(st.Name, st.Columns)
	switch {
	case errors.Is(err, catalog.ErrTableExists):
		return nil, sqlerr.New(sqlerr.DuplicateTable, sqlerr.NoPos, "relation %q already exists", st.Name)
	case errors.Is(err, catalog.ErrInvalidDefinition):
		return nil, sqlerr.Wrap(sqlerr.InvalidTableDefinition, sqlerr.NoPos, err)
	case err != nil:
		return nil, err
	}
	return &Result{Tag: "CREATE TABLE"}, nil
}

// insert computes, checks and encodes every row before writing any, so a bad row leaves the table unchanged.
func (e *Engine) insert(st *analyzer.Insert) (*Result, error) {
	live := st.Table.Live()
	schema := st.Table.Schema()
	encoded := make([][]byte, len(st.Rows))
	for i, exprs := range st.Rows {
		row := make([]types.Value, len(exprs))
		for j, e := range exprs {
			v, err := executor.Eval(e, nil)
			if err != nil {
				return nil, err
			}
			row[j] = v
		}
		for j, col := range live {
			if col.NotNull && row[j].IsNull() {
				return nil, sqlerr.New(sqlerr.NotNullViolation, sqlerr.NoPos,
					"null value in column %q of relation %q violates not-null constraint", col.Name, st.Table.Name)
			}
		}
		data, err := tuple.Encode(schema, row)
		if err != nil {
			return nil, err
		}
		if len(data) > page.MaxItemSize {
			return nil, sqlerr.New(sqlerr.ProgramLimitExceeded, sqlerr.NoPos,
				"row is too big: size %d, maximum size %d", len(data), page.MaxItemSize)
		}
		encoded[i] = data
	}
	h, err := e.cat.OpenHeap(st.Table)
	if err != nil {
		return nil, err
	}
	for _, data := range encoded {
		if _, err := h.Insert(data); err != nil {
			return nil, errors.Join(err, h.Close())
		}
	}
	if err := h.Close(); err != nil {
		return nil, err
	}
	return &Result{Tag: fmt.Sprintf("INSERT 0 %d", len(encoded))}, nil
}

func (e *Engine) query(st *analyzer.Select) (res *Result, err error) {
	res = &Result{}
	for _, out := range st.Output {
		res.Columns = append(res.Columns, Column{Name: out.Name, Type: out.Expr.Type()})
	}
	plan := planner.PlanSelect(st, e.cat)
	if err := plan.Open(); err != nil {
		return nil, err
	}
	defer func() {
		if cerr := plan.Close(); err == nil && cerr != nil {
			res, err = nil, cerr
		}
	}()
	for {
		row, ok, err := plan.Next()
		if err != nil {
			return nil, err
		}
		if !ok {
			break
		}
		res.Rows = append(res.Rows, row)
	}
	res.Tag = fmt.Sprintf("SELECT %d", len(res.Rows))
	return res, nil
}

// explain returns the plan of a query as rows of one TEXT column, QUERY PLAN, without running it.
func explain(st *analyzer.Explain, heaps executor.HeapOpener) *Result {
	res := &Result{Tag: "EXPLAIN", Columns: []Column{{Name: "QUERY PLAN", Type: types.Text}}}
	for _, line := range executor.Explain(planner.PlanSelect(st.Query, heaps)) {
		res.Rows = append(res.Rows, []types.Value{types.NewText(line)})
	}
	return res
}

var _ executor.HeapOpener = (*catalog.Catalog)(nil)
