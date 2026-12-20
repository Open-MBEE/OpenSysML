package parser

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TestNegative verifies parser REJECTS malformed input (Phase 2, Task 2.3)
// Guards against silently accepting garbage
func TestRemovedSuccessionFormsProduceDiagnosticsAndErrorNodes(t *testing.T) {
	tests := []struct {
		name          string
		src           string
		forbiddenNode string
	}{
		{"two_ended_then", "action def A { action a; action b; then a b; }", "SuccessionEdge"},
		{"state_member_then", "state def S { state a; state b; a then b; }", "SuccessionEdge"},
		{"named_done", "action def A { done end; }", "FinalNode"},
		{"guarded_two_ended_then", "action def A { action a; action b; then a b if x > 0; }", "ControlFlowEdge"},
		{"malformed_named_done", "action def A { done a b; }", "FinalNode"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parser panicked: %v", r)
				}
			}()
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if len(p.Diagnostics) == 0 {
				t.Fatal("expected a diagnostic")
			}
			dump := ast.Dump(root)
			if !strings.Contains(dump, "ErrorNode") {
				t.Fatalf("expected an ErrorNode:\n%s", dump)
			}
			if strings.Contains(dump, tt.forbiddenNode) {
				t.Fatalf("unexpected %s for removed spelling:\n%s", tt.forbiddenNode, dump)
			}
		})
	}
}

func TestActionBodyMultiplicityRequiresThen(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"before member", "action def A { action a; [1] action b; }"},
		{"malformed bracket", "action def A { action a; [ then b; }"},
		{"before inline statement", "action def A { [1] then assign x := 1; }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parser panicked: %v", r)
				}
			}()
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Fatal("expected a diagnostic")
			}
			if !strings.Contains(ast.Dump(root), "ErrorNode") {
				t.Fatalf("expected an ErrorNode:\n%s", ast.Dump(root))
			}
		})
	}
}

// A `then` succession takes at most one multiplicity per end, and only on the
// forms the grammar gives an end to: `then [m] [n] b;` writes two on the target,
// `[m] then [n] action b;` a target multiplicity where a member-attached `then`
// has no target reference (SysML.xtext:887), and a guarded `then b if g;` has no
// end to carry one. The pinned pilot rejects all three.
func TestSuccessionEndMultiplicityRejectsFormsWithoutAnEnd(t *testing.T) {
	tests := []struct {
		name, src, message string
	}{
		{"two target multiplicities", "action def A { action a; action b; then [1] [2] b; }", "a multiplicity in an action body belongs to a succession end"},
		{"target multiplicity before member", "action def A { action a; [1] then [1] action b; }", "a succession names both ends as `first <source> then <target>`"},
		{"guarded target multiplicity", "action def A { action a; action b; then [1] b if x; }", "a target-end multiplicity cannot be written on a guarded succession"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parser panicked: %v", r)
				}
			}()
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if len(p.Diagnostics) == 0 {
				t.Fatalf("expected a diagnostic:\n%s", ast.Dump(root))
			}
			found := false
			for _, d := range p.Diagnostics {
				if strings.Contains(d.Message, tt.message) {
					found = true
				}
			}
			if !found {
				t.Errorf("no diagnostic mentions %q: %v", tt.message, p.Diagnostics)
			}
			if strings.Contains(ast.Dump(root), "(TargetMultiplicity") && !strings.Contains(ast.Dump(root), "ErrorNode") {
				t.Fatalf("a target multiplicity was recorded on an accepted edge:\n%s", ast.Dump(root))
			}
		})
	}
}

// A name written ahead of a kind keyword is no declaration: the stray name is
// reported and skipped without naming anything, and the members after it parse.
func TestNameBeforeKeywordIsNotADeclaration(t *testing.T) {
	tests := []struct {
		name       string
		ext        string
		src        string
		stray      string
		message    string
		wantMember string
	}{
		{"body_usage", ".sysml", "package P { attribute def A; part def B { foo attribute bar : A; attribute ok : A; } }", "foo", msgExpectedBodyMember, `name="ok"`},
		{"body_definition", ".sysml", "package P { part def B { foo part def Q; part def R; } }", "foo", msgExpectedBodyMember, `name="R"`},
		{"body_usage_with_body", ".sysml", "package P { part def B { myConstraint constraint { 1 > 0 } part q; } }", "myConstraint", msgExpectedBodyMember, `name="q"`},
		{"namespace_definition", ".sysml", "package P { x part def Q; part def R; }", "x", "expected a namespace member", `name="R"`},
		{"kerml_body_feature", ".kerml", "package P { class A; class B { foo feature bar : A; feature ok : A; } }", "foo", msgExpectedBodyMember, `name="ok"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parser panicked: %v", r)
				}
			}()
			sf := source.New(tt.name+tt.ext, []byte(tt.src))
			p := New(sf)
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if len(p.Diagnostics) != 1 {
				t.Fatalf("want one diagnostic, got %v", p.Diagnostics)
			}
			d := p.Diagnostics[0]
			if d.Message != tt.message {
				t.Errorf("message = %q, want %q", d.Message, tt.message)
			}
			if got := sf.Text(d.Span); got != tt.stray {
				t.Errorf("diagnostic points at %q, want the stray name %q", got, tt.stray)
			}
			dump := ast.Dump(root)
			if !strings.Contains(dump, "ErrorNode") {
				t.Fatalf("expected an ErrorNode:\n%s", dump)
			}
			if strings.Contains(dump, `name="`+tt.stray+`"`) {
				t.Errorf("stray name %q became a declaration:\n%s", tt.stray, dump)
			}
			if !strings.Contains(dump, tt.wantMember) {
				t.Errorf("member after the error was not parsed (want %s):\n%s", tt.wantMember, dump)
			}
		})
	}
}

// An expression binding end is rejected with its own message, so it stays
// distinguishable from an end that is missing altogether.
func TestBindingEndFailuresAreDistinguishable(t *testing.T) {
	const expressionMessage = "a binding end names a feature, not an expression"
	tests := []struct {
		name        string
		src         string
		wantMessage bool
	}{
		{"expression_end", "package P { part def D { attribute a; attribute b; bind a = b * 2; } }", true},
		{"expression_end_named_binding", "package P { part def D { attribute a; attribute b; binding bb bind a = b + 1; } }", true},
		{"expression_end_literal", "package P { part def D { attribute a; bind a = 2; } }", true},
		{"missing_right_end", "package P { part def D { attribute a; attribute b; binding bb bind a = ; } }", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("parser panicked: %v", r)
				}
			}()
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if len(p.Diagnostics) == 0 {
				t.Fatal("expected a diagnostic")
			}
			if !strings.Contains(ast.Dump(root), "ErrorNode") {
				t.Fatalf("expected an ErrorNode:\n%s", ast.Dump(root))
			}
			var found bool
			for _, d := range p.Diagnostics {
				if strings.Contains(d.Message, expressionMessage) {
					found = true
				}
			}
			if found != tt.wantMessage {
				t.Fatalf("expression-end message present = %v, want %v: %v", found, tt.wantMessage, p.Diagnostics)
			}
		})
	}
}

// An expression written as a connector, binding or flow end — `s.y#(1)`,
// `s.y[1]`, `s.y->first` — is one mistake, so it is reported once, at the end,
// as the end's ErrorNode target; the parse resynchronises at the next end or
// the declaration's end, and the member after it still parses. A ConnectorEnd
// is a feature chain (SysML BNF 8.2.2.13.1), and `#(…)` is an expression
// operator (KerML 8.2.5.8.2), so the model stays rejected.
func TestExpressionEndIsReportedOnce(t *testing.T) {
	const asm = "package P { part def Source { port y[2]; } part def Sink { port u; } " +
		"connection def C { end source[1]; end target[1]; } part def Asm { part s : Source; part k : Sink; "
	const rest = " part z; } }"
	tests := []struct {
		name    string
		member  string
		message string
	}{
		{"connect_index", "connection : C connect [1] s.y[1] to [1] k.u;", msgConnectorEndExpression},
		{"connect_invocation", "connection : C connect [1] s.y->first to [1] k.u;", msgConnectorEndExpression},
		{"connect_arithmetic", "connect s.y + 1 to k.u;", msgConnectorEndExpression},
		{"connect_unbalanced", "connect s.y#(1 to k.u;", msgConnectorEndExpression},
		{"connect_nested_keyword", "connect s.y#(f(, to)) to k.u;", msgConnectorEndExpression},
		{"connect_dangling_operator", "connect s.y ? k to k.u;", msgConnectorEndExpression},
		{"connect_dangling_operators", "connect s.y ? k ? s to k.u;", msgConnectorEndExpression},
		// Only a whole `#(…)` ending the end is the indexed-end extension: an
		// empty index, a second one, a chain or an operator after it is an expression.
		{"connect_empty_index", "connect s.y#() to k.u;", msgConnectorEndExpression},
		{"connect_double_index", "connect s.y#(1)#(1) to k.u;", msgConnectorEndExpression},
		{"connect_index_then_chain", "connect s.y#(1).value to k.u;", msgConnectorEndExpression},
		{"connect_index_then_operator", "connect s.y#(1) + 1 to k.u;", msgConnectorEndExpression},
		{"connect_bracket_index", "connect s.y[1] to k.u;", msgConnectorEndExpression},
		{"interface_index_then_chain", "interface s.y#(1).value to k.u;", msgConnectorEndExpression},
		{"succession_source", "succession s#(1) then k;", msgConnectorEndExpression},
		{"succession_target", "succession first s then k->first;", msgConnectorEndExpression},
		{"bind_right", "bind s.y = k.u[1];", msgBindingEndExpression},
		{"bind_index_then_chain", "bind s.y#(1).value = k.u;", msgBindingEndExpression},
		{"flow_from", "flow f from s.y[1] to k.u;", msgFlowEndExpression},
		{"flow_to", "flow of X from s.y to k.u->first;", msgFlowEndExpression},
		{"flow_index_then_chain", "flow s.y#(1).value to k.u;", msgFlowEndExpression},
		{"flow_unbalanced", "flow s.y#(1 to k.u;", msgFlowEndExpression},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".sysml", []byte(asm+tt.member+rest)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != tt.message {
				t.Fatalf("want exactly one diagnostic %q, got %v", tt.message, p.Diagnostics)
			}
			dump := ast.Dump(root)
			if !strings.Contains(dump, "ErrorNode") {
				t.Fatalf("expected an ErrorNode target:\n%s", dump)
			}
			if !strings.Contains(dump, `name="z"`) {
				t.Errorf("member after the malformed end was not parsed:\n%s", dump)
			}
		})
	}
}

// A whole `#( index )` ending a connector, binding or flow end is the indexed-end
// extension: the end parses clean, with an IndexExpr target over the feature it
// names, in every notation that attaches ends to features. A succession's ends
// name occurrences, so the extension does not reach them (see above).
func TestIndexedEndParsesAsAnEnd(t *testing.T) {
	const asm = "package P { part def Source { port y[2]; } part def Sink { port u; } " +
		"connection def C { end source[1]; end target[1]; } attribute i : Integer = 1; " +
		"part def Asm { part s : Source; part k : Sink; "
	const rest = " part z; } }"
	tests := []struct {
		name   string
		file   string
		member string
		ends   int // IndexExpr ends wanted
	}{
		{"connect_declared", "a.sysml", "connection : C connect [1] s.y#(1) to [1] k.u;", 1},
		{"connect_shorthand", "a.sysml", "connect s.y#(1) to k.u;", 1},
		{"connect_second_end", "a.sysml", "connect s.y to k.u#(1);", 1},
		{"connect_both_ends", "a.sysml", "connect s.y#(1) to k.u#(1);", 2},
		{"connect_nary", "a.sysml", "connect (s.y#(1), k.u);", 1},
		{"connect_expression_index", "a.sysml", "connect s.y#(i + 1) to k.u;", 1},
		{"connect_qualified_index", "a.sysml", "connect s.y#(P::i) to k.u;", 1},
		{"connect_named", "a.sysml", "connection c : C connect s.y#(1) to k.u;", 1},
		{"connect_body", "a.sysml", "connect s.y#(1) to k.u { doc /* d */ }", 1},
		{"interface_shorthand", "a.sysml", "interface s.y#(1) to k.u;", 1},
		{"interface_declared", "a.sysml", "interface : C connect s.y#(1) to k.u;", 1},
		{"allocate_shorthand", "a.sysml", "allocate s.y#(1) to k.u;", 1},
		{"allocation_declared", "a.sysml", "allocation : C allocate s.y#(1) to k.u;", 1},
		{"bind_left", "a.sysml", "bind s.y#(1) = k.u;", 1},
		{"bind_right", "a.sysml", "bind k.u = s.y#(2);", 1},
		{"binding_declared", "a.sysml", "binding b bind s.y#(1) = k.u;", 1},
		{"flow_shorthand", "a.sysml", "flow s.y#(1) to k.u;", 1},
		{"flow_from_to", "a.sysml", "flow f from s.y#(1) to k.u#(1);", 2},
		{"flow_payload", "a.sysml", "flow of X from s.y#(1) to k.u;", 1},
		{"kerml_connector", "a.kerml", "connector c from s.y#(1) to k.u;", 1},
		{"kerml_connector_nary", "a.kerml", "connector (s.y#(1), k.u);", 1},
		{"kerml_binding", "a.kerml", "binding of s.y#(1) = k.u;", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.file, []byte(asm+tt.member+rest)))
			root := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("want no diagnostic, got %v", p.Diagnostics)
			}
			dump := ast.Dump(root)
			if got := strings.Count(dump, "(IndexExpr"); got != tt.ends {
				t.Fatalf("want %d IndexExpr end(s), got %d:\n%s", tt.ends, got, dump)
			}
			if strings.Contains(dump, "ErrorNode") {
				t.Fatalf("unexpected ErrorNode:\n%s", dump)
			}
			if !strings.Contains(dump, `name="z"`) {
				t.Errorf("member after the indexed end was not parsed:\n%s", dump)
			}
		})
	}
}

// An expression assignment target is rejected with its own message, while a
// name or a chain ending in a feature stays accepted (SysML.xtext TargetParameter).
func TestAssignmentTargetMustNameFeature(t *testing.T) {
	const expressionMessage = "an assignment target names a feature or a feature chain, not an expression"
	tests := []struct {
		name     string
		src      string
		wantDiag bool
	}{
		{"name", "action def A { attribute x; assign x := 2; }", false},
		{"qualified", "package P { attribute x; action def A { assign P::x := 2; } }", false},
		{"chain", "action def A { part m { part n { attribute x; } } assign m.n.x := 2; }", false},
		{"indexed_chain", "action def A { part ms[0..*] { attribute x; } assign ms[1].x := 2; }", false},
		{"invocation_chain", "action def A { calc def pick { return : Leaf; } assign pick().x := 2; }", false},
		{"transition_effect", "state def S { attribute x; state a; state b; transition first a do assign x := 1 then b; }", false},
		{"literal", "action def A { assign 1 := 2; }", true},
		{"operator", "action def A { attribute x; assign x + 1 := 2; }", true},
		{"invocation", "action def A { calc def f { return : Integer = 1; } assign f() := 2; }", true},
		{"index", "action def A { attribute xs : Integer[0..*]; assign xs[1] := 2; }", true},
		{"transition_effect_literal", "state def S { state a; state b; transition first a do assign 1 := 1 then b; }", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if !tt.wantDiag {
				if len(p.Diagnostics) != 0 {
					t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
				}
				if strings.Contains(ast.Dump(root), "ErrorNode") {
					t.Fatalf("unexpected ErrorNode:\n%s", ast.Dump(root))
				}
				return
			}
			if len(p.Diagnostics) != 1 || !strings.Contains(p.Diagnostics[0].Message, expressionMessage) {
				t.Fatalf("want exactly the expression-target diagnostic, got %v", p.Diagnostics)
			}
		})
	}
}

// The standard binding forms stay accepted: unqualified, chained, qualified
// and indexed ends (`bind [0..*] base.edges = [0..*] be;` in the Geometry library).
func TestStandardBindingFormsRemainValid(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"simple", "part def D { attribute a; attribute b; bind a = b; }"},
		{"chain", "part def D { part a { attribute x; } attribute b; bind b = a.x; }"},
		{"named_qualified", "package R { part a; } package P { part c; binding b1 bind R::a = c; }"},
		{"indexed_ends", "part def D { part base { part edges[0..*]; } part be[0..*]; bind [0..*] base.edges = [0..*] be; }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if len(p.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			if strings.Contains(ast.Dump(root), "ErrorNode") {
				t.Fatalf("unexpected ErrorNode:\n%s", ast.Dump(root))
			}
		})
	}
}

func TestStandardSuccessionFormsRemainValid(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"implicit_target", "action def A { action a; then a; }"},
		{"implicit_done", "action def A { action a; then done; }"},
		{"explicit_succession", "action def A { action a; action b; succession first a then b; }"},
		{"guarded_succession", "action def A { attribute g = true; action a; action b; succession first a if g then b; }"},
		{"ordinary_done_name", "action def A { attribute done : Boolean; }"},
		{"ordinary_done_state_name", "state def S { state done; }"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := New(source.New(tt.name+".sysml", []byte(tt.src)))
			root := p.ParseFile()
			if root == nil {
				t.Fatal("ParseFile returned nil")
			}
			if len(p.Diagnostics) != 0 {
				t.Fatalf("unexpected diagnostics: %v", p.Diagnostics)
			}
			if strings.Contains(ast.Dump(root), "ErrorNode") {
				t.Fatalf("unexpected ErrorNode:\n%s", ast.Dump(root))
			}
		})
	}
}

func TestUnterminatedCommentIsReported(t *testing.T) {
	for _, src := range []string{
		"part def A;\n/* oops",
		"part def A;\n//* oops",
		"part def A;\n/*/",
		"part def A;\n/* oops\npart def B;\n",
	} {
		p := New(source.New("t.sysml", []byte(src)))
		p.ParseFile()
		found := false
		for _, d := range p.Diagnostics {
			if strings.Contains(d.Message, "unterminated comment") {
				found = true
			}
		}
		if !found {
			t.Errorf("ParseFile(%q) diagnostics = %v, want an unterminated comment reported", src, p.Diagnostics)
		}
	}
	// A closed comment is not reported.
	p := New(source.New("t.sysml", []byte("part def A;\n/* fine */\n//* also fine */\n")))
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Errorf("a closed comment produced %v", p.Diagnostics)
	}
}

// A multiplicity after the feature a connector end references is reported once,
// at the multiplicity, and the end list goes on: the end keeps its reference.
func TestConnectorEndTrailingMultiplicityReportedOnce(t *testing.T) {
	src := "package P { part s { connection c : DC connect ([1] hub ::> h.mainSwitch[1], [1] device ::> d.sensorFeed[0..1]); } }"
	p := New(source.New("t.sysml", []byte(src)))
	p.ParseFile()
	if len(p.Diagnostics) != 2 {
		t.Fatalf("ParseFile(%q) diagnostics = %v, want each trailing multiplicity reported once", src, p.Diagnostics)
	}
	for i, want := range []string{"[1],", "[0..1])"} {
		d := p.Diagnostics[i]
		if !strings.Contains(d.Message, "multiplicity precedes it") || d.Span.Offset != strings.Index(src, want) {
			t.Errorf("diagnostic %d = %v at %d, want the trailing multiplicity reported at %d", i, d.Message, d.Span.Offset, strings.Index(src, want))
		}
	}
}

// A clause after the `terminate` marker that names no occurrence is reported
// once, at the clause, and the usage keeps its marker and its body: the
// recovery skips to the body.
func TestTerminateMarkerClosesTheDeclaration(t *testing.T) {
	for _, clause := range []string{"terminate", ": Brake", "ordered", "= 3"} {
		src := "package P { action def A { first start; then stop; action stop terminate " + clause + " { doc /* d */ } } }"
		p := New(source.New("t.sysml", []byte(src)))
		f := p.ParseFile()
		if len(p.Diagnostics) != 1 || !strings.Contains(p.Diagnostics[0].Message, "only its body follows") {
			t.Errorf("ParseFile(%q) diagnostics = %v, want the clause after 'terminate' reported once", src, p.Diagnostics)
			continue
		}
		if at := p.Diagnostics[0].Span.Offset; at != strings.Index(src, clause+" {") {
			t.Errorf("ParseFile(%q) reports at %d, want the clause at %d", src, at, strings.Index(src, clause+" {"))
		}
		stop := findUsageNamed(f, "stop")
		if stop == nil || !stop.IsTerminate || len(stop.Relationships) != 0 || stop.Value != nil || len(stop.Members) != 1 {
			t.Errorf("ParseFile(%q) = %s, want a terminate usage with only its body", src, ast.Dump(stop))
		}
	}
}

// A string or unrestricted name the file never closes is reported once, at the
// quote that opens it, and is taken to end with its line, so the declarations
// after that line are still in the tree; one that closes on a later line is a
// single literal and no error (KerMLExpressions.xtext:562-566).
func TestUnterminatedLiteralIsReportedOnceAtItsOpeningQuote(t *testing.T) {
	for _, tt := range []struct {
		name, src, want, at string
	}{
		{"string", "package P {\n    attribute s = \"open\n    attribute t = 1;\n}\n", `unterminated string literal: missing closing "`, `"open`},
		{"name", "package P {\n    part def 'A;\n    part def B;\n}\n", "unterminated name: missing closing '", "'A;"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sf := source.New("t.sysml", []byte(tt.src))
			p := New(sf)
			root := p.ParseFile()
			if len(p.Diagnostics) != 1 || p.Diagnostics[0].Message != tt.want {
				t.Fatalf("diagnostics = %v, want exactly %q", p.Diagnostics, tt.want)
			}
			if got := sf.Text(p.Diagnostics[0].Span); got != tt.at {
				t.Fatalf("diagnostic over %q, want the opening quote through the end of its line %q", got, tt.at)
			}
			members := root.Members[0].(*ast.Membership).Member.(*ast.Package).Members
			if len(members) != 2 {
				t.Fatalf("got %d members after the unterminated literal, want both declarations read:\n%s", len(members), ast.Dump(root))
			}
		})
	}
	src := "package P {\n    attribute s = \"line one\n    line two\";\n    part def 'multi\nline';\n}\n"
	p := New(source.New("t.sysml", []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("literals closing on a later line reported: %v", p.Diagnostics)
	}
	dump := ast.Dump(root)
	for _, want := range []string{`value="\"line one\n    line two\""`, `name="multi\nline"`} {
		if !strings.Contains(dump, want) {
			t.Fatalf("tree lacks %s:\n%s", want, dump)
		}
	}
}

// `terminate` after the specializations that follow a multiplicity still closes
// the declaration (SysML.xtext TerminateNode): one usage, no statement member.
func TestTerminateMarkerFollowsTrailingSpecialization(t *testing.T) {
	for _, decl := range []string{
		"action n[1] : T terminate;",
		"action n[1] :> base terminate;",
		"action n : T[1] :> base terminate;",
		"action n[1] ordered : T terminate;",
		"action n[1] : T terminate base;",
		"action n[1] : T terminate base { doc /* d */ }",
	} {
		src := "package P { action def T; action def A { action base; " + decl + " } }"
		p := New(source.New("t.sysml", []byte(src)))
		f := p.ParseFile()
		if len(p.Diagnostics) != 0 {
			t.Errorf("ParseFile(%q) diagnostics = %v, want none", src, p.Diagnostics)
			continue
		}
		n := findUsageNamed(f, "n")
		if n == nil || !n.IsTerminate || n.IsActionNode || len(n.Relationships) == 0 {
			t.Errorf("ParseFile(%q) = %s, want one terminate usage keeping its specializations", src, ast.Dump(n))
			continue
		}
		if wantTarget := strings.Contains(decl, "terminate base"); (n.Terminates != nil) != wantTarget {
			t.Errorf("ParseFile(%q) terminated occurrence = %v, want stated: %v", src, n.Terminates, wantTarget)
		}
		for _, m := range n.Members {
			if _, ok := m.(*ast.TerminateStatement); ok {
				t.Errorf("ParseFile(%q) left a terminate statement member in %s", src, ast.Dump(n))
			}
		}
	}

	// On any other kind the marker is reported once, wherever it stands.
	src := "package P { part def T; part p[1] : T terminate; }"
	p := New(source.New("t.sysml", []byte(src)))
	p.ParseFile()
	if len(p.Diagnostics) != 1 || !strings.Contains(p.Diagnostics[0].Message, "is no terminate action usage") {
		t.Errorf("ParseFile(%q) diagnostics = %v, want the marker on a part usage reported once", src, p.Diagnostics)
	}
}
