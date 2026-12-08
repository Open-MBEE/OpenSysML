package apijson

import (
	"os"
	"path/filepath"
	"testing"
)

// A document the writer refuses with its implied relationships included (one of them is of an
// element the output does not write) is compared as written, counted under its own name, and
// keeps the references it resolves in the rest of its root.
func TestRefusedInclusionIsComparedWithoutImplied(t *testing.T) {
	for name, text := range map[string]string{
		"an unresolved filter operand": "package P {\n\tpackage R { import Lib::**[@Nope]; }\n\tpart p : Lib::A;\n}\n",
		"an unresolved succession end": "package P {\n\taction def A { first x then m; merge m; }\n\tpart p : Lib::A;\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			for file, content := range map[string]string{
				"lib.sysml": "package Lib { part def A; }\n", "p.sysml": text,
				"q.sysml": "package Q { part q :> P::p; }\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			ours, err := exportOurs(dir, []string{"lib.sysml", "p.sysml", "q.sysml"}, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			if ours.Unconvertible != 0 || ours.WithoutImplied != 1 || ours.Separate {
				t.Fatalf("unconvertible %d, without implied %d, separate %v", ours.Unconvertible, ours.WithoutImplied, ours.Separate)
			}
			if s := ours.Files["p.sysml"]; s == nil || !s.OursWithoutImplied || s.OursUnconvertible {
				t.Errorf("the file's summary is %+v", s)
			}
			if s := ours.Files["lib.sysml"]; s != nil && s.OursWithoutImplied {
				t.Error("the document that includes its implied relationships is marked too")
			}
			byKey := make(map[string]*element)
			implied := map[string]int{}
			for _, e := range ours.Elements {
				if byKey[e.Key] != nil {
					t.Errorf("%s is kept twice", e.Key)
				}
				byKey[e.Key] = e
				if e.Props["isImplied"] == true {
					implied[e.File]++
				}
			}
			if implied["p.sysml"] != 0 || implied["lib.sysml"] == 0 {
				t.Errorf("implied relationships per file: %v", implied)
			}
			part := byKey["P::p"]
			if part == nil || part.File != "p.sysml" {
				t.Fatalf("the refused document's part is %+v", part)
			}
			if part.Props["isImpliedIncluded"] == true {
				t.Error("an element compared as written states isImpliedIncluded true")
			}
			if byKey["Lib::A"] == nil || byKey["Lib::A"].Props["isImpliedIncluded"] != true {
				t.Errorf("the other document's definition is %+v", byKey["Lib::A"])
			}
			// A document that includes its implied relationships still refers into the refused one.
			subsetted := false
			for key, e := range byKey {
				if e.File == "q.sysml" && e.Type == "Subsetting" && e.Props["isImplied"] != true {
					subsetted = true
					if e.Props["subsettedFeature"] != (ref{Key: "P::p"}) {
						t.Errorf("%s subsets %v, want the refused document's P::p", key, e.Props["subsettedFeature"])
					}
				}
			}
			if !subsetted {
				t.Error("q.sysml keeps no written Subsetting")
			}
		})
	}
}

// A document refused by itself only because it names a declaration of another document of its
// root is not refused with them: it is compared with its implied relationships included.
func TestInclusionRefusedAloneIsRetriedWithItsRoot(t *testing.T) {
	dir := t.TempDir()
	for file, content := range map[string]string{
		"lib.sysml": "package Lib {\n\tmetadata def Safety;\n\tpart def A { @Safety; }\n}\n",
		"p.sysml":   "package P {\n\tpackage R { import Lib::**[@Lib::Safety]; }\n\tpart p : Lib::A;\n}\n",
		"n.sysml":   "package N {\n\tpackage R { import Lib::**[@Nope]; }\n}\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ours, err := exportOurs(dir, []string{"lib.sysml", "n.sysml", "p.sysml"}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ours.Unconvertible != 0 || ours.WithoutImplied != 1 || ours.Separate {
		t.Fatalf("unconvertible %d, without implied %d, separate %v", ours.Unconvertible, ours.WithoutImplied, ours.Separate)
	}
	if s := ours.Files["p.sysml"]; s != nil && s.OursWithoutImplied {
		t.Error("the document that converts with its root is compared without its implied relationships")
	}
	if s := ours.Files["n.sysml"]; s == nil || !s.OursWithoutImplied {
		t.Errorf("the document refused with its root too has the summary %+v", s)
	}
	implied := map[string]int{}
	seen := map[string]bool{}
	for _, e := range ours.Elements {
		if seen[e.Key] {
			t.Errorf("%s is kept twice", e.Key)
		}
		seen[e.Key] = true
		if e.Props["isImplied"] == true {
			implied[e.File]++
		}
		if e.Key == "P::p" && e.Props["isImpliedIncluded"] != true {
			t.Error("P::p does not state isImpliedIncluded true")
		}
	}
	if implied["p.sysml"] == 0 || implied["n.sysml"] != 0 {
		t.Errorf("implied relationships per file: %v", implied)
	}
}
