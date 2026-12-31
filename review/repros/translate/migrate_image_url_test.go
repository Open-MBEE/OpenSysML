//go:build review_repro

package translate_repro_test

import (
	"os"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// imageLocation resolves a server-relative <img src> against -image-base-url,
// but serverImagePath accepts a protocol-relative reference ("//host/path"):
// url.ResolveReference then replaces the configured host with an arbitrary one.
func TestMigrateImageBaseURLAllowsProtocolRelativeHost(t *testing.T) {
	data, err := os.ReadFile("../../../tests/migrate/testdata/xmi/documents.xmi")
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), `xmi:id="_note_blank_image"/`,
		`xmi:id="_note_blank_image" body="&lt;img src=&quot;//evil.example/x.png&quot;&gt;Figure A"/`, 1)
	doc = strings.Replace(doc, `file="depot.png"`, `file=""`, 1)
	r, err := migrate.MigrateOptions("documents.xmi", []byte(doc), migrate.Options{ImageBaseURL: "https://mms.example.org"})
	if err != nil {
		t.Fatal(err)
	}
	out := string(r.Notation)
	t.Logf("notation contains evil location: %v", strings.Contains(out, "https://evil.example/x.png"))
	if strings.Contains(out, "https://evil.example/x.png") {
		t.Fatalf("protocol-relative image src escaped the configured image base host:\n%s", out)
	}
}
