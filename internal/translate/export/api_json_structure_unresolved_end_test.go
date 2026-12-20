package export

import "testing"

// The graph structure answers a connector's resolved ends when another end names nothing, as the symbol structure
// does (KerML 8.3.4.5.3), for every connector kind.
func TestGraphStructureAnswersAConnectorsResolvedEnds(t *testing.T) {
	connector := []string{"Connector::relatedFeature", "Connector::sourceFeature", "Connector::targetFeature"}
	relationship := []string{"Relationship::relatedElement", "Relationship::source", "Relationship::target"}
	for _, test := range []struct {
		name, model string
		properties  []string
	}{
		{"connectors", `package Probe {
    action def NamedTarget { action a; succession s first a then missing; }
    action def NamedSource { action b; succession s first missing then b; }
    action def Unnamed { action a; first a then missing; }
    part def Connect { part a; connection c connect a to missing; connect a to missing; }
    part def ConnectSource { part b; connection c connect missing to b; }
    part def Bind { part a; binding n bind a = missing; bind a = missing; }
    part def Nary { part a; part b; connection c connect (a, missing, b); }
}`, append(connector, relationship...)},
		// A flow end's own feature redefines the unresolved name, a relationship the two structures answer apart.
		{"flow", `package Probe {
    part def Flow { part a { out x; } flow a.x to missing.y; }
}`, connector},
	} {
		t.Run(test.name, func(t *testing.T) {
			diff, ok := differentialOf("probe.sysml", []byte(test.model))
			if !ok {
				t.Fatal("the model did not convert")
			}
			for _, property := range test.properties {
				counts := diff.counts[property]
				if counts == nil || counts.equal == 0 {
					t.Errorf("%s: no element compared equal", property)
					continue
				}
				if counts.extra != 0 || counts.missing != 0 || counts.different != 0 {
					t.Errorf("%s: %d answered by the symbol structure only, %d by the graph structure only, %d different",
						property, counts.extra, counts.missing, counts.different)
					for _, sample := range diff.samples[property] {
						t.Logf("  %s", sample)
					}
				}
			}
		})
	}
}
