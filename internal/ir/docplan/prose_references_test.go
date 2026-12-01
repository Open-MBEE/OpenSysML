package docplan

import (
	"context"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// proseNames lists the names the links of every prose body of the fixture write,
// each as the document spells it where the reference places it.
func proseNames(t *testing.T, fixture planningFixture) []string {
	t.Helper()
	text := fixture.model.SourceText()
	var names []string
	var walk func(*symbols.Scope)
	walk = func(scope *symbols.Scope) {
		for _, sym := range scope.Declarations() {
			refs, _, _ := ProseReferences(context.Background(), fixture.index, fixture.model, fixture.resolver, sym, text)
			for _, ref := range refs {
				name := ""
				for i, part := range ref.QN.Parts {
					if i > 0 {
						name += "::"
					}
					name += text(fixtureDoc, part.Span)
				}
				names = append(names, name)
			}
		}
		for _, child := range scope.Children() {
			walk(child)
		}
	}
	walk(fixture.index.DocumentRoot(fixtureDoc))
	slices.Sort(names)
	return names
}

// The names a Markdown body links are placed where the document writes them: a
// qualified name, each step of a chain, a value, and the document of a section path.
func TestProseReferencesPlaceMarkdownLinks(t *testing.T) {
	fixture := loadPlanningFixture(t, `
		package Optics { part mirror { attribute mass = 12; part coating; } }
		part def Appendix :> Document {
			attribute redefines title = "Appendix";
			rep language "markdown" /*
			 * # Derivation
			 *
			 * Text.
			 */
		}
		part def Report :> Document {
			attribute redefines title = "Report";
			rep language "markdown" /*
			 * See [mirror](sysml:Optics::mirror), [](sysml:Optics::mirror.coating),
			 * [](sysml:value:Optics::mirror.mass) and [](sysml:Appendix::derivation).
			 */
		}
		part mirror { rep language "markdown" /* [](sysml:Optics::mirror) outside a document */ }
	`)
	want := []string{"Appendix", "Optics::mirror", "Optics::mirror", "Optics::mirror", "coating", "mass"}
	if got := proseNames(t, fixture); !slices.Equal(got, want) {
		t.Errorf("prose references %q, want %q", got, want)
	}
}

// An AsciiDoc macro and cross reference write their target ahead of the label.
func TestProseReferencesPlaceAsciiDocLinks(t *testing.T) {
	useRecordedAsciiDoc(t)
	fixture := loadPlanningFixtureFile(t, "../../doc/docrender/testdata/asciidoc_report.sysml")
	got := proseNames(t, fixture)
	for _, want := range []string{"Optics::mirror", "Optics::mount"} {
		if !slices.Contains(got, want) {
			t.Errorf("prose references %q lack %s", got, want)
		}
	}
}

// TestLinksWriteReadsOnlyLinkDestinations pins that an unread body is taken to link a name
// only where a link's destination writes it, not where its text or a longer name holds it.
func TestLinksWriteReadsOnlyLinkDestinations(t *testing.T) {
	for _, tc := range []struct {
		body, name string
		want       bool
	}{
		{"The mount: [amount](https://example.org/mount) [m](sysml:telescope.amount \"t\")", "mount", false},
		{"[m](sysml:telescope.base) the mount", "mount", false},
		{"[m](sysml:telescope.mount \"t\")", "mount", true},
		{"[m](<sysml:telescope.'a b'.mount> \"t\")", "mount", true},
		{"[m](<sysml:telescope.'a b'> \"t\")", "a b", true},
		{"[m](sysml:value:telescope.mass \"t\")", "mass", true},
		{"[m](sysml:telescope.'the mount')", "mount", false},
		{"sysml:ref[telescope.mount] and more", "mount", true},
		{"sysml:value[telescope.mass,unit]", "mass", true},
		{"<<Demo::mount,the mount>>", "mount", true},
		{"xref:Demo::mount[label]", "mount", true},
		{"link:https://example.org/mount[mount]", "mount", false},
		{"[m](<sysml:telescope.'a\\<b'> \"t\")", "a<b", true},
		{"[m](sysml:telescope.e \"t\") there", "e", true},
		{"[m](sysml:telescope.base \"the e\") there", "e", false},
		{"sysml:ref[ telescope.mount] kbd:[x]", "mount", true},
		{"sysml:value[telescope.mass] kbd:[x]", "value", false},
		{"sysml:ref[value::mount] kbd:[x]", "value", true},
		{"xref:ref[mount] kbd:[x]", "mount", false},
		{"xref:value[mount] kbd:[x]", "value", true},
		{"sysml:value[ref::mass] kbd:[x]", "ref", true},
		{"sysml:value[value::mass] kbd:[x]", "value", true},
		{"[sysml:telescope.base](https://example.org/mount \"Overview\")", "mount", false},
		{"[sysml:telescope.mount](https://example.org/base \"Overview\")", "mount", false},
		{"See sysml:telescope.mount in [m](sysml:telescope.base \"t\")", "mount", false},
		{"[m]: sysml:telescope.mount\n\n[it][m]", "mount", true},
		{"[m](\n  sysml:telescope.mount \"t\")", "mount", true},
		{"[m](sysml:value:telescope.mass \"t\")", "value", false},
		{"[m](sysml:value:telescope.value \"t\")", "value", true},
		{"sysml:ref[telescope . mount, a label]", "mount", true},
		{"sysml:value[ mass] kbd:[x]", "mass", true},
		{"sysml:ref[telescope.base, the mount]", "mount", false},
		{"<< Demo::mount ,the mount>>", "mount", true},
		{"[m](<sysml: telescope.mount> \"t\")", "mount", true},
		{"[m](<sysml:telescope. mount> \"t\")", "mount", true},
		{"[m]( < sysml:value: mass > \"t\")", "mass", true},
		{"[m](<sysml:telescope.base> \"mount\")", "mount", false},
		{"[m](sysml:telescope.base \"the mount\")", "mount", false},
		{"sysml:ref[target=telescope.mount]", "mount", true},
		{"sysml:ref[label=x,target=telescope.mount]", "mount", true},
		{"sysml:ref[\"a,b\",target=telescope.mount]", "mount", true},
		{"sysml:value[label=x, target = \"telescope.mass\"]", "mass", true},
		{"sysml:ref[label=x,telescope.mount]", "mount", false},
		{"sysml:ref[label=the mount,target=telescope.base]", "mount", false},
		{"sysml:ref[telescope.base,text=the mount]", "mount", false},
		{"sysml:ref[telescope.'a,b'.mount]", "mount", true},
		{"sysml:ref[telescope.'a]b']", "a]b", true},
	} {
		if got := LinksWrite(tc.body, tc.name); got != tc.want {
			t.Errorf("LinksWrite(%q, %q) = %v, want %v", tc.body, tc.name, got, tc.want)
		}
	}
}
