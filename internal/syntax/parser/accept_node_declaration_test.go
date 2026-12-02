package parser

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// TestAcceptNodeUsageDeclaration covers the declaration an accept node states
// before `accept` (SysML.xtext AcceptNodeDeclaration: `ActionNodeUsageDeclaration?
// 'accept'`, whose UsageDeclaration is a FeatureDeclaration): a typing, a
// multiplicity and specializations, with or without a name.
func TestAcceptNodeUsageDeclaration(t *testing.T) {
	cases := []struct {
		name, stmt string
		wantName   string
		wantRels   []ast.RelationshipKind
		wantMult   bool
	}{
		{"typing", "action n : T accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, false},
		{"defined by", "action n defined by T accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, false},
		{"two typings", "action n : T, Base accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping, ast.RelTyping}, false},
		{"multiplicity", "action n[1] accept sig : Sig;", "n", nil, true},
		{"typing then multiplicity", "action n : T[1] accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, true},
		{"multiplicity then typing", "action n [2] : T accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, true},
		{"ordered nonunique", "action n[0..*] ordered nonunique accept sig : Sig;", "n", nil, true},
		{"subsetting", "action n :> base accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelSubsets}, false},
		{"subsets keyword", "action n subsets base accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelSubsets}, false},
		{"redefinition", "action n :>> base accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelRedefines}, false},
		{"references", "action n references base accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelReferences}, false},
		{"typing and subsetting", "action n : T :> base accept sig : Sig via pt;", "n", []ast.RelationshipKind{ast.RelTyping, ast.RelSubsets, ast.RelVia}, false},
		{"unnamed typing", "action : T accept sig : Sig;", "", []ast.RelationshipKind{ast.RelTyping}, false},
		{"unnamed redefinition", "action :>> base accept sig : Sig;", "", []ast.RelationshipKind{ast.RelRedefines}, false},
		{"body", "action n : T accept sig : Sig { action inner; }", "n", []ast.RelationshipKind{ast.RelTyping}, false},
		{"prefix metadata", "#M action n : T accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, false},
		{"visibility", "private action n : T accept sig : Sig;", "n", []ast.RelationshipKind{ast.RelTyping}, false},
		{"bare type payload", "action n : T[1] :> base accept Sig;", "n", []ast.RelationshipKind{ast.RelTyping, ast.RelSubsets}, true},
		{"trigger payload", "action n : T accept after 5[SI::s];", "n", []ast.RelationshipKind{ast.RelTyping}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := New(source.New("test", []byte("package P {\n\taction def A {\n\t\t"+tc.stmt+"\n\t}\n}")))
			file := p.ParseFile()
			if len(p.Diagnostics) != 0 {
				t.Fatalf("expected no diagnostics, got %v", p.Diagnostics)
			}
			def := file.Members[0].(*ast.Membership).Member.(*ast.Package).Members[0].(*ast.Membership).Member.(*ast.Definition)
			if len(def.Members) != 1 {
				t.Fatalf("expected one accept node, got %d members", len(def.Members))
			}
			node, ok := def.Members[0].(*ast.Membership).Member.(*ast.Usage)
			if !ok {
				t.Fatalf("expected an action usage, got %T", def.Members[0].(*ast.Membership).Member)
			}
			if node.Kind != ast.UsageAction || node.Ident.Name != tc.wantName {
				t.Errorf("node is %v %q, want an action %q", node.Kind, node.Ident.Name, tc.wantName)
			}
			var rels []ast.RelationshipKind
			for _, r := range node.Relationships {
				rels = append(rels, r.Kind)
			}
			if len(rels) != len(tc.wantRels) {
				t.Fatalf("relationships %v, want %v", rels, tc.wantRels)
			}
			for i := range rels {
				if rels[i] != tc.wantRels[i] {
					t.Fatalf("relationships %v, want %v", rels, tc.wantRels)
				}
			}
			if (node.Multiplicity != nil) != tc.wantMult {
				t.Errorf("multiplicity present = %v, want %v", node.Multiplicity != nil, tc.wantMult)
			}
			if len(node.Members) == 0 {
				t.Fatal("accept node has no payload parameter")
			}
			payload, ok := node.Members[0].(*ast.Membership).Member.(*ast.Usage)
			if !ok || !payload.IsAccept {
				t.Fatalf("first member is not the accept payload: %T", node.Members[0].(*ast.Membership).Member)
			}
		})
	}
}

// TestAcceptNodeUsageDeclarationPositions covers the typed accept node as the
// target of a succession and as a state's entry action.
func TestAcceptNodeUsageDeclarationPositions(t *testing.T) {
	for _, src := range []string{
		"package P { action def A { action a; then action n : T accept sig : Sig; then action m[1] :> a accept sig : Sig; } }",
		"package P { state def S { state s { entry action e : T accept sig : Sig; } } }",
	} {
		p := New(source.New("test", []byte(src)))
		p.ParseFile()
		if len(p.Diagnostics) != 0 {
			t.Errorf("%s\nexpected no diagnostics, got %v", src, p.Diagnostics)
		}
	}
}

// TestActionDeclarationNotAnAcceptNode keeps the declarations the accept
// lookahead scans past, and must not claim, as they were.
func TestActionDeclarationNotAnAcceptNode(t *testing.T) {
	p := New(source.New("test", []byte(`package P {
		action def A {
			action n : T;
			action m : T[1] { accept sig : Sig; }
			action k : T = other;
			accept sig : Sig;
		}
	}`)))
	file := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %v", p.Diagnostics)
	}
	def := file.Members[0].(*ast.Membership).Member.(*ast.Package).Members[0].(*ast.Membership).Member.(*ast.Definition)
	if len(def.Members) != 4 {
		t.Fatalf("expected four members, got %d", len(def.Members))
	}
	for i, name := range []string{"n", "m", "k"} {
		u := def.Members[i].(*ast.Membership).Member.(*ast.Usage)
		if u.Ident.Name != name {
			t.Errorf("member %d is %q, want %q", i, u.Ident.Name, name)
		}
		for _, m := range u.Members {
			if pm, ok := m.(*ast.Membership); ok && i != 1 {
				if pu, ok := pm.Member.(*ast.Usage); ok && pu.IsAccept {
					t.Errorf("declaration %q was read as an accept node", name)
				}
			}
		}
	}
}
