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
