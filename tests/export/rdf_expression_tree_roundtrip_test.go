package export_test

import (
	goast "go/ast"
	goparser "go/parser"
	"go/token"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// expressionTreeForm is one RDF expression-tree form: the member that writes it,
// and the notation the tree alone gives back where that differs from Expr.
type expressionTreeForm struct {
	Name      string
	Member    string // the declaration holding the expression
	Expr      string // the expression as written in Member
	Canonical string // what the structure alone spells; empty means Expr
}

// expressionTreePrelude declares what the forms refer to.
const expressionTreePrelude = `package P {
	private import ScalarValues::*;
	private import SequenceFunctions::*;
	private import ControlFunctions::*;
	part def Wheel {
		attribute worn : Boolean;
		attribute mass : Integer;
	}
	part def Big :> Wheel;
	metadata def Tag {
		attribute on : Boolean;
	}
	attribute def Pt {
		attribute x : Integer;
		attribute y : Integer;
	}
	calc def Sum {
		in x : Integer;
		in y : Integer;
		return : Integer = x + y;
	}
	calc def Origin {
		return : Pt;
	}
	attribute a : Integer;
	attribute b : Integer;
	attribute p : Boolean;
	attribute q : Boolean;
	attribute xs : Integer[*];
	part w : Wheel;
	part wheels : Wheel[4];
`

var expressionTreeForms = []expressionTreeForm{
	{Name: "literal boolean", Member: "attribute r : Boolean = true;", Expr: "true"},
	{Name: "literal boolean false", Member: "attribute r : Boolean = false;", Expr: "false"},
	{Name: "literal integer", Member: "attribute r : Integer = 42;", Expr: "42"},
	{Name: "literal rational", Member: "attribute r : Real = 1.5;", Expr: "1.5"},
	{Name: "literal string", Member: `attribute r : String = "a \"b\"";`, Expr: `"a \"b\""`},
	{Name: "literal infinity", Member: "attribute r : Integer[0..*];", Expr: "*"},
	{Name: "null", Member: "attribute r : Integer[0..1] = null;", Expr: "null"},
	{Name: "feature reference", Member: "attribute r : Integer = a;", Expr: "a"},
	{Name: "conditional", Member: "attribute r : Integer = if p ? a else b;", Expr: "if p ? a else b"},
	{Name: "null coalescing", Member: "attribute r : Integer = a ?? b;", Expr: "a ?? b"},
	{Name: "implies", Member: "attribute r : Boolean = p implies q;", Expr: "p implies q"},
	{Name: "or", Member: "attribute r : Boolean = p | q;", Expr: "p | q"},
	{Name: "conditional or", Member: "attribute r : Boolean = p or q;", Expr: "p or q"},
	{Name: "xor", Member: "attribute r : Boolean = p xor q;", Expr: "p xor q"},
	{Name: "and", Member: "attribute r : Boolean = p & q;", Expr: "p & q"},
	{Name: "conditional and", Member: "attribute r : Boolean = p and q;", Expr: "p and q"},
	{Name: "equal", Member: "attribute r : Boolean = a == b;", Expr: "a == b"},
	{Name: "not equal", Member: "attribute r : Boolean = a != b;", Expr: "a != b"},
	{Name: "same", Member: "attribute r : Boolean = a === b;", Expr: "a === b"},
	{Name: "not same", Member: "attribute r : Boolean = a !== b;", Expr: "a !== b"},
	{Name: "hastype", Member: "attribute r : Boolean = w hastype Wheel;", Expr: "w hastype Wheel"},
	{Name: "istype", Member: "attribute r : Boolean = w istype Wheel;", Expr: "w istype Wheel"},
	{Name: "classified", Member: "attribute r : Boolean = w @ Wheel;", Expr: "w @ Wheel"},
	{Name: "metaclassified", Member: "attribute r : Boolean = w @@ Tag;", Expr: "w @@ Tag"},
	{Name: "as", Member: "attribute r : Big[0..1] = w as Big;", Expr: "w as Big"},
	{Name: "meta", Member: "attribute r : Tag[0..1] = w meta Tag;", Expr: "w meta Tag"},
	{Name: "less", Member: "attribute r : Boolean = a < b;", Expr: "a < b"},
	{Name: "greater", Member: "attribute r : Boolean = a > b;", Expr: "a > b"},
	{Name: "less or equal", Member: "attribute r : Boolean = a <= b;", Expr: "a <= b"},
	{Name: "greater or equal", Member: "attribute r : Boolean = a >= b;", Expr: "a >= b"},
	{Name: "range", Member: "attribute r : Integer[*] = a..b;", Expr: "a..b", Canonical: "a .. b"},
	{Name: "add", Member: "attribute r : Integer = a + b;", Expr: "a + b"},
	{Name: "subtract", Member: "attribute r : Integer = a - b;", Expr: "a - b"},
	{Name: "multiply", Member: "attribute r : Integer = a * b;", Expr: "a * b"},
	{Name: "divide", Member: "attribute r : Integer = a / b;", Expr: "a / b"},
	{Name: "modulo", Member: "attribute r : Integer = a % b;", Expr: "a % b"},
	{Name: "power", Member: "attribute r : Integer = a ** b;", Expr: "a ** b"},
	{Name: "caret power", Member: "attribute r : Integer = a ^ b;", Expr: "a ^ b", Canonical: "a ** b"},
	{Name: "negate", Member: "attribute r : Integer = -a;", Expr: "-a", Canonical: "- a"},
	{Name: "plus", Member: "attribute r : Integer = +a;", Expr: "+a", Canonical: "+ a"},
	{Name: "complement", Member: "attribute r : Integer = ~a;", Expr: "~a", Canonical: "~ a"},
	{Name: "not", Member: "attribute r : Boolean = not p;", Expr: "not p"},
	{Name: "extent", Member: "part r : Wheel[*] = all Wheel;", Expr: "all Wheel"},
	{Name: "precedence", Member: "attribute r : Integer = (a + b) * -(a - b) ** 2;", Expr: "(a + b) * -(a - b) ** 2", Canonical: "(a + b) * - (a - b) ** 2"},
	{Name: "right operand at equal binding", Member: "attribute r : Integer = a - (b - a);", Expr: "a - (b - a)"},
	{Name: "power grouped to the left", Member: "attribute r : Integer = (a ** b) ** a;", Expr: "(a ** b) ** a"},
	{Name: "cast", Member: "filter @Tag and (as Tag).on;", Expr: "(as Tag).on"},
	{Name: "feature chain", Member: "attribute r : Integer = w.mass;", Expr: "w.mass"},
	{Name: "feature chain on a result", Member: "attribute r : Integer = Origin().x;", Expr: "Origin().x"},
	{Name: "feature chain to a chain", Member: "attribute r : Integer = (wheels).mass;", Expr: "(wheels).mass", Canonical: "wheels.mass"},
	{Name: "index", Member: "attribute r : Integer = xs#(1);", Expr: "xs#(1)"},
	{Name: "bracket", Member: "attribute r : Integer = xs[1];", Expr: "xs[1]"},
	{Name: "invocation", Member: "attribute r : Integer = Sum(a, b);", Expr: "Sum(a, b)"},
	{Name: "named invocation", Member: "attribute r : Integer = Sum(y = b, x = a);", Expr: "Sum(y = b, x = a)"},
	{Name: "arrow invocation", Member: "attribute r : Integer = xs->size();", Expr: "xs->size()"},
	{Name: "arrow with a function", Member: "attribute r : Integer = xs->reduce '+';", Expr: "xs->reduce '+'"},
	{Name: "constructor", Member: "attribute r : Pt = new Pt(1, 2);", Expr: "new Pt(1, 2)"},
	{Name: "named constructor", Member: "attribute r : Pt = new Pt(y = 2, x = 1);", Expr: "new Pt(y = 2, x = 1)"},
	{Name: "collect", Member: "attribute r : Integer[*] = wheels.{in x : Wheel; x.mass};", Expr: "wheels.{in x : Wheel; x.mass}", Canonical: "wheels.{ in x : Wheel; x.mass }"},
	{Name: "select", Member: "part r : Wheel[*] = wheels.?{in x : Wheel; x.worn};", Expr: "wheels.?{in x : Wheel; x.worn}", Canonical: "wheels.?{ in x : Wheel; x.worn }"},
	{Name: "body", Member: "attribute r : Integer[*] = wheels->collect {in x : Wheel; x.mass};", Expr: "wheels->collect {in x : Wheel; x.mass}", Canonical: "wheels->collect { in x : Wheel; x.mass }"},
	{Name: "sequence", Member: "attribute r : Integer[*] = (1, 2, 3);", Expr: "(1, 2, 3)"},
	{Name: "nested sequence", Member: "attribute r : Integer[*] = (1, (2, 3));", Expr: "(1, (2, 3))"},
	{Name: "empty sequence", Member: "attribute r : Integer[*] = ();", Expr: "()", Canonical: "null"},
	{Name: "metadata access", Member: "attribute r : Boolean = w.metadata->isEmpty();", Expr: "w.metadata"},
	{Name: "bound", Member: "attribute r : Integer[a..b];", Expr: "a..b"},
	{Name: "bare name", Member: "attribute r : Integer[a];", Expr: "a"},
	{Name: "time trigger at", Member: "action r { in t : Integer; accept at t; }", Expr: "at t"},
	{Name: "time trigger after", Member: "action r { in t : Integer; accept after t; }", Expr: "after t"},
	{Name: "change trigger", Member: "action r { accept when a > b; }", Expr: "when a > b"},
}

func (f expressionTreeForm) model() string {
	return expressionTreePrelude + "\t" + f.Member + "\n}\n"
}

// TestEveryExpressionTreeFormRoundTrips is the round trip of the RDF expression
// trees on their own: one model per form, exact with the source text and carried
// by the structure alone without it.
func TestEveryExpressionTreeFormRoundTrips(t *testing.T) {
	t.Parallel()
	for _, form := range expressionTreeForms {
		t.Run(form.Name, func(t *testing.T) {
			src := form.model()
			if !strings.Contains(form.Member, form.Expr) {
				t.Fatalf("the member %q does not write %q", form.Member, form.Expr)
			}
			first := roundTripsExactly(t, src)
			back := structuralRoundTrip(t, "m", first)
			want := form.Canonical
			if want == "" {
				want = form.Expr
			}
			if !strings.Contains(string(back), want) {
				t.Errorf("the tree alone should spell %q\n--- notation ---\n%s", want, back)
			}
		})
	}
}

// TestExpressionTreeFormsCoverTheMapping holds the table to the mapping: every
// syntax node expressionMetaclass types, every metaclass it answers and every
// operator the syntax has is written by at least one form.
func TestExpressionTreeFormsCoverTheMapping(t *testing.T) {
	t.Parallel()
	nodes, metaclasses := mappedExpressionForms(t)
	writtenNodes, writtenOperators, writtenMetaclasses := map[string]bool{}, map[ast.OperatorKind]bool{}, map[string]bool{}
	for _, form := range expressionTreeForms {
		file := parser.New(source.New("m.sysml", []byte(form.model()))).ParseFile()
		ast.Inspect(file, func(n ast.Node) bool {
			writtenNodes[reflect.TypeOf(n).Elem().Name()] = true
			if op, ok := n.(*ast.OperatorExpr); ok {
				writtenOperators[op.Operator] = true
			}
			// `x[i]` is the `[` operator, held by an index node.
			if index, ok := n.(*ast.IndexExpr); ok && index.Bracket {
				writtenOperators[ast.OpIndex] = true
			}
			return true
		})
		graph := rdfMustParse(t, idTurtle(t, form.model()))
		for _, triple := range graph.Triples() {
			if triple.Predicate.Value == rdf.RDFType && strings.HasPrefix(triple.Subject.Value, rdf.Expression) {
				writtenMetaclasses[rdf.LocalName(triple.Object.Value)] = true
			}
		}
	}
	for _, node := range nodes {
		if !writtenNodes[node] {
			t.Errorf("no form writes an ast.%s, which the mapping gives a tree", node)
		}
	}
	for _, metaclass := range metaclasses {
		if !writtenMetaclasses[metaclass] {
			t.Errorf("no form's graph holds a sysml:%s tree", metaclass)
		}
	}
	for op := ast.OpInvalid + 1; op.String() != ast.OpInvalid.String(); op++ {
		if !writtenOperators[op] {
			t.Errorf("no form writes the operator %q", op)
		}
	}
}

// mappedExpressionForms reads expressionMetaclass in the mapping's source: the
// syntax nodes it has a case for and the metaclasses those cases answer.
func mappedExpressionForms(t *testing.T) (nodes, metaclasses []string) {
	t.Helper()
	path := filepath.Join("..", "..", "internal", "translate", "export", "rdf_expr.go")
	file, err := goparser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	constants := map[string]string{}
	var mapping *goast.FuncDecl
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *goast.FuncDecl:
			if d.Name.Name == "expressionMetaclass" {
				mapping = d
			}
		case *goast.GenDecl:
			for _, spec := range d.Specs {
				value, ok := spec.(*goast.ValueSpec)
				if !ok || len(value.Names) != len(value.Values) {
					continue
				}
				for i, name := range value.Names {
					if lit, ok := value.Values[i].(*goast.BasicLit); ok && lit.Kind == token.STRING {
						constants[name.Name], _ = strconv.Unquote(lit.Value)
					}
				}
			}
		}
	}
	if mapping == nil {
		t.Fatalf("%s no longer declares expressionMetaclass", path)
	}
	seenNodes, seenMetaclasses := map[string]bool{}, map[string]bool{}
	goast.Inspect(mapping.Body, func(n goast.Node) bool {
		clause, ok := n.(*goast.CaseClause)
		if !ok {
			return true
		}
		for _, typ := range clause.List {
			if star, ok := typ.(*goast.StarExpr); ok {
				if sel, ok := star.X.(*goast.SelectorExpr); ok {
					seenNodes[sel.Sel.Name] = true
				}
			}
		}
		goast.Inspect(clause, func(n goast.Node) bool {
			if ret, ok := n.(*goast.ReturnStmt); ok && len(ret.Results) == 1 {
				if ident, ok := ret.Results[0].(*goast.Ident); ok {
					seenMetaclasses[constants[ident.Name]] = true
				}
			}
			return true
		})
		return false
	})
	if len(seenNodes) == 0 || len(seenMetaclasses) == 0 || seenMetaclasses[""] {
		t.Fatalf("expressionMetaclass was not read: nodes %v, metaclasses %v", seenNodes, seenMetaclasses)
	}
	for node := range seenNodes {
		nodes = append(nodes, node)
	}
	for metaclass := range seenMetaclasses {
		metaclasses = append(metaclasses, metaclass)
	}
	sort.Strings(nodes)
	sort.Strings(metaclasses)
	return nodes, metaclasses
}
