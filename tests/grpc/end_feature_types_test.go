package grpc_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// endFeatureTypesModel relates typed actions by a succession and by a flow, whose ends state no typing,
// starts at the library's start action, and redefines a library feature that states no typing either.
const endFeatureTypesModel = `package P {
    attribute def Sig;
    action def Focus { out sig : Sig; }
    action def Shoot { in sig : Sig; }
    action def Take {
        action focus : Focus;
        action shoot : Shoot;
        succession sequenced first focus then shoot;
        flow moved from focus.sig to shoot.sig;
        succession opening first start then focus;
    }
    part camera;
    part run : AnalysisRecords::AnalysisRun { ref :>> 'subject' = camera; }
}`

// The end of a succession or of a flow has the types of the feature it relates (KerML 8.3.3.3.4: a feature's
// types include those of the features it subsets), and the export and GetElementProperties answer the same ones.
func TestGRPCEndFeatureTypesFollowTheRelatedFeature(t *testing.T) {
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: endFeatureTypesModel}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	exported, err := convert.Convert("ends.sysml", []byte(endFeatureTypesModel), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatal(err)
	}
	var objects []map[string]any
	if err := json.Unmarshal(exported, &objects); err != nil {
		t.Fatalf("api-json: %v", err)
	}
	byID, byName := map[string]map[string]any{}, map[string]map[string]any{}
	for _, object := range objects {
		id, _ := object["@id"].(string)
		byID[id] = object
		if name, ok := object["qualifiedName"].(string); ok {
			byName[name] = object
		}
	}
	// names is the qualified names of the elements ids reference, which the request for properties gives
	// in place of an id.
	names := func(element, property string) []string {
		var out []string
		for _, id := range apiJSONReferenceIDs(byID[element][property]) {
			if object, exported := byID[id]; exported {
				id, _ = object["qualifiedName"].(string)
			}
			out = append(out, id)
		}
		return out
	}
	for _, tc := range []struct {
		connector string
		types     [][]string // per end, the qualified names of its types
	}{
		{"P::Take::sequenced", [][]string{{"P::Focus"}, {"P::Shoot"}}},
		{"P::Take::moved", [][]string{{"P::Focus"}, {"P::Shoot"}}},
		{"P::Take::opening", [][]string{{"Actions::Action"}, {"P::Focus"}}},
	} {
		connector := byName[tc.connector]
		if connector == nil {
			t.Fatalf("api-json exports no %s", tc.connector)
		}
		ends := apiJSONReferenceIDs(connector["connectorEnd"])
		if len(ends) != len(tc.types) {
			t.Fatalf("%s has %d ends, want %d", tc.connector, len(ends), len(tc.types))
		}
		for i, end := range ends {
			for _, property := range []string{"type", "definition"} {
				if _, stated := byID[end][property]; !stated && property == "definition" {
					continue // the export states no definition for a flow end
				}
				answered := elementPropertyIDs(t, srv, parsed.ModelHash, end, property)
				if !slices.Equal(answered, tc.types[i]) {
					t.Errorf("GetElementProperties %s end %d %s = %v, want %v", tc.connector, i, property, answered, tc.types[i])
				}
				// A library type is exported by reference, so only the model's own are named there.
				if got := names(end, property); strings.HasPrefix(tc.types[i][0], "P::") && !slices.Equal(got, tc.types[i]) {
					t.Errorf("api-json %s end %d %s = %v, want %v", tc.connector, i, property, got, tc.types[i])
				}
			}
		}
	}
	// A redefinition of a library feature with no typing has the type of that feature's kind.
	const subject = "P::run::subject"
	if byName[subject] == nil {
		t.Fatalf("api-json exports no %s", subject)
	}
	for _, property := range []string{"type", "definition"} {
		if got := elementPropertyIDs(t, srv, parsed.ModelHash, subject, property); !slices.Equal(got, []string{"Parts::Part"}) {
			t.Errorf("GetElementProperties %s %s = %v, want [Parts::Part]", subject, property, got)
		}
		if got := len(apiJSONReferenceIDs(byName[subject][property])); got != 1 {
			t.Errorf("api-json %s %s has %d values, want 1", subject, property, got)
		}
	}
}

// A usage semantic metadata makes subset a base feature has that feature's types among its own, the most
// specific of them kept, and the export and GetElementProperties answer the same ones.
func TestGRPCSemanticMetadataBaseFeatureTypes(t *testing.T) {
	const model = `package P {
    private import Metaobjects::SemanticMetadata;
    part def Product;
    part def Reviewed :> Product;
    part reviewed : Reviewed [*];
    part products : Product [*];
    metadata def <review> ReviewMetadata :> SemanticMetadata {
        :>> baseType = reviewed meta SysML::Usage;
    }
    #review part general :> products;
    #review part untyped;
}`
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	exported, err := convert.Convert("metadata.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatal(err)
	}
	var objects []map[string]any
	if err := json.Unmarshal(exported, &objects); err != nil {
		t.Fatalf("api-json: %v", err)
	}
	byID, byName := map[string]map[string]any{}, map[string]map[string]any{}
	for _, object := range objects {
		id, _ := object["@id"].(string)
		byID[id] = object
		if name, ok := object["qualifiedName"].(string); ok {
			byName[name] = object
		}
	}
	want := []string{"P::Reviewed"}
	for _, usage := range []string{"P::general", "P::untyped"} {
		for _, property := range []string{"type", "definition", "partDefinition"} {
			if got := elementPropertyIDs(t, srv, parsed.ModelHash, usage, property); !slices.Equal(got, want) {
				t.Errorf("GetElementProperties %s %s = %v, want %v", usage, property, got, want)
			}
			var got []string
			for _, id := range apiJSONReferenceIDs(byName[usage][property]) {
				name, _ := byID[id]["qualifiedName"].(string)
				got = append(got, name)
			}
			if !slices.Equal(got, want) {
				t.Errorf("api-json %s %s = %v, want %v", usage, property, got, want)
			}
		}
	}
}

// A usage whose subsettings agree on one library type, one through a feature of the model and one through a
// library feature, has that type once, and the export and GetElementProperties both answer it.
func TestGRPCAgreeingSubsettingsKeepTheirType(t *testing.T) {
	const model = `package P {
    part a : Parts::Part;
    part b :> a, Parts::parts;
    part k :> Parts::parts, a;
    item c : Items::Item;
    ref d :> c, Items::items;
    action a1 : Actions::Action;
    action a2 :> a1, Actions::actions;
}`
	srv, err := grpc.NewService(4, "test")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}, Language: "sysml"})
	if err != nil || parsed.GetError() != "" {
		t.Fatalf("ParseFile: %v %s", err, parsed.GetError())
	}
	exported, err := convert.Convert("subsettings.sysml", []byte(model), convert.FormatSysML, convert.FormatAPIJSON)
	if err != nil {
		t.Fatal(err)
	}
	var objects []map[string]any
	if err := json.Unmarshal(exported, &objects); err != nil {
		t.Fatalf("api-json: %v", err)
	}
	byName := map[string]map[string]any{}
	for _, object := range objects {
		if name, ok := object["qualifiedName"].(string); ok {
			byName[name] = object
		}
	}
	for _, tc := range []struct {
		usage, typed string // typed states the library type the usage has
		want         string
	}{
		{"P::b", "P::a", "Parts::Part"},
		{"P::k", "P::a", "Parts::Part"},
		{"P::d", "P::c", "Items::Item"},
		{"P::a2", "P::a1", "Actions::Action"},
	} {
		for _, property := range []string{"type", "definition"} {
			if got := elementPropertyIDs(t, srv, parsed.ModelHash, tc.usage, property); !slices.Equal(got, []string{tc.want}) {
				t.Errorf("GetElementProperties %s %s = %v, want [%s]", tc.usage, property, got, tc.want)
			}
			// A library type is exported by reference, so it is compared with the one the typed usage states.
			want := apiJSONReferenceIDs(byName[tc.typed][property])
			if got := apiJSONReferenceIDs(byName[tc.usage][property]); len(want) != 1 || !slices.Equal(got, want) {
				t.Errorf("api-json %s %s = %v, want %v as %s states", tc.usage, property, got, want, tc.typed)
			}
		}
	}
}
