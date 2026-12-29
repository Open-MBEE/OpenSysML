//go:build review_repro

package semanticrepro_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func checkMetadataFeatureViolation(t *testing.T, idx *symbols.Index, docName string, kind source.Kind) (string, bool) {
	t.Helper()
	const src = `package P {
		metaclass OnlyUsage { :>> annotatedElement : SysML::MetadataUsage; }
		metaclass W { feature a : ScalarValues::Integer; }
		class C {
			@W {
				@OnlyUsage;
			}
		}
	}`
	p := parser.New(source.New(docName, []byte(src)))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse diagnostics: %v", p.Diagnostics)
	}
	if kind == source.KindUnknown {
		idx.AddDocumentWithKind(docName, root, kind)
	} else {
		idx.AddDocumentWithKind(docName, root, kind)
	}
	idx.ExpandWildcardImports()
	r := resolve.New(idx)
	m := semantics.NewModel(r)
	r.SetModel(m)
	c := idx.LookupQualified("P::C")[0]
	var outer *ast.PrefixMetadata
	for _, member := range c.Decl.(*ast.Usage).Members {
		if mem, ok := member.(*ast.Membership); ok {
			if pm, ok := mem.Member.(*ast.PrefixMetadata); ok {
				outer = pm
			}
		}
	}
	if outer == nil {
		t.Fatal("outer annotation not found")
	}
	body := c.Scope.ChildFor(outer)
	if body == nil || !body.BodyLocal() {
		t.Fatalf("annotation body scope = %v", body)
	}
	inner, _ := outer.Body[0].(*ast.Membership)
	innerPrefix, _ := inner.Member.(*ast.PrefixMetadata)
	if innerPrefix == nil || innerPrefix.Type == nil {
		t.Fatal("inner annotation not found")
	}
	return m.OwnerAnnotatedElementViolation(body, innerPrefix.Type)
}

func TestMetadataFeatureMetaclassUsesDeclaredKerMLForUnknownKindDoc(t *testing.T) {
	load := func(name string) *symbols.Index {
		idx := symbols.NewIndex()
		lib := filepath.Join("..", "..", "..", "internal", "workspace", "libs", "stdlib")
		if err := filepath.WalkDir(lib, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if ext := filepath.Ext(path); ext != ".sysml" && ext != ".kerml" {
				return nil
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			idx.AddDocument(path, parser.New(source.New(path, data)).ParseFile())
			return nil
		}); err != nil {
			t.Fatalf("load stdlib: %v", err)
		}
		return idx
	}
	wantMeta, wantBad := checkMetadataFeatureViolation(t, load("explicit.kerml"), "explicit.kerml", source.KindKerML)
	t.Logf("explicit KerML: violation = %q, %v", wantMeta, wantBad)
	if !wantBad {
		t.Fatalf("sanity check: explicit KerML document should report a violation, got %q, false", wantMeta)
	}
	gotMeta, gotBad := checkMetadataFeatureViolation(t, load("buffer"), "buffer", source.KindUnknown)
	t.Logf("extensionless KerML buffer: violation = %q, %v", gotMeta, gotBad)
	if gotBad != wantBad || gotMeta != wantMeta {
		t.Errorf("extensionless KerML buffer violation = %q, %v; explicit .kerml = %q, %v", gotMeta, gotBad, wantMeta, wantBad)
	}
}
