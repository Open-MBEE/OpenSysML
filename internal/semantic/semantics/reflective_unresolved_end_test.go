package semantics

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// A connector with an end naming nothing relates the ends that resolved, each at the position it was written
// at: a resolved second end is the target and never the source.
func TestReflectiveConnectorWithUnresolvedEndRelatesResolvedEndsByPosition(t *testing.T) {
	const src = `package P {
		part def Host {
			part a;
			part b;
			part c;
			connection firstOnly connect a to missing;
			connection secondOnly connect missing to b;
			connection neither connect missing to nope;
			connection nary connect (missing, b, c);
			binding bound bind missing = b;
		}
		action def Sequence {
			action a;
			action b;
			succession firstOnly first a then missing;
			succession secondOnly first missing then b;
		}
	}`
	for _, fixture := range reflectiveFixtures(t, "connector-unresolved-end.sysml", source.KindSysML, src) {
		for path, want := range map[string][2][]string{
			"P::Host::firstOnly":      {{"P::Host::a"}, nil},
			"P::Host::secondOnly":     {nil, {"P::Host::b"}},
			"P::Host::neither":        {nil, nil},
			"P::Host::nary":           {nil, {"P::Host::b", "P::Host::c"}},
			"P::Host::bound":          {nil, {"P::Host::b"}},
			"P::Sequence::firstOnly":  {{"P::Sequence::a"}, nil},
			"P::Sequence::secondOnly": {nil, {"P::Sequence::b"}},
		} {
			connector := nestedSym(t, fixture.root, path)
			if connector.Recorded() && connector.Kind == symbols.SymbolSuccessionUsage {
				// A record keeps a succession end naming nothing as it keeps one no element stands for: unanswered.
				continue
			}
			related := append(append([]string(nil), want[0]...), want[1]...)
			assertReflectiveElements(t, fixture.model, connector, "relatedFeature", related...)
			assertReflectiveElements(t, fixture.model, connector, "relatedElement", related...)
			assertReflectiveElements(t, fixture.model, connector, "sourceFeature", want[0]...)
			assertReflectiveElements(t, fixture.model, connector, "source", want[0]...)
			assertReflectiveElements(t, fixture.model, connector, "targetFeature", want[1]...)
			assertReflectiveElements(t, fixture.model, connector, "target", want[1]...)
		}
	}
}
