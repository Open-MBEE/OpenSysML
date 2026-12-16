package codegen

import "fmt"

// erase rewrites the compiled program over magnitudes alone, each quantity
// type as the type of its magnitude: units are fixed by then.

// eraseUnits rewrites every function, record and function case of p.
func (p *Program) eraseUnits() {
	for _, fn := range p.Funcs {
		eraseParams(fn.Params)
		fn.Result = fn.Result.Magnitude()
		fn.Body = eraseStmts(fn.Body)
	}
	for _, r := range p.Records {
		for i := range r.Fields {
			f := &r.Fields[i]
			f.T, f.b.t = f.T.Magnitude(), f.b.t.Magnitude()
			if f.def != nil {
				f.def = erase(f.def)
			}
		}
	}
	for _, c := range p.FnCases {
		eraseParams(c.Env)
	}
}

func eraseParams(params []Param) {
	for i := range params {
		params[i].Type = params[i].Type.Magnitude()
	}
}

func eraseStmts(stmts []Stmt) []Stmt {
	out := make([]Stmt, len(stmts))
	for i, s := range stmts {
		out[i] = eraseStmt(s)
	}
	return out
}

func eraseStmt(s Stmt) Stmt {
	switch s := s.(type) {
	case Declare:
		s.T = s.T.Magnitude()
		if s.Init != nil {
			s.Init = erase(s.Init)
		}
		return s
	case Assign:
		s.Value = erase(s.Value)
		return s
	case If:
		s.Cond, s.Then, s.Else = erase(s.Cond), eraseStmts(s.Then), eraseStmts(s.Else)
		return s
	case While:
		if s.Cond != nil {
			s.Cond = erase(s.Cond)
		}
		if s.Until != nil {
			s.Until = erase(s.Until)
		}
		s.Body = eraseStmts(s.Body)
		return s
	case ForEach:
		s.Seq, s.Body = erase(s.Seq), eraseStmts(s.Body)
		return s
	case Sample:
		return eraseSample(s)
	case Return:
		s.Value = erase(s.Value)
		return s
	}
	panic(fmt.Sprintf("codegen: eraseStmt: unhandled statement %T", s))
}

func eraseSample(s Sample) Sample {
	s.Seq, s.Body = erase(s.Seq), eraseLambda(s.Body)
	return s
}

func eraseLambda(l Lambda) Lambda {
	l.Params = append([]Param(nil), l.Params...)
	eraseParams(l.Params)
	l.Body = erase(l.Body)
	return l
}

func eraseAll(xs []Expr) []Expr {
	if xs == nil {
		return nil
	}
	out := make([]Expr, len(xs))
	for i, x := range xs {
		out[i] = erase(x)
	}
	return out
}

func eraseArgs(args []Arg) []Arg {
	out := make([]Arg, len(args))
	for i, a := range args {
		out[i] = Arg{Param: a.Param, Value: erase(a.Value)}
	}
	return out
}

// erase is x over magnitudes: the unit casts dropped, every type its magnitude's.
func erase(x Expr) Expr {
	switch x := x.(type) {
	case nil:
		return nil
	case AsQty:
		return erase(x.X)
	case Mag:
		return erase(x.X)
	case Rescale:
		x.X = erase(x.X)
		return x
	case IntLit, RealLit, BoolLit, StrLit, EnumLit:
		return x
	case RangeExpr:
		x.Lo, x.Hi = erase(x.Lo), erase(x.Hi)
		return x
	case Var:
		x.T = x.T.Magnitude()
		return x
	case Binary:
		x.L, x.R, x.T = erase(x.L), erase(x.R), x.T.Magnitude()
		return x
	case Unary:
		x.X, x.T = erase(x.X), x.T.Magnitude()
		return x
	case Cond:
		x.C, x.Then, x.Else, x.T = erase(x.C), erase(x.Then), erase(x.Else), x.T.Magnitude()
		return x
	case EnumText:
		x.X = erase(x.X)
		return x
	case Refusal:
		x.Operands, x.T = eraseAll(x.Operands), x.T.Magnitude()
		return x
	case Call:
		x.Args = eraseArgs(x.Args)
		return x
	case LibCall:
		x.Args = eraseArgs(x.Args)
		return x
	case ToReal:
		x.X = erase(x.X)
		return x
	case ToNum:
		x.X = erase(x.X)
		return x
	case AsInt:
		x.X = erase(x.X)
		return x
	case NumSplit:
		nums := make([]Var, len(x.Nums))
		for i, v := range x.Nums {
			nums[i] = Var{Name: v.Name, T: v.T.Magnitude()}
		}
		x.Nums, x.Int, x.Real, x.T = nums, erase(x.Int), erase(x.Real), x.T.Magnitude()
		return x
	case NullLit:
		x.T = x.T.Magnitude()
		return x
	case SeqLit:
		x.Elems, x.T = eraseAll(x.Elems), x.T.Magnitude()
		return x
	case ToMany:
		if x.X.Type().IsTensor() {
			return erase(x.X)
		}
		x.X = erase(x.X)
		return x
	case ToOne:
		x.X = erase(x.X)
		if x.Other != nil {
			x.Other = erase(x.Other)
		}
		return x
	case Held:
		if x.X.Type().IsTensor() {
			return erase(x.X)
		}
		x.X = erase(x.X)
		return x
	case Checked:
		if x.X.Type().IsTensor() {
			return erase(x.X)
		}
		x.X = erase(x.X)
		return x
	case Narrowed:
		x.X = erase(x.X)
		return x
	case RecNew:
		x.Fields = eraseAll(x.Fields)
		return x
	case RecGet:
		x.X, x.T = erase(x.X), x.T.Magnitude()
		return x
	case NewUnset:
		x.T = x.T.Magnitude()
		return x
	case Lift:
		x.X, x.T = erase(x.X), x.T.Magnitude()
		return x
	case Need:
		x.X = erase(x.X)
		return x
	case Strip:
		x.X = erase(x.X)
		return x
	case Relabel:
		x.V, x.Of, x.T = erase(x.V), erase(x.Of), x.T.Magnitude()
		return x
	case IsUnset:
		x.X = erase(x.X)
		return x
	case SameUnset:
		x.L, x.R = erase(x.L), erase(x.R)
		return x
	case Named:
		x.X = erase(x.X)
		return x
	case Let:
		x.Value, x.In = erase(x.Value), erase(x.In)
		return x
	case Coalesce:
		x.L, x.R, x.T = erase(x.L), erase(x.R), x.T.Magnitude()
		return x
	case SeqEq:
		x.L, x.R = erase(x.L), erase(x.R)
		return x
	case Index:
		x.Seq, x.I = erase(x.Seq), erase(x.I)
		return x
	case SeqCall:
		x.Args, x.T = eraseAll(x.Args), x.T.Magnitude()
		return x
	case Fold:
		x.Seq, x.Body, x.T = erase(x.Seq), eraseLambda(x.Body), x.T.Magnitude()
		return x
	case Framed:
		x.X = erase(x.X)
		return x
	case Steps:
		x.X = erase(x.X)
		return x
	case FirstRead:
		x.X = erase(x.X)
		return x
	case Sampled:
		x.S, x.In = eraseSample(x.S), erase(x.In)
		return x
	case FnLit:
		x.Env, x.T = eraseAll(x.Env), x.T.Magnitude()
		if x.Run != nil {
			x.Run = erase(x.Run)
		}
		if x.Self != nil {
			x.Self = erase(x.Self)
		}
		return x
	case FnWiden:
		x.X, x.T = erase(x.X), x.T.Magnitude()
		return x
	case FnEnv:
		x.T = x.T.Magnitude()
		return x
	case FnSelf:
		x.T = x.T.Magnitude()
		return x
	case FnDispatch:
		x.F, x.Cases, x.T = erase(x.F), eraseAll(x.Cases), x.T.Magnitude()
		return x
	}
	panic(fmt.Sprintf("codegen: erase: unhandled expression %T", x))
}
