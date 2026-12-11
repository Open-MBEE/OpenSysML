package migrate

import (
	"fmt"
	"os"
	"reflect"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

func TestLibraryClassificationOwnership(t *testing.T) {
	for _, tc := range []struct {
		name, kind, namespace, marker        string
		root, sibling, ancestorLibrary, want bool
	}{
		{name: "ordinary model", kind: "Model"},
		{name: "nested library-like package", kind: "Package"},
		{name: "standalone library-like package", kind: "Package", root: true},
		{name: "library beside user model", kind: "Package", root: true, sibling: true, want: true},
		{name: "model with library name", kind: "Model", root: true, sibling: true},
		{name: "standard profile", kind: "Profile", namespace: "http://www.omg.org/spec/SysML/20181001/SysML", want: true},
		{name: "user profile", kind: "Profile", namespace: "http://example.org/custom"},
		{name: "user profile inside library", kind: "Profile", namespace: "http://example.org/custom", ancestorLibrary: true, want: true},
		{name: "marked library", kind: "Package", marker: "ModelLibrary", want: true},
		{name: "auxiliary library", kind: "Package", marker: "auxiliaryResource", want: true},
		{name: "user profile marked library", kind: "Profile", namespace: "http://example.org/custom", marker: "ModelLibrary"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent := &sysmlv1.Element{ID: "parent", Type: "Model", Name: "User"}
			if tc.ancestorLibrary {
				parent.Stereotypes = []*sysmlv1.Stereotype{{Name: "ModelLibrary", Namespace: "http://www.omg.org/spec/SysML/20181001/SysML"}}
			}
			owner := &sysmlv1.Element{ID: "owner", Type: tc.kind, Name: "PrimitiveTypes", Attrs: map[string]string{"URI": tc.namespace}}
			if tc.kind == "Profile" {
				owner.Name = "Custom"
			}
			if !tc.root {
				owner.Parent = parent
			}
			if tc.marker != "" {
				owner.Stereotypes = []*sysmlv1.Stereotype{{Name: tc.marker, Namespace: "http://www.omg.org/spec/SysML/20181001/SysML"}}
			}
			nested := &sysmlv1.Element{ID: "nested", Type: "Package", Parent: owner}
			leaf := &sysmlv1.Element{ID: "leaf", Type: "Class", Parent: nested}
			roots := []*sysmlv1.Element{owner}
			if !tc.root {
				roots = []*sysmlv1.Element{parent}
			} else if tc.sibling {
				roots = append(roots, parent)
			}
			m := &migration{model: &sysmlv1.Model{Roots: roots}, userProfiles: map[*sysmlv1.Element]bool{}}
			if got := m.isLibrary(parent); got != tc.ancestorLibrary {
				t.Fatalf("parent classification = %v", got)
			}
			for _, element := range []*sysmlv1.Element{leaf, nested, owner, leaf} {
				if got := m.isLibrary(element); got != tc.want {
					t.Fatalf("%s: got %v, want %v", element.ID, got, tc.want)
				}
				if got, ok := m.libraries[element]; !ok || got != tc.want {
					t.Fatalf("classification not cached for %s: %v, %v", element.ID, got, ok)
				}
			}
			if m.isLibrary(nil) {
				t.Fatal("nil element classified as library")
			}
		})
	}
}

func TestLibraryClassificationIndependentMigrations(t *testing.T) {
	var inputs [][]byte
	for _, name := range []string{"bundled_library", "user_library", "org_profile"} {
		data, err := os.ReadFile("../../../tests/migrate/testdata/xmi/" + name + ".xmi")
		if err != nil {
			t.Fatal(err)
		}
		inputs = append(inputs, data)
	}
	var first []*Result
	for _, data := range inputs {
		result, err := Migrate("model.xmi", data)
		if err != nil {
			t.Fatal(err)
		}
		first = append(first, result)
	}
	for i := len(inputs) - 1; i >= 0; i-- {
		result, err := Migrate("model.xmi", inputs[i])
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(result, first[i]) {
			t.Fatalf("migration %d changed after migrating other models", i)
		}
	}
}

func BenchmarkLibraryClassificationDepth(b *testing.B) {
	for _, depth := range []int{1, 32, 256} {
		b.Run(fmt.Sprint(depth), func(b *testing.B) {
			root := &sysmlv1.Element{Type: "Model", Name: "User"}
			leaf := root
			for range depth {
				leaf = &sysmlv1.Element{Type: "Package", Parent: leaf}
			}
			m := &migration{model: &sysmlv1.Model{Roots: []*sysmlv1.Element{root}}, userProfiles: map[*sysmlv1.Element]bool{}}
			m.isLibrary(leaf)
			b.ReportAllocs()
			b.ResetTimer()
			for b.Loop() {
				if m.isLibrary(leaf) {
					b.Fatal("ordinary model classified as library")
				}
			}
		})
	}
}
