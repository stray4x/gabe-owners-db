package planner

import (
	"testing"

	"github.com/stray4x/gabe-owners-db/internal/catalog"
	"github.com/stray4x/gabe-owners-db/internal/query/analyzer"
	"github.com/stray4x/gabe-owners-db/internal/query/executor"
	"github.com/stray4x/gabe-owners-db/internal/types"
)

func TestPlanSelect(t *testing.T) {
	table := &catalog.Table{Name: "t", Columns: []catalog.Column{{Name: "a", Type: types.Int}}}
	st := &analyzer.Select{Table: table, Output: []analyzer.Output{
		{Name: "a", Expr: &analyzer.ColumnExpr{Index: 0, Name: "a", T: types.Int}},
	}}
	plan := PlanSelect(st, nil)
	project, ok := plan.(*executor.Project)
	if !ok {
		t.Fatalf("plan is %T, want *executor.Project", plan)
	}
	scan, ok := project.Child.(*executor.SeqScan)
	if !ok || scan.Table != table || len(project.Exprs) != 1 {
		t.Errorf("plan = Project{%T, %d exprs}, want Project over SeqScan of t", project.Child, len(project.Exprs))
	}
}

func TestPlanSelectWithWhere(t *testing.T) {
	table := &catalog.Table{Name: "t", Columns: []catalog.Column{{Name: "a", Type: types.Int}}}
	where := &analyzer.ConstExpr{Value: types.NewBool(true)}
	st := &analyzer.Select{Table: table, Where: where}
	project, ok := PlanSelect(st, nil).(*executor.Project)
	if !ok {
		t.Fatal("plan is not a Project")
	}
	filter, ok := project.Child.(*executor.Filter)
	if !ok || filter.Cond != where {
		t.Fatalf("Project's child is %T, want a Filter with the WHERE condition", project.Child)
	}
	if _, ok := filter.Child.(*executor.SeqScan); !ok {
		t.Errorf("Filter's child is %T, want a SeqScan", filter.Child)
	}
}
