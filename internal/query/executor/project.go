package executor

import "github.com/stray4x/gabe-owners-db/internal/query/analyzer"

// Project computes the output columns, one expression each, from every row of its child; Names are for EXPLAIN.
type Project struct {
	Child Operator
	Exprs []analyzer.Expr
	Names []string
}

func (p *Project) Open() error { return p.Child.Open() }

func (p *Project) Next() (Row, bool, error) {
	in, ok, err := p.Child.Next()
	if !ok || err != nil {
		return nil, false, err
	}
	out := make(Row, len(p.Exprs))
	for i, e := range p.Exprs {
		if out[i], err = Eval(e, in); err != nil {
			return nil, false, err
		}
	}
	return out, true, nil
}

func (p *Project) Close() error { return p.Child.Close() }
