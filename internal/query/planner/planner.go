// Package planner turns an analyzed query into a tree of executor operators; for now there is one possible plan.
package planner

import (
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/query/executor"
)

// PlanSelect builds Project over SeqScan: read the whole table, compute the output columns.
func PlanSelect(st *analyzer.Select, heaps executor.HeapOpener) executor.Operator {
	exprs := make([]analyzer.Expr, len(st.Output))
	for i, out := range st.Output {
		exprs[i] = out.Expr
	}
	return &executor.Project{
		Child: &executor.SeqScan{Table: st.Table, Heaps: heaps},
		Exprs: exprs,
	}
}
