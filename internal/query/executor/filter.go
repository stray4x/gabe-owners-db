package executor

import "github.com/stray4x/gabe-owners-db/internal/query/analyzer"

// Filter passes on the rows of its child for which Cond is true; false and NULL rows are dropped.
type Filter struct {
	Child Operator
	Cond  analyzer.Expr
}

func (f *Filter) Open() error { return f.Child.Open() }

func (f *Filter) Next() (Row, bool, error) {
	for {
		row, ok, err := f.Child.Next()
		if !ok || err != nil {
			return nil, false, err
		}
		v, err := Eval(f.Cond, row)
		if err != nil {
			return nil, false, err
		}
		if !v.IsNull() && v.Bool() {
			return row, true, nil
		}
	}
}

func (f *Filter) Close() error { return f.Child.Close() }
