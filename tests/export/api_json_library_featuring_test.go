package export_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// interchangeElementsWithLibrary writes a model's interchange API JSON against the standard library
// with one more library file beside it.
func interchangeElementsWithLibrary(t *testing.T, libraryFile, library, modelFile, model string) []map[string]any {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "internal", "workspace", "libs", "stdlib"))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Domain Libraries", libraryFile), []byte(library), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(libs.LibraryPathEnvVar, dir)
	graph, err := convert.ModelGraph([]convert.Input{{Name: modelFile, Data: []byte(model)}}, convert.Options{ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	document, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{Interchange: true})
	if err != nil {
		t.Fatal(err)
	}
	var elements []map[string]any
	if err := json.Unmarshal(document, &elements); err != nil {
		t.Fatal(err)
	}
	return elements
}

// TestAPIJSONReadOfAFeaturedLibraryFeatureIsNotModelLevelEvaluable pins that an expression reading a
// library feature declared `featured by` a type is not model-level evaluable (KerML 8.3.4.8.5).
func TestAPIJSONReadOfAFeaturedLibraryFeatureIsNotModelLevelEvaluable(t *testing.T) {
	elements := interchangeElementsWithLibrary(t, "UserLib.kerml",
		"standard library package UserLib { classifier C; feature f : ScalarValues::Integer featured by C; }\n",
		"m.kerml",
		"package P { metaclass M { feature v : ScalarValues::Integer; }\n"+
			"classifier D :> UserLib::C { feature x = UserLib::f; metadata M { :>> v = UserLib::f; } } }\n")
	reads := 0
	for _, element := range elements {
		if element["@type"] != "FeatureReferenceExpression" {
			continue
		}
		reads++
		if evaluable, stated := element["isModelLevelEvaluable"]; !stated || evaluable != false {
			t.Errorf("a read of UserLib::f states isModelLevelEvaluable %v (stated %v), want false", evaluable, stated)
		}
	}
	if reads != 2 {
		t.Fatalf("%d FeatureReferenceExpressions, want 2", reads)
	}
}

// TestAPIJSONLeavesOutVerifiedRequirementsOfAnInheritedLibraryObjective pins the limit that a
// requirement an inherited library objective verifies is not resolved: the property is left out, not
// stated as an empty list.
func TestAPIJSONLeavesOutVerifiedRequirementsOfAnInheritedLibraryObjective(t *testing.T) {
	elements := interchangeElementsWithLibrary(t, "VerifyLib.sysml",
		"standard library package VerifyLib { requirement req1; verification def BaseV { objective obj { verify req1; } } }\n",
		"m.sysml", "package P { verification def V :> VerifyLib::BaseV; }\n")
	for _, element := range elements {
		if element["qualifiedName"] != "P::V" {
			continue
		}
		if objective, _ := element["objectiveRequirement"].(map[string]any); objective["@id"] == nil {
			t.Errorf("P::V states objectiveRequirement %v, want the inherited VerifyLib::BaseV::obj", element["objectiveRequirement"])
		}
		if verified, stated := element["verifiedRequirement"]; stated {
			t.Errorf("P::V states verifiedRequirement %v, want it left out", verified)
		}
		return
	}
	t.Fatal("no element P::V")
}
