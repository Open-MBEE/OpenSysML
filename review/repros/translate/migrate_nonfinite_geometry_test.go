//go:build review_repro

package translate_repro_test

import (
	"archive/zip"
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// sysmlv1's stream geometry parser uses strconv.ParseFloat, which accepts
// "NaN" and "+Inf"; unlike mtip.number it does not reject non-finite bounds,
// and migrate.layoutNumber formats them straight into SysML attribute values.
func TestMigrateNonFiniteStreamGeometry(t *testing.T) {
	data, err := os.ReadFile("../../../tests/migrate/testdata/xmi/figures.xmi")
	if err != nil {
		t.Fatal(err)
	}
	const stream = `<mdOwnedViews xmlns:xmi="http://www.omg.org/spec/XMI/20131001">
  <mdElement elementClass="Class" xmi:id="_sym_bad">
    <elementID xmi:idref="_blk_tank"/>
    <geometry>NaN, +Inf, 10, 10</geometry>
  </mdElement>
</mdOwnedViews>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	entries := map[string][]byte{
		"com.nomagic.ci.metamodel.project":      []byte(`<?xml version="1.0"?><project/>`),
		"com.nomagic.magicdraw.uml_model.model": data,
		"BINARY-blank":                          []byte(stream),
	}
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := migrate.Migrate("figures.mdzip", buf.Bytes())
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	out := string(r.Notation)
	if strings.Contains(out, "NaN") || strings.Contains(out, "+Inf") {
		idx := strings.Index(out, "NaN")
		if idx < 0 {
			idx = strings.Index(out, "+Inf")
		}
		t.Fatalf("non-finite geometry written into SysML notation near %q", out[max(0, idx-80):min(len(out), idx+120)])
	}
	p := parser.New(source.New("out.sysml", r.Notation))
	p.ParseFile()
	if len(p.Diagnostics) != 0 {
		t.Fatalf("migrated notation does not parse: %v", p.Diagnostics)
	}
}
