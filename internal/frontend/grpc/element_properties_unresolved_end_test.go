package grpc

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A succession or connection with an end that does not resolve answers none of relatedFeature,
// sourceFeature and targetFeature, rather than the ends that did resolve. Its Relationship::source stays
// the first end where that one resolves and the second does not.
func TestElementPropertiesUnresolvedConnectorEndIsUnanswered(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def A { action b; action c; first missing; then b; first b then c; first c then gone; succession s first absent then c; }
	action def B { action b; then gone; }
	part def W { part a; part b; connect missing to b; connect a to b; connect a to nope; }
	state def S { state s1; state s2; transition t1 first s1 then s2; transition t2 first s1 then nope; transition t3 first nope then s2; }
}`)
	const none, first, both = 0, 1, 2
	for _, tc := range []struct {
		owner    string
		resolved []int
	}{
		{"P::A", []int{none, both, first, none}},
		{"P::B", []int{first}},
		{"P::W", []int{none, both, first}},
		{"P::S::t1", []int{both}},
		{"P::S::t2", []int{first}},
		{"P::S::t3", []int{none}},
	} {
		var connectors []string
		for _, member := range r.property(tc.owner, "ownedMember").Values {
			if metaclass := member.GetElement().GetMetaclass(); metaclass == "SuccessionAsUsage" || metaclass == "ConnectionUsage" {
				connectors = append(connectors, member.GetElement().GetId())
			}
		}
		if len(connectors) != len(tc.resolved) {
			t.Fatalf("%s owns %d connectors, want %d", tc.owner, len(connectors), len(tc.resolved))
		}
		for i, connector := range connectors {
			for _, name := range []string{"relatedFeature", "sourceFeature", "targetFeature"} {
				property := r.property(connector, name)
				if answered := property.GetUnsupported() == ""; answered != (tc.resolved[i] == both) {
					t.Errorf("%s connector %d %s: answered = %t (%v), want %t", tc.owner, i, name, answered, property.Values, tc.resolved[i] == both)
				}
			}
			source := r.property(connector, "source")
			if answered := source.GetUnsupported() == "" && len(source.Values) == 1; answered != (tc.resolved[i] != none) {
				t.Errorf("%s connector %d source: answered = %t (%v), want %t", tc.owner, i, answered, source.Values, tc.resolved[i] != none)
			}
		}
	}
}

// A `first a then b.c` succession's target end references the chain Feature its ReferenceSubsetting owns, a resolved
// end (KerML 1.0 §8.3.4.5.3): it is answered by the id the export states, not dropped as an end resolving to nothing.
func TestElementPropertiesAnswerAChainedSuccessionTarget(t *testing.T) {
	compareSuccessionsWithExport(t, `package Probe {
	part def Driver { action ready; }
	action def Chained { part driver : Driver; action p; first p then driver.ready; }
}
`, 1, "Feature")
}

// A state body's `then` after an `entry` action leaves the action that member performs: both ends are answered
// as the export states them, for a state and for the done the state inherits (KerML 1.0 §8.3.4.5.3).
func TestElementPropertiesAnswerAnEntrySuccessionsEnds(t *testing.T) {
	compareSuccessionsWithExport(t, `package Probe {
	state def EntryState { entry action e; then s1; state s1; }
	state def EntryDone { entry action e; then done; }
	state def BareEntryDone { entry; then done; }
}
`, 3, "")
}

// compareSuccessionsWithExport parses a model declaring count successions and holds what GetElementProperties
// answers for each one's ends to the api-json export, whose second related feature is of targetType when stated.
func compareSuccessionsWithExport(t *testing.T, model string, count int, targetType string) {
	t.Helper()
	srv := mustNewService(t, 10)
	defer srv.Close()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: model},
	})
	if err != nil {
		t.Fatalf("ParseFile: %v", err)
	}
	converted, err := srv.Convert(context.Background(), &pb.ConvertRequest{
		Source: &pb.ConvertRequest_ModelHash{ModelHash: parsed.ModelHash}, ToFormat: "api-json",
	})
	if err != nil || converted.Error != "" {
		t.Fatalf("Convert: %v %s", err, converted.Error)
	}
	elements, byID := apiJSONElements(t, converted.Content)
	exported := func(value any) []string {
		var ids []string
		switch value := value.(type) {
		case map[string]any:
			ids = append(ids, fmt.Sprint(value["@id"]))
		case []any:
			for _, item := range value {
				ids = append(ids, fmt.Sprint(item.(map[string]any)["@id"]))
			}
		}
		return ids
	}
	compared := 0
	for _, el := range elements {
		if fmt.Sprint(el["@type"]) != "SuccessionAsUsage" {
			continue
		}
		id, _ := el["@id"].(string)
		related := exported(el["relatedFeature"])
		if len(related) != 2 || (targetType != "" && fmt.Sprint(byID[related[1]]["@type"]) != targetType) {
			t.Fatalf("the export relates %v, want a source and a target %s", related, targetType)
		}
		resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
			ModelHash: parsed.ModelHash, ElementId: id,
			Properties: []string{"relatedFeature", "relatedElement", "sourceFeature", "targetFeature", "source", "target"},
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("GetElementProperties(%s): %v %s", id, err, resp.Error)
		}
		for _, property := range resp.Properties {
			if property.Unsupported != "" {
				t.Errorf("%s is unsupported: %s", property.Name, property.Unsupported)
				continue
			}
			var answered []string
			for _, value := range property.Values {
				if related := value.GetElement(); related != nil {
					answered = append(answered, related.Id)
				}
			}
			if want := exported(el[property.Name]); fmt.Sprint(answered) != fmt.Sprint(want) {
				t.Errorf("%s = %v, want %v as exported", property.Name, answered, want)
			}
		}
		compared++
	}
	if compared != count {
		t.Fatalf("compared %d successions, want the %d of the model", compared, count)
	}
}
