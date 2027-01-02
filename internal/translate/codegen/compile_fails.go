package codegen

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// failingAttribute refuses a body ordering its steps one of whose attributes the interpreter
// fails to evaluate, read or not: its value reads itself, or one declared without a value.
func (fc *funcCompiler) failingAttribute(decls []lower.Statement) error {
	own := map[string]lower.Declare{}
	for _, stmt := range decls {
		if d, ok := stmt.(lower.Declare); ok {
			own[d.Name] = d
		}
	}
	reads := map[string][]string{}
	for name, d := range own {
		fc.certainReads(d.Syntax(), func(read string) {
			if _, ok := own[read]; ok {
				reads[name] = append(reads[name], read)
			}
		})
	}
	for _, stmt := range decls {
		d, ok := stmt.(lower.Declare)
		if !ok {
			continue
		}
		met, next := map[string]bool{}, slices.Clone(reads[d.Name])
		for len(next) > 0 {
			read := next[0]
			next = next[1:]
			why := ""
			switch {
			case read == d.Name:
				why = "whose value reads itself"
			case !own[read].Valued():
				why = fmt.Sprintf("whose value reads %s, declared without a value", read)
			case met[read]:
				continue
			}
			if why != "" {
				return &UnsupportedError{Calc: fc.fn.Name, What: fmt.Sprintf("attribute %s, %s in a body ordering its steps", d.Name, why), fails: true}
			}
			met[read] = true
			next = append(next, reads[read]...)
		}
	}
	return nil
}

// certainReads calls visit with each simple name evaluating n reads whatever the values are: not
// one in an operand that may be skipped, or in a body applied to the elements of a collection.
func (fc *funcCompiler) certainReads(n ast.Node, visit func(string)) {
	all := func(nodes ...ast.Node) {
		for _, x := range nodes {
			fc.certainReads(x, visit)
		}
	}
	switch n := n.(type) {
	case *ast.FeatureReference:
		if n.Name != nil && len(n.Name.Parts) == 1 && !n.Name.Global {
			visit(n.Name.Parts[0].Text)
		}
	case *ast.OperatorExpr:
		switch n.Operator {
		case ast.OpConditional, ast.OpNullCoalesce, ast.OpImplies, ast.OpOr, ast.OpConditionalOr, ast.OpAnd, ast.OpConditionalAnd:
			all(n.Operands[:1]...)
		case ast.OpMeta, ast.OpMetaAt, ast.OpAll:
		default:
			all(n.Operands...)
		}
	case *ast.InvocationExpr:
		if n.Operand != nil {
			all(n.Operand)
		}
		if fc.skipsArguments(n.Type) {
			if n.Operand == nil && len(n.Args) > 0 {
				all(n.Args[0])
			}
			return
		}
		all(n.Args...)
		for _, arg := range n.NamedArgs {
			all(arg.Value)
		}
	case *ast.ConstructorExpr:
		all(n.Args...)
		for _, arg := range n.NamedArgs {
			all(arg.Value)
		}
	case *ast.BodyExpr:
		if len(n.Members) == 1 {
			all(unwrap(n.Members[0]))
		}
	case *ast.SequenceExpr:
		all(n.Elements...)
	case *ast.IndexExpr:
		all(n.Operand, n.Index)
	case *ast.FeatureChainExpr:
		all(n.Operand)
	case *ast.CollectExpr:
		all(n.Operand)
	case *ast.SelectExpr:
		all(n.Operand)
	}
}

// skipsArguments reports whether the function qn names may leave an argument after its first
// unevaluated, as the library's conditional and collection functions do.
func (fc *funcCompiler) skipsArguments(qn *ast.QualifiedName) bool {
	if qn == nil {
		return true
	}
	sym, ok := fc.c.resolver.ResolveQualified(fc.scope, qn)
	return ok && fc.c.resolver.Index().Library(sym) && strings.HasPrefix(fc.c.name(sym), "ControlFunctions::")
}
