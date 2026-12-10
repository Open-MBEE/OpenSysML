package convert

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// impliedSubsettedOf is the qualified names of the features each element of graph that matches
// subsets by an implied Subsetting, one entry per element in the order the graph holds them.
func impliedSubsettedOf(graph *rdf.Graph, matches func(subject rdf.Term) bool) [][]string {
	var out [][]string
	for _, subject := range graph.Subjects() {
		if !matches(subject) {
			continue
		}
		names := []string{}
		for _, relationship := range graph.Objects(subject, rdf.SysML+"ownedRelationship") {
			if rdf.LocalName(graph.Type(relationship)) != "Subsetting" || !graph.BoolValue(relationship, rdf.SysML+"isImplied") {
				continue
			}
			if subsetted, ok := graph.Object(relationship, rdf.SysML+"subsettedFeature"); ok {
				name, _ := graph.Object(subsetted, rdf.SysML+"qualifiedName")
				names = append(names, name.Value)
			}
		}
		out = append(out, names)
	}
	return out
}

// ofMetaclass matches the elements of graph whose metaclass is name.
func ofMetaclass(graph *rdf.Graph, name string) func(rdf.Term) bool {
	return func(subject rdf.Term) bool { return rdf.LocalName(graph.Type(subject)) == name }
}

// Every MetadataUsage subsets Metadata::metadataItems (SysML 8.3.25
// checkMetadataUsageSpecialization), in the prefix spellings as in the keyword one.
func TestPrefixMetadataSubsetsMetadataItems(t *testing.T) {
	for name, model := range map[string]string{
		"annotation in a body": "package P {\n    metadata def M;\n    part def A {\n        @M;\n    }\n}\n",
		"user keyword":         "package P {\n    metadata def M;\n    #M part c;\n}\n",
		"metadata keyword":     "package P {\n    metadata def M;\n    part d {\n        metadata M;\n    }\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			graph := impliedGraph(t, model, Options{IncludeImplied: true})
			usages := impliedSubsettedOf(graph, ofMetaclass(graph, "MetadataUsage"))
			if len(usages) != 1 || !slices.Equal(usages[0], []string{"Metadata::metadataItems"}) {
				t.Errorf("the metadata usage's implied subsettings are %v, want one to Metadata::metadataItems", usages)
			}
		})
	}
}

// An ElementId prefix is a MetadataUsage too, but the output states it as an id: its implied
// Subsetting is left out with it instead of refusing the document.
func TestIdentityAnnotationStatesNoMetadataItemsSubsetting(t *testing.T) {
	const model = "package P {\n    part def A { @IdentityMetadata::ElementId { id = \"shared\"; } }\n}\n"
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	if usages := impliedSubsettedOf(graph, ofMetaclass(graph, "MetadataUsage")); len(usages) != 0 {
		t.Errorf("the identity annotation is written as a metadata usage subsetting %v", usages)
	}
}

// The argument parameter of an invocation whose function does not resolve redefines no parameter, so it
// is a Feature of no other kind and subsets Base::things (KerML 8.3.3.3 checkFeatureSpecialization).
func TestUnresolvedInvocationArgumentSubsetsThings(t *testing.T) {
	const model = "package P {\n    attribute z : ScalarValues::Integer;\n    attribute w = nope(z);\n}\n"
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	arguments := impliedSubsettedOf(graph, func(subject rdf.Term) bool {
		owner, _ := graph.Object(subject, rdf.SysML+"owner")
		direction, _ := graph.Object(subject, rdf.SysML+"direction")
		return rdf.LocalName(graph.Type(owner)) == "InvocationExpression" && direction.Value == "in"
	})
	if len(arguments) != 1 || !slices.Equal(arguments[0], []string{"Base::things"}) {
		t.Errorf("the argument's implied subsettings are %v, want one to Base::things", arguments)
	}
}

// A view a view owns is a composite part of an item, so it subsets Items::Item::subparts beside
// the view's own referential `subviews` (SysML 8.3.11 checkPartUsageSubpartSpecialization).
func TestNestedViewSubsetsSubparts(t *testing.T) {
	const model = "package P {\n    view def V {\n        view sub;\n    }\n}\n"
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	views := impliedSubsettedOf(graph, func(subject rdf.Term) bool {
		name, _ := graph.Object(subject, rdf.SysML+"qualifiedName")
		return name.Value == "P::V::sub"
	})
	if len(views) != 1 || !slices.Equal(views[0], []string{"Views::View::subviews", "Items::Item::subparts"}) {
		t.Errorf("the nested view's implied subsettings are %v, want Views::View::subviews and Items::Item::subparts", views)
	}
}

// A view's `render r;` is composite (SysML 8.2.2.6.2 note 1), so it subsets Items::Item::subparts
// (8.3.11 checkPartUsageSubpartSpecialization).
func TestViewRenderShortFormSubsetsSubparts(t *testing.T) {
	const model = "package P {\n    view def V {\n        render Views::asTreeDiagram;\n    }\n}\n"
	graph := impliedGraph(t, model, Options{IncludeImplied: true})
	renderings := impliedSubsettedOf(graph, func(subject rdf.Term) bool {
		return rdf.LocalName(graph.Type(subject)) == "RenderingUsage" && !graph.BoolValue(subject, rdf.SysML+"isLibraryElement")
	})
	if len(renderings) != 1 || !slices.Equal(renderings[0], []string{"Items::Item::subparts"}) {
		t.Errorf("the render member's implied subsettings are %v, want one to Items::Item::subparts", renderings)
	}
}
