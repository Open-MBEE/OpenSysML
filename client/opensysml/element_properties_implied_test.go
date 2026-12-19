package opensysml_test

import (
	"context"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

// A transition's succession refers to its source through an implied ReferenceSubsetting
// (SysML checkTransitionUsageSuccessionSourceSpecialization), which its source end owns only in
// the model read with its implied relationships included (KerML 8.3.2.1).
func TestElementPropertiesIncludingImpliedReadsASuccessionSourceEnd(t *testing.T) {
	for name, client := range elementPropertiesClients(t) {
		t.Run(name, func(t *testing.T) { impliedSuccessionSourceEnd(t, client) })
	}
}

func impliedSuccessionSourceEnd(t *testing.T, client opensysml.Client) {
	ctx := context.Background()
	model := parse(t, client, `package P {
	attribute def Sig;
	state def Machine { state s1; state s2; transition t first s1 accept Sig then s2; }
}`)
	for label, tc := range map[string]struct {
		read func(element string, properties ...string) (*opensysml.ElementProperties, error)
		want []string
	}{
		"stated": {func(element string, properties ...string) (*opensysml.ElementProperties, error) {
			return client.ElementProperties(ctx, model, element, properties...)
		}, []string{"", "P::Machine::s2"}},
		"implied included": {func(element string, properties ...string) (*opensysml.ElementProperties, error) {
			return client.ElementPropertiesIncludingImplied(ctx, model, element, properties...)
		}, []string{"P::Machine::s1", "P::Machine::s2"}},
		// The transition is the only element read by name: every other is the id of an answer.
		"implied included by stated kind": {func(element string, properties ...string) (*opensysml.ElementProperties, error) {
			if element == "P::Machine::t" {
				return client.ElementPropertiesByNameIncludingImplied(ctx, model, element, properties...)
			}
			return client.ElementPropertiesByIDIncludingImplied(ctx, model, element, properties...)
		}, []string{"P::Machine::s1", "P::Machine::s2"}},
	} {
		t.Run(label, func(t *testing.T) {
			property := func(element, name string) *opensysml.ElementProperty {
				t.Helper()
				read, err := tc.read(element, name)
				if err != nil {
					t.Fatalf("%s.%s: %v", element, name, err)
				}
				return read.Property(name)
			}
			succession := property("P::Machine::t", "succession").Elements()
			if len(succession) != 1 {
				t.Fatalf("t.succession = %v, want one", succession)
			}
			var got []string
			for _, end := range property(succession[0].ID, "connectorEnd").Elements() {
				referenced := ""
				for _, subsetting := range property(end.ID, "ownedReferenceSubsetting").Elements() {
					for _, feature := range property(subsetting.ID, "referencedFeature").Elements() {
						referenced = feature.QualifiedName
					}
				}
				got = append(got, referenced)
			}
			if len(got) != len(tc.want) || got[0] != tc.want[0] || got[1] != tc.want[1] {
				t.Errorf("the succession's ends reference %q, want %q", got, tc.want)
			}
		})
	}
}
