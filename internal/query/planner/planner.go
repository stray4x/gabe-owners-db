// Package planner turns an analyzed query into a tree of executor operators; for now there is one possible plan.
package planner

import (
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/query/executor"
)

// PlanSelect builds Project over Filter (when there is a WHERE) over SeqScan.
func PlanSelect(st *analyzer.Select, heaps executor.HeapOpener) executor.Operator {
	var input executor.Operator = &executor.SeqScan{Table: st.Table, Heaps: heaps}
	if st.Where != nil {
		input = &executor.Filter{Child: input, Cond: st.Where}
	}
	exprs := make([]analyzer.Expr, len(st.Output))
	names := make([]string, len(st.Output))
	for i, out := range st.Output {
		exprs[i], names[i] = out.Expr, out.Name
	}
	return &executor.Project{Child: input, Exprs: exprs, Names: names}
}
