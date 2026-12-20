package libs

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A satisfy's `by x` is a non-default value on its subject parameter (SysML 8.2.2.21.2
// SatisfactionFeatureValue), and the record of the subject says so.
func TestRecordedSatisfySubjectIsValued(t *testing.T) {
	const name = "satisfy.sysml"
	const text = `package P {
		part def Pod;
		part worker { part a : Pod; }
		requirement def Covers { subject pod : Pod; }
		satisfy requirement bound : Covers by worker.a;
		satisfy requirement unbound : Covers;
	}`
	idx := NewModelIndex()
	root := parser.New(source.New(name, []byte(text))).ParseFile()
	idx.AddDocument(name, root)
	r := resolve.New(idx)
	model := semantics.NewModel(r)
	r.SetModel(model)
	r.ResolveDocument(name, root)

	rec, err := WriteInterface(name, source.KindSysML, idx, r, model, nil, nil)
	if err != nil {
		t.Fatalf("WriteInterface: %v", err)
	}
	recorded, err := symbols.BuildRecorded(rec.Scope, name)
	if err != nil {
		t.Fatalf("BuildRecorded: %v", err)
	}
	ridx := NewModelIndex()
	ridx.AddRecordedDocument(name, source.KindSysML, recorded, nil)

	subjects := func(fqn string) []*symbols.Symbol {
		t.Helper()
		found := ridx.LookupQualified(fqn)
		if len(found) != 1 || found[0].Scope == nil {
			t.Fatalf("%s: %d symbols", fqn, len(found))
		}
		var out []*symbols.Symbol
		for _, member := range found[0].Scope.AnonymousMembers() {
			if member.NodeKind() == symbols.NodeSubject {
				out = append(out, member)
			}
		}
		return out
	}
	bound := subjects("P::bound")
	if len(bound) != 1 {
		t.Fatalf("P::bound records %d subjects, want 1", len(bound))
	}
	if mods := bound[0].Facts.Modifiers; !mods.Has(symbols.ModValued) || mods.Has(symbols.ModDefault) {
		t.Errorf("the `by` subject records valued=%t default=%t, want a non-default value",
			mods.Has(symbols.ModValued), mods.Has(symbols.ModDefault))
	}
	if unbound := subjects("P::unbound"); len(unbound) != 0 {
		t.Errorf("P::unbound records %d subjects, want none", len(unbound))
	}

	// A satisfy in a parsed document reaches the recorded subject as one it redefines.
	const user = "user.sysml"
	userRoot := parser.New(source.New(user, []byte(`package Q {
		private import P::*;
		satisfy bound by worker.a;
	}`))).ParseFile()
	ridx.AddDocument(user, userRoot)
	rr := resolve.New(ridx)
	rmodel := semantics.NewModel(rr)
	rr.SetModel(rmodel)
	rr.ResolveDocument(user, userRoot)
	var redefined []*symbols.Symbol
	for _, satisfy := range ridx.LookupQualified("Q")[0].Scope.AnonymousMembers() {
		if satisfy.Scope == nil {
			continue
		}
		for _, member := range satisfy.Scope.AnonymousMembers() {
			if member.NodeKind() == symbols.NodeSubject {
				redefined = append(redefined, rmodel.AllRedefinedFeatures(member)...)
			}
		}
	}
	if !slices.Contains(redefined, bound[0]) {
		t.Errorf("the satisfy's subject redefines %v, want the recorded subject of P::bound", redefined)
	}
}
