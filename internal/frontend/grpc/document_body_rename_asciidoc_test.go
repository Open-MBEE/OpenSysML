package grpc

import (
	"fmt"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// asciiDocFollowed renames target in model, which must be accepted, then renames the
// result's next to zz9 and reports whether each of links links follows.
func asciiDocFollowed(t *testing.T, srv *Service, id, model, target, newName, next string, links int) {
	t.Helper()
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
			asciiDocFollowed(t, srv, form, model, "Demo::mass", name, "Demo::"+name, 1)
		}
	}
}

// TestApplyEditsRenameFollowsAnAsciiDocLinkBesideSubstitutedProse renames through each link form
// after prose the converter rewrites or that spells the link; the markup tests table the rest.
func TestApplyEditsRenameFollowsAnAsciiDocLinkBesideSubstitutedProse(t *testing.T) {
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
				asciiDocFollowed(t, srv, name+" after "+words, model, rename[0], rename[1], rename[2], 1)
			}
		}
	}
}

// TestApplyEditsReadsAnAsciiDocLinkAfterProseSpellingItWithAReference parses and renames a link
// to a name written with `>` after prose that writes the same name with `&gt;`.
func TestApplyEditsReadsAnAsciiDocLinkAfterProseSpellingItWithAReference(t *testing.T) {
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
			asciiDocFollowed(t, srv, name+" after "+spelled[0], model, spelled[1], "base", "pkg::base", 1)
		}
	}
}

// TestApplyEditsRenameFollowsAnAsciiDocLinkWhoseTargetIsNotAtItsOpening renames a feature linked by a named
// attribute, after another one, between tabs, beside a `#`, or after text that reads as the link and is none.
func TestApplyEditsRenameFollowsAnAsciiDocLinkWhoseTargetIsNotAtItsOpening(t *testing.T) {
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
	}
	for _, form := range forms {
		model := strings.Replace(asciiDocRenameModel(form), "part overview;", "part overview; attribute mass = 5;", 1)
		for _, name := range []string{"weight", "m", "x", "target", "label"} {
			asciiDocFollowed(t, srv, form, model, "Demo::mass", name, "Demo::"+name, 1)
		}
	}
}
