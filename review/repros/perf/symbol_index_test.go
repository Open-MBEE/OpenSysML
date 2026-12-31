//go:build review_repro

package perfrepros

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// BenchmarkIndexAddSplitPackages adds n documents as one batch into a fresh
// index, with and without a wildcard import in each package. With an import
// the allocation and time growth are super-linear (see README.md).
func BenchmarkIndexAddSplitPackages(b *testing.B) {
	for _, imports := range []bool{false, true} {
		for _, n := range []int{100, 200, 400, 800} {
			roots := make([]*ast.RootNamespace, n)
			scopes := make([]*symbols.Scope, n)
			names := make([]string, n)
			for i := 0; i < n; i++ {
				var sb strings.Builder
				fmt.Fprintf(&sb, "package P%05d {\n", i)
				if imports {
					sb.WriteString("\tprivate import ScalarValues::*;\n")
				}
				sb.WriteString("\tattribute a : Real;\n}\n")
				names[i] = fmt.Sprintf("p%05d.sysml", i)
				roots[i] = parser.New(source.New(names[i], []byte(sb.String()))).ParseFile()
				scopes[i] = symbols.Build(roots[i])
			}
			label := "imports=false"
			if imports {
				label = "imports=true"
			}
			b.Run(fmt.Sprintf("%s/files=%d", label, n), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()
				for iter := 0; iter < b.N; iter++ {
					idx := symbols.NewIndex()
					for i := 0; i < n; i++ {
						idx.AddDocumentScopeWithKind(names[i], roots[i], scopes[i], source.KindSysML)
					}
				}
			})
		}
	}
}

// flatPackageReverse declares n members in reverse lexicographic order, which
// makes the sorted child slice insert at the front for every member.
func flatPackageReverse(n int) []byte {
	var sb strings.Builder
	sb.WriteString("package P {\n")
	for i := n - 1; i >= 0; i-- {
		fmt.Fprintf(&sb, "\tattribute a%05d : Real;\n", i)
	}
	sb.WriteString("}\n")
	return []byte(sb.String())
}

// BenchmarkIndexAddFlatPackage measures indexing one package with n direct
// members; its time has a quadratic term from layer.insertSorted.
func BenchmarkIndexAddFlatPackage(b *testing.B) {
	for _, n := range []int{1000, 2000, 4000, 8000} {
		root := parser.New(source.New("m.sysml", flatPackageReverse(n))).ParseFile()
		scope := symbols.Build(root)
		b.Run(fmt.Sprintf("members=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				idx := symbols.NewIndex()
				idx.AddDocumentScope("m.sysml", root, scope)
			}
		})
	}
}
