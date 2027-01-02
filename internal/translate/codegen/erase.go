package codegen

import "fmt"

// erase rewrites the compiled program over magnitudes alone, each quantity
// type as the type of its magnitude: units are fixed by then.

// A projection may consume a deferred refusal. Check only the nodes
// that survive lowering, during the final traversal of the program.
type unitEraser struct {
	err error
	// funcs are those the traversed nodes call.
	funcs []*Func
}

// deferredRefusal is the refusal eraseUnits would report of stmts or a function they reach, if any.
func deferredRefusal(stmts []Stmt) error {
	var e unitEraser
	e.eraseStmts(stmts)
	met := map[*Func]bool{}
	for e.err == nil && len(e.funcs) > 0 {
		fn := e.funcs[len(e.funcs)-1]
		e.funcs = e.funcs[:len(e.funcs)-1]
		if fn != nil && !met[fn] {
			met[fn] = true
			e.eraseStmts(fn.Body)
		}
	}
	return e.err
}

// eraseUnits rewrites every function, record and function case of p.
func (p *Program) eraseUnits() error {
	var e unitEraser
	for _, fn := range p.Funcs {
		eraseParams(fn.Params)
		fn.Result = fn.Result.Magnitude()
		fn.Body = e.eraseStmts(fn.Body)
	}
	for _, r := range p.Records {
		for i := range r.Fields {
			f := &r.Fields[i]
			f.T, f.b.t = f.T.Magnitude(), f.b.t.Magnitude()
			if f.def != nil {
				f.def = e.erase(f.def)
			}
		}
	}
	for _, c := range p.FnCases {
		eraseParams(c.Env)
	}
	return e.err
}

func eraseParams(params []Param) {
	for i := range params {
		params[i].Type = params[i].Type.Magnitude()
	}
}

func (e *unitEraser) eraseStmts(stmts []Stmt) []Stmt {
	out := make([]Stmt, len(stmts))
	for i, s := range stmts {
		out[i] = e.eraseStmt(s)
	}
	return out
}

func (e *unitEraser) eraseStmt(s Stmt) Stmt {
	switch s := s.(type) {
	case Declare:
		s.T = s.T.Magnitude()
		if s.Init != nil {
			s.Init = e.erase(s.Init)
		}
		return s
	case Assign:
		s.Value = e.erase(s.Value)
		return s
	case If:
		s.Cond, s.Then, s.Else = e.erase(s.Cond), e.eraseStmts(s.Then), e.eraseStmts(s.Else)
		return s
	case While:
		if s.Cond != nil {
			s.Cond = e.erase(s.Cond)
		}
		if s.Until != nil {
			s.Until = e.erase(s.Until)
		}
		s.Body = e.eraseStmts(s.Body)
		return s
	case ForEach:
		s.Seq, s.Body = e.erase(s.Seq), e.eraseStmts(s.Body)
		return s
	case Sample:
		return e.eraseSample(s)
	case Return:
		s.Value = e.erase(s.Value)
		return s
	}
	panic(fmt.Sprintf("codegen: eraseStmt: unhandled statement %T", s))
}

func (e *unitEraser) eraseSample(s Sample) Sample {
	s.Seq, s.Body = e.erase(s.Seq), e.eraseLambda(s.Body)
	return s
}

func (e *unitEraser) eraseLambda(l Lambda) Lambda {
	l.Params = append([]Param(nil), l.Params...)
	eraseParams(l.Params)
	l.Body = e.erase(l.Body)
	return l
}

func (e *unitEraser) eraseAll(xs []Expr) []Expr {
	if xs == nil {
		return nil
	}
	out := make([]Expr, len(xs))
	for i, x := range xs {
		out[i] = e.erase(x)
	}
	return out
}

func (e *unitEraser) eraseArgs(args []Arg) []Arg {
	out := make([]Arg, len(args))
	for i, a := range args {
		out[i] = Arg{Param: a.Param, Value: e.erase(a.Value)}
	}
	return out
}

// erase is x over magnitudes: the unit casts dropped, every type its magnitude's.
func (e *unitEraser) erase(x Expr) Expr {
	switch x := x.(type) {
	case nil:
		return nil
	case AsQty:
		return e.erase(x.X)
	case Mag:
		return e.erase(x.X)
	case Rescale:
		x.X = e.erase(x.X)
		return x
	case IntLit, RealLit, BoolLit, StrLit, EnumLit:
		return x
	case RangeExpr:
		x.Lo, x.Hi = e.erase(x.Lo), e.erase(x.Hi)
		return x
	case Var:
		x.T = x.T.Magnitude()
		return x
	case Binary:
		x.L, x.R, x.T = e.erase(x.L), e.erase(x.R), x.T.Magnitude()
		return x
	case Unary:
		x.X, x.T = e.erase(x.X), x.T.Magnitude()
		return x
	case Cond:
		x.C, x.Then, x.Else, x.T = e.erase(x.C), e.erase(x.Then), e.erase(x.Else), x.T.Magnitude()
		return x
	case EnumText:
		x.X = e.erase(x.X)
		return x
	case Refusal:
		if e.err == nil {
			e.err = x.compileErr
		}
		x.Operands, x.T = e.eraseAll(x.Operands), x.T.Magnitude()
		return x
	case Call:
		e.funcs = append(e.funcs, x.Fn)
		x.Args = e.eraseArgs(x.Args)
		return x
	case LibCall:
		x.Args = e.eraseArgs(x.Args)
		return x
	case ToReal:
		x.X = e.erase(x.X)
		return x
	case ToNum:
		x.X = e.erase(x.X)
		return x
	case AsInt:
		x.X = e.erase(x.X)
		return x
	case NumSplit:
		nums := make([]Var, len(x.Nums))
		for i, v := range x.Nums {
			nums[i] = Var{Name: v.Name, T: v.T.Magnitude()}
		}
		x.Nums, x.Int, x.Real, x.T = nums, e.erase(x.Int), e.erase(x.Real), x.T.Magnitude()
		return x
	case NullLit:
		x.T = x.T.Magnitude()
		return x
	case SeqLit:
		x.Elems, x.T = e.eraseAll(x.Elems), x.T.Magnitude()
		return x
	case ToMany:
		if x.X.Type().IsTensor() {
			return e.erase(x.X)
		}
		x.X = e.erase(x.X)
		return x
	case ToOne:
		x.X = e.erase(x.X)
		if x.Other != nil {
			x.Other = e.erase(x.Other)
		}
		return x
	case Held:
		if x.X.Type().IsTensor() {
			return e.erase(x.X)
		}
		x.X = e.erase(x.X)
		return x
	case Checked:
		if x.X.Type().IsTensor() {
			return e.erase(x.X)
		}
		x.X = e.erase(x.X)
		return x
	case Narrowed:
		x.X = e.erase(x.X)
		return x
	case RecNew:
		x.Fields = e.eraseAll(x.Fields)
		return x
	case RecGet:
		x.X, x.T = e.erase(x.X), x.T.Magnitude()
		return x
	case NewUnset:
		x.T = x.T.Magnitude()
		return x
	case Lift:
		x.X, x.T = e.erase(x.X), x.T.Magnitude()
		return x
	case Need:
		x.X = e.erase(x.X)
		return x
	case Strip:
		x.X = e.erase(x.X)
		return x
	case Relabel:
		x.V, x.Of, x.T = e.erase(x.V), e.erase(x.Of), x.T.Magnitude()
		return x
	case IsUnset:
		x.X = e.erase(x.X)
		return x
	case SameUnset:
		x.L, x.R = e.erase(x.L), e.erase(x.R)
		return x
	case Named:
		x.X = e.erase(x.X)
		return x
	case Let:
		x.Value, x.In = e.erase(x.Value), e.erase(x.In)
		return x
	case Coalesce:
		x.L, x.R, x.T = e.erase(x.L), e.erase(x.R), x.T.Magnitude()
		return x
	case SeqEq:
		x.L, x.R = e.erase(x.L), e.erase(x.R)
		return x
	case Index:
		x.Seq, x.I = e.erase(x.Seq), e.erase(x.I)
		return x
	case SeqCall:
		x.Args, x.T = e.eraseAll(x.Args), x.T.Magnitude()
		return x
	case Fold:
		x.Seq, x.Body, x.T = e.erase(x.Seq), e.eraseLambda(x.Body), x.T.Magnitude()
		return x
	case Framed:
		x.X = e.erase(x.X)
		return x
	case Steps:
		x.X = e.erase(x.X)
		return x
	case FirstRead:
		x.X = e.erase(x.X)
		return x
	case Sampled:
		x.S, x.In = e.eraseSample(x.S), e.erase(x.In)
		return x
	case FnLit:
		e.funcs = append(e.funcs, x.Case.fn)
		x.Env, x.T = e.eraseAll(x.Env), x.T.Magnitude()
		if x.Run != nil {
			x.Run = e.erase(x.Run)
		}
		if x.Self != nil {
			x.Self = e.erase(x.Self)
		}
		return x
	case FnWiden:
		x.X, x.T = e.erase(x.X), x.T.Magnitude()
		return x
	case FnEnv:
		x.T = x.T.Magnitude()
		return x
	case FnSelf:
		x.T = x.T.Magnitude()
		return x
	case FnDispatch:
		x.F, x.Cases, x.T = e.erase(x.F), e.eraseAll(x.Cases), x.T.Magnitude()
		return x
	}
	panic(fmt.Sprintf("codegen: erase: unhandled expression %T", x))
}
