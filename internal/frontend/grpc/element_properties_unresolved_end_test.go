package grpc

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// unresolvedEndModel gives every connector kind one end that resolves and one that does not;
// Nary keeps two resolved ends around an unresolved one.
const unresolvedEndModel = `package Probe {
	action def NamedTarget { action a; succession s first a then missing; }
	action def NamedSource { action b; succession s first missing then b; }
	action def Unnamed { action a; first a then missing; }
	action def AfterMember { action a; then missing; }
	state def StateThen { state a; then missing; }
	part def Connect { part a; connection c connect a to missing; connect a to missing; }
	part def ConnectSource { part b; connection c connect missing to b; }
	part def Bind { part a; binding n bind a = missing; bind a = missing; }
	part def Flow { part a { out x; } flow a.x to missing.y; }
	part def Nary { part a; part b; connection c connect (a, missing, b); }
}
`

// A connector end whose reference does not resolve contributes no related feature; the resolved
// ends are still answered, and source and target derive from them (KerML 1.1 §8.3.4.5.3).
func TestElementPropertiesAnswerAConnectorsResolvedEnds(t *testing.T) {
	srv := mustNewService(t, 10)
	defer srv.Close()
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
		Source: &pb.ParseFileRequest_Content{Content: unresolvedEndModel},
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
	definitionOf := func(el map[string]any) string {
		for el != nil {
			if name, _ := el["declaredName"].(string); name != "" && fmt.Sprint(el["@type"]) != "Package" {
				if _, isConnector := el["connectorEnd"]; !isConnector {
					return name
				}
			}
			owner, _ := el["owner"].(map[string]any)
			id, _ := owner["@id"].(string)
			el = byID[id]
		}
		return ""
	}
	type ends struct{ source, targets string }
	want := map[string]ends{
		"NamedTarget": {"a", ""}, "NamedSource": {"", "b"}, "Unnamed": {"a", ""}, "AfterMember": {"a", ""},
		"StateThen": {"a", ""}, "Connect": {"a", ""}, "ConnectSource": {"", "b"}, "Bind": {"a", ""},
		"Flow": {"a", ""},
		"Nary": {"a", "b"},
	}
	properties := []string{"relatedFeature", "relatedElement", "sourceFeature", "targetFeature", "source", "target"}
	compared := 0
	for _, el := range elements {
		if _, isConnector := el["connectorEnd"]; !isConnector {
			continue
		}
		id, _ := el["@id"].(string)
		definition := definitionOf(el)
		expected, ok := want[definition]
		if !ok {
			t.Fatalf("connector %s is owned by %q, which the test does not expect", id, definition)
		}
		resp, err := srv.GetElementProperties(context.Background(), &pb.GetElementPropertiesRequest{
			ModelHash: parsed.ModelHash, ElementId: id, Properties: properties,
		})
		if err != nil || resp.Error != "" {
			t.Fatalf("GetElementProperties(%s): %v %s", id, err, resp.Error)
		}
		answered := map[string]string{}
		for _, property := range resp.Properties {
			if property.Unsupported != "" {
				t.Errorf("%s %s.%s is unsupported: %s", definition, el["@type"], property.Name, property.Unsupported)
				continue
			}
			names := ""
			for _, value := range property.Values {
				related := value.GetElement()
				if related == nil {
					t.Errorf("%s %s.%s holds a %T, want elements", definition, el["@type"], property.Name, value.Value)
					continue
				}
				name, _ := byID[related.Id]["declaredName"].(string)
				names += name
			}
			answered[property.Name] = names
		}
		related := expected.source + expected.targets
		for name, wantNames := range map[string]string{
			"relatedFeature": related, "relatedElement": related,
			"sourceFeature": expected.source, "source": expected.source,
			"targetFeature": expected.targets, "target": expected.targets,
		} {
			if got, ok := answered[name]; !ok || got != wantNames {
				t.Errorf("%s %s.%s = %q, want %q", definition, el["@type"], name, got, wantNames)
			}
		}
		compared++
	}
	if compared != 12 {
		t.Fatalf("compared %d connectors, want the twelve of the model", compared)
	}
}

// A succession or connection with an end that names nothing answers the ends that did resolve, each at its own
// position: relatedFeature and relatedElement list them, sourceFeature and source are the first end's alone, and
// targetFeature and target the second's, so `connect missing to b;` has the target b and no source.
func TestElementPropertiesUnresolvedConnectorEndAnswersResolvedEndsByPosition(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def A { action b; action c; first missing; then b; first b then c; first c then gone; succession s first absent then c; }
	action def B { action b; then gone; }
	part def W { part a; part b; connect missing to b; connect a to b; connect a to nope; connect missing to nope; }
	state def S { state s1; state s2; transition t1 first s1 then s2; transition t2 first s1 then nope; transition t3 first nope then s2; }
}`)
	const none, first, second, both = 0, 1, 2, 3
	for _, tc := range []struct {
		owner    string
		resolved []int
	}{
		{"P::A", []int{second, both, first, second}},
		{"P::B", []int{first}},
		{"P::W", []int{second, both, first, none}},
		{"P::S::t1", []int{both}},
		{"P::S::t2", []int{first}},
		{"P::S::t3", []int{second}},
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
			resolved := tc.resolved[i]
			for name, want := range map[string]int{
				"relatedFeature": resolved&first + resolved&second/second, "relatedElement": resolved&first + resolved&second/second,
				"sourceFeature": resolved & first, "source": resolved & first,
				"targetFeature": resolved & second / second, "target": resolved & second / second,
			} {
				property := r.property(connector, name)
				if property.GetUnsupported() != "" || len(property.Values) != want {
					t.Errorf("%s connector %d %s = %v (unsupported %q), want %d answered", tc.owner, i, name, property.Values, property.GetUnsupported(), want)
				}
			}
			if resolved == both {
				continue
			}
			related := r.property(connector, "relatedFeature").Values
			for _, name := range []string{"sourceFeature", "targetFeature", "relatedElement", "source", "target"} {
				for _, value := range r.property(connector, name).Values {
					if len(related) != 1 || value.GetElement().GetId() != related[0].GetElement().GetId() {
						t.Errorf("%s connector %d %s = %v, want its one relatedFeature %v", tc.owner, i, name, value, related)
					}
				}
			}
		}
	}
}

// A succession end attached to a statement no element stands for is not an end naming nothing: the succession's
// end features stay unanswered rather than short, so no later end is read at the wrong position.
func TestElementPropertiesUnrepresentedSuccessionEndIsUnanswered(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def D { first start; then merge again; then decide; if true then again; else a; action a; then done; }
}`)
	answered, unanswered := 0, 0
	for _, member := range r.property("P::D", "ownedMember").Values {
		if member.GetElement().GetMetaclass() != "SuccessionAsUsage" {
			continue
		}
		id := member.GetElement().GetId()
		related := r.property(id, "relatedFeature")
		if related.GetUnsupported() != "" {
			unanswered++
			for _, name := range []string{"sourceFeature", "targetFeature", "relatedElement", "source", "target"} {
				if property := r.property(id, name); property.GetUnsupported() == "" {
					t.Errorf("%s %s = %v though relatedFeature is unanswered", id, name, property.Values)
				}
			}
			continue
		}
		answered++
		if len(related.Values) != 2 {
			t.Errorf("%s relatedFeature = %v, want both ends or unanswered", id, related.Values)
		}
	}
	if answered == 0 || unanswered == 0 {
		t.Fatalf("%d successions answered and %d unanswered, want some of each", answered, unanswered)
	}
}

// A succession after a `perform` with a body leaves a member no element stands for: `source` and `target` are
// unanswered with `relatedFeature`, not read by position from the one end that has an element.
func TestElementPropertiesUnrepresentedSuccessionSourceLeavesSourceAndTargetUnanswered(t *testing.T) {
	r := parseForElementPropertiesWithErrors(t, `package P {
	action advance while t < endTime
		action step {
			perform advanceState { :>> deltaT = dt; }
			then assign t := t + dt;
		} until t >= endPosition;
}`)
	var successions []string
	var collect func(owner string, depth int)
	collect = func(owner string, depth int) {
		for _, member := range r.property(owner, "ownedMember").Values {
			id := member.GetElement().GetId()
			if member.GetElement().GetMetaclass() == "SuccessionAsUsage" {
				successions = append(successions, id)
			} else if depth > 0 {
				collect(id, depth-1)
			}
		}
	}
	collect("P", 3)
	for _, id := range successions {
		if r.property(id, "relatedFeature").GetUnsupported() == "" {
			t.Fatalf("%s relatedFeature is answered: the fixture's source end is represented", id)
		}
		for _, name := range []string{"sourceFeature", "targetFeature", "relatedElement", "source", "target"} {
			if property := r.property(id, name); property.GetUnsupported() == "" {
				t.Errorf("%s %s = %v though relatedFeature is unanswered", id, name, property.Values)
			}
		}
	}
	if len(successions) == 0 {
		t.Fatal("the fixture declares no succession")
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
