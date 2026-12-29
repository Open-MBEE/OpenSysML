//go:build review_repro

package semanticrepro_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/suggest"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

func TestSuggestQualifiedScanAndTableAgreePastScanLimit(t *testing.T) {
	var b strings.Builder
	for i := 0; i < 201; i++ {
		fmt.Fprintf(&b, "package A_very_long_package_name_%03d { part def Svc; }\n", i)
	}
	b.WriteString("package Z { part def Svc; }\n")
	p := parser.New(source.New("d.sysml", []byte(b.String())))
	root := p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("parse: %v", p.Diagnostics)
	}
	idx := symbols.NewIndexFromDoc("d.sysml", root)
	table := suggest.NewTable(idx)
	scan := suggest.Qualified(idx, "Svc")
	tab := table.Qualified("Svc")
	t.Logf("scan=%v table=%v", scan, tab)
	if strings.Join(scan, ",") != strings.Join(tab, ",") {
		t.Errorf("suggest.Qualified=%v differs from Table.Qualified=%v", scan, tab)
	}
}
