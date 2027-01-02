package lower

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestDeclarationKindsMirrorTheSyntaxTree holds each IR kind to the syntax tree's: the same
// number of kinds, and each converted kind named as the tree names it.
func TestDeclarationKindsMirrorTheSyntaxTree(t *testing.T) {
	t.Parallel()
	for k := ast.DefPart; ; k++ {
		want, got := k.String(), DefinitionKindOf(k).String()
		if want != got {
			t.Errorf("definition kind %d: tree %q, IR %q", k, want, got)
		}
		if want == "unknown" {
			break
		}
	}
	for k := ast.UsagePart; ; k++ {
		want, got := k.String(), UsageKindOf(k).String()
		if want != got {
			t.Errorf("usage kind %d: tree %q, IR %q", k, want, got)
		}
		if want == "unknown" {
			break
		}
	}
	for k := ast.RelTyping; ; k++ {
		want, got := k.String(), RelationshipKindOf(k).String()
		if want != got {
			t.Errorf("relationship kind %d: tree %q, IR %q", k, want, got)
		}
		if want == "unknown" {
			break
		}
	}
	for k := ast.PseudostateChoice; ; k++ {
		want, got := k.String(), PseudostateKindOf(k).String()
		if want != got {
			t.Errorf("pseudostate kind %d: tree %q, IR %q", k, want, got)
		}
		if want == "unknown" {
			break
		}
	}
	directions := map[ast.FeatureDirection]program.Direction{
		ast.DirNone: program.DirNone, ast.DirIn: program.DirIn,
		ast.DirOut: program.DirOut, ast.DirInOut: program.DirInOut,
	}
	for tree, want := range directions {
		if got := DirectionOf(tree); got != want || got.String() != tree.String() {
			t.Errorf("direction %v converts to %v, want %v", tree, got, want)
		}
	}
	portions := map[ast.PortionKind]program.PortionKind{
		ast.PortionNone: program.PortionNone, ast.PortionSnapshot: program.PortionSnapshot,
		ast.PortionTimeslice: program.PortionTimeslice,
	}
	for tree, want := range portions {
		if got := PortionKindOf(tree); got != want {
			t.Errorf("portion %v converts to %v, want %v", tree, got, want)
		}
	}
	spot := map[string]bool{
		"action":   UsageKindOf(ast.UsageAction) == program.UsageAction && DefinitionKindOf(ast.DefAction) == program.DefAction,
		"satisfy":  UsageKindOf(ast.UsageSatisfy) == program.UsageSatisfy,
		"bool":     UsageKindOf(ast.UsageBool) == program.UsageBool && DefinitionKindOf(ast.DefBool) == program.DefBool,
		"subject":  RelationshipKindOf(ast.RelSubject) == program.RelSubject,
		"differ":   RelationshipKindOf(ast.RelDifferences) == program.RelDifferences,
		"redefine": RelationshipKindOf(ast.RelRedefines) == program.RelRedefines,
	}
	for name, ok := range spot {
		if !ok {
			t.Errorf("%s does not convert to its namesake", name)
		}
	}
}
