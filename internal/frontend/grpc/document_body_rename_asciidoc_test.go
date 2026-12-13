package grpc

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
)

// asciiDocRename is one case of asciiDocFollowed: id names it in a failure.
type asciiDocRename struct {
	id, model, target, newName, next string
	links                            int
}

// asciiDocFollowed renames c.target in c.model, which must be accepted, then renames the
// result's c.next to zz9 and reports whether each of c.links links follows.
func asciiDocFollowed(t *testing.T, srv *Service, c asciiDocRename) {
	t.Helper()
	id, model, target, newName, next, links := c.id, c.model, c.target, c.newName, c.next, c.links
	resp := applyEdits(t, srv, mustParsedSources(t, srv, "report.sysml", model), renameOp(target, newName))
	if resp.Error != "" {
		t.Errorf("%s: renaming %s to %s is refused: (%s) %q", id, target, newName, resp.Failure, resp.Error)
		return
	}
	again := applyEdits(t, srv, mustParsedSources(t, srv, "report.sysml", resp.Documents[0].Content), renameOp(next, "zz9"))
	if again.Error != "" {
		t.Errorf("%s: after %s to %s, renaming %s is refused: (%s) %q", id, target, newName, next, again.Failure, again.Error)
		return
	}
	content := again.Documents[0].Content
	if got := strings.Count(content[strings.Index(content, "/*"):], "zz9"); got != links {
		t.Errorf("%s: %d of %d links follow %s then zz9: %s", id, got, links, newName, content[strings.Index(content, "/*"):])
	}
}

// TestApplyEditsRenameFollowsAnAsciiDocLinkToANameItsOpeningSpells renames a linked
// feature to a name the link's own opening writes, as `m` in `sysml:ref[`.
func TestApplyEditsRenameFollowsAnAsciiDocLinkToANameItsOpeningSpells(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	forms := []string{
		"sysml:ref[mass]", "sysml:ref[mass,the mass]", `sysml:ref["mass"]`, "sysml:ref[ mass]",
		"sysml:value[mass]", `sysml:value["mass"]`, "<<mass>>", "<<mass,it>>", "xref:mass[it]",
	}
	for _, form := range forms {
		model := strings.Replace(asciiDocRenameModel(form), "part overview;", "part overview; attribute mass = 5;", 1)
		for _, name := range []string{"m", "s", "x", "lue", "sysml", "weight"} {
			asciiDocFollowed(t, srv, asciiDocRename{id: form, model: model, target: "Demo::mass", newName: name, next: "Demo::" + name, links: 1})
		}
	}
}

// TestApplyEditsRenameFollowsAnAsciiDocLinkBesideSubstitutedProse renames through each link form
// after prose the converter rewrites or that spells the link; the markup tests table the rest.
func TestApplyEditsRenameFollowsAnAsciiDocLinkBesideSubstitutedProse(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	prose := []string{"(C)", "wait... pkg::mount", "+sysml:ref[pkg::mount]+ <- +<<pkg::mount>>+"}
	renames := [][3]string{{"pkg", "other", "other::mount"}, {"pkg::mount", "'©'", "pkg::'©'"}, {"pkg::mount", "'…'", "pkg::'…'"}}
	for name, form := range asciiDocLinkForms {
		link := fmt.Sprintf(form, "pkg::mount")
		for _, words := range prose {
			model := asciiDocRenameModel(words + " " + link)
			for _, rename := range renames {
				asciiDocFollowed(t, srv, asciiDocRename{id: name + " after " + words, model: model, target: rename[0], newName: rename[1], next: rename[2], links: 1})
			}
		}
	}
}

// TestApplyEditsReadsAnAsciiDocLinkAfterProseSpellingItWithAReference parses and renames a link
// to a name written with `>` after prose that writes the same name with `&gt;`.
func TestApplyEditsReadsAnAsciiDocLinkAfterProseSpellingItWithAReference(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	for name, form := range asciiDocLinkForms {
		for _, spelled := range [][2]string{{"pkg::'a&gt;b'", "pkg::'a>b'"}, {"pkg::'a>b'", "pkg::'a&gt;b'"}} {
			link := fmt.Sprintf(form, spelled[1])
			model := strings.Replace(asciiDocRenameModel(spelled[0]+" "+link), "part mount;", "part "+strings.TrimPrefix(spelled[1], "pkg::")+";", 1)
			parsed, err := srv.ParseSources(t.Context(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)})
			if err != nil {
				t.Fatal(err)
			}
			if len(parsed.Diagnostics) != 0 {
				t.Errorf("%s after %s: %v", name, spelled[0], parsed.Diagnostics)
				continue
			}
			asciiDocFollowed(t, srv, asciiDocRename{id: name + " after " + spelled[0], model: model, target: spelled[1], newName: "base", next: "pkg::base", links: 1})
		}
	}
}

// TestApplyEditsRenameFollowsAnAsciiDocLinkWhoseTargetIsNotAtItsOpening renames a feature linked by a named
// attribute, after another one, between tabs, beside a `#`, or after text that reads as the link and is none.
func TestApplyEditsRenameFollowsAnAsciiDocLinkWhoseTargetIsNotAtItsOpening(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	forms := []string{
		"sysml:ref[target=mass]", `sysml:ref[target="mass"]`, "sysml:ref[label=x,target=mass]", "sysml:ref[label=mass,target=mass]",
		"sysml:ref[ target = mass ]", "sysml:ref[\tmass\t]", "sysml:value[target=mass]", `sysml:value[target="mass"]`, "sysml:value[\tmass\t]",
		"xref:mass#[it]", "<<mass#>>", "<<mass#,it>>", "xref:#mass[it]", "<<#mass>>", "<<#mass,it>>",
		// A link a comment line, a character reference or an escape keeps from being one, before the link.
		"this\n// sysml:ref[mass]\nand sysml:ref[mass]", "this\n// <<mass>>\nand <<mass>>", "&#115;ysml:ref[mass] and sysml:ref[mass]",
		`\sysml:ref[mass] and sysml:ref[mass]`, "+sysml:ref[mass]+ and sysml:ref[mass]", "sysml:ref[mass] and &#115;ysml:ref[mass]",
		"sysml:ref&#91;mass] and sysml:ref[mass]", "sysml:ref[mass] and sysml:ref&#91;mass]",
		// A web link or a link macro whose target ends as a model link opens is none.
		"https://x.org/ref[target=mass] and sysml:ref[target=mass]", "https://x.org/ref[mass] and sysml:ref[mass]",
		"https://x.org/value[mass] and sysml:value[mass]", "link:ref[mass] and sysml:ref[mass]", "link:https://x.org/ref[mass] and sysml:ref[mass]", "mailto:ref[mass] and sysml:ref[mass]",
		"https://x.org/xref:mass[it] and xref:mass[it]", "link:xref:mass[it] and xref:mass[it]", "mailto:xref:mass[it] and xref:mass[it]",
		// A link written against the bracket that closes a web link or a link macro is one.
		"https://x.org/a[it]<<mass>>", "https://x.org/a[it]xref:mass[it]", "link:x[it]<<mass,it>>", "link:x[it]xref:mass[it]",
		"mailto:x@y.org[it]<<mass>>", "https://x.org/a]<<mass>>", "https://x.org/a[it]sysml:ref[mass]", "link:x[it]sysml:value[mass]",
		// A passthrough's copy of the link is text, left as written.
		`pass:[sysml:ref[mass\]] and sysml:ref[mass]`, `pass:q[sysml:ref[mass\]] and sysml:ref[mass]`, "++sysml:ref[mass]++ and sysml:ref[mass]",
		"$$sysml:ref[mass]$$ and sysml:ref[mass]", "+++sysml:ref[mass]+++ and sysml:ref[mass]", "pass:[<<mass>>] and <<mass>>",
		`sysml:ref[mass] and pass:[sysml:ref[mass\]]`,
	}
	for _, form := range forms {
		model := strings.Replace(asciiDocRenameModel(form), "part overview;", "part overview; attribute mass = 5;", 1)
		for _, name := range []string{"weight", "m", "x", "target", "label"} {
			asciiDocFollowed(t, srv, asciiDocRename{id: form, model: model, target: "Demo::mass", newName: name, next: "Demo::" + name, links: 1})
		}
	}
}

// An unconverted AsciiDoc body refuses the rename of a name a macro's attribute list
// writes as its target, wherever the list writes it, and not one its label alone holds.
func TestApplyEditsRenameRefusesAnUnconvertedAsciiDocLinkWhoseTargetIsNotAtItsOpening(t *testing.T) {
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "no-such-converter"))
	srv := mustNewService(t, 10)
	defer srv.Close()
	for link, linked := range map[string]bool{
		"sysml:ref[target=telescope.mount]":               true,
		`sysml:ref[target="telescope.mount"]`:             true,
		"sysml:ref[label=x,target=telescope.mount]":       true,
		`sysml:ref["a,b",target=telescope.mount]`:         true,
		"sysml:ref[label=x, target = telescope.mount ]":   true,
		"sysml:value[label=x,target=telescope.mount]":     true,
		"sysml:ref[label=the mount,target=telescope]":     false,
		"sysml:ref[telescope,text=the mount]":             false,
		"sysml:value[label=mount,target=telescope.'a,b']": false,
	} {
		model := strings.Replace(proseModel("\t\t * See "+link+" now.\n"), "markdown", "asciidoc", 1)
		parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)})
		if err != nil {
			t.Fatalf("ParseSources: %v", err)
		}
		resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::Telescope::mount", "base"))
		if (resp.Failure == pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED) != linked {
			t.Errorf("%s: rename = (%s) %q, want refused %v", link, resp.Failure, resp.Error, linked)
		}
	}
}
