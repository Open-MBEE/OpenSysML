package grpc

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/testgate"
)

// A rename follows the names a document's prose body links: an element, a
// feature of a chain, and the document a heading of another report is in.
func TestApplyEditsRenameFollowsProseLinks(t *testing.T) {
	t.Parallel()
	const parts = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /*
		 * # Budget
		 *
		 * The mount is at [](sysml:telescope.mount), of [](sysml:Demo::Telescope).
		 */
	}
}
`
	const summary = `package Overview {
	private import DocumentQueries::*;
	private import Demo::*;
	part def Summary :> Document {
		:>> title = "Summary";
		rep language "markdown" /* See [](sysml:MassReport::budget) and [](sysml:Demo::telescope.mount). */
	}
}
`
	for name, tc := range map[string]struct {
		target, newName string
		want            []string
	}{
		"feature":  {"Demo::telescope", "scope", []string{"[](sysml:scope.mount)", "[](sysml:Demo::scope.mount)"}},
		"chained":  {"Demo::Telescope::mount", "base", []string{"[](sysml:telescope.base)", "[](sysml:Demo::telescope.base)"}},
		"type":     {"Demo::Telescope", "Scope", []string{"[](sysml:Demo::Scope)"}},
		"document": {"Demo::MassReport", "Budgets", []string{"[](sysml:Budgets::budget)"}},
		"package":  {"Demo", "Site", []string{"[](sysml:Site::Telescope)", "[](sysml:Site::telescope.mount)"}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			defer srv.Close()
			parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{
				Documents: inlineDocuments("parts.sysml", parts, "summary.sysml", summary),
			})
			if err != nil || len(parsed.Diagnostics) != 0 {
				t.Fatalf("ParseSources: %v, diagnostics %v", err, parsed.GetDiagnostics())
			}
			resp, err := srv.ApplyEdits(context.Background(), &pb.ApplyEditsRequest{
				ModelHash: parsed.ModelHash, Document: "parts.sysml", AcceptDocuments: true,
				Operations: []*pb.EditOperation{{Operation: &pb.EditOperation_Rename{
					Rename: &pb.RenameEdit{Target: tc.target, NewName: tc.newName},
				}}},
			})
			if err != nil {
				t.Fatalf("ApplyEdits: %v", err)
			}
			if resp.Error != "" {
				t.Fatalf("rename refused: %s", resp.Error)
			}
			rewritten := map[string]string{"parts.sysml": parts, "summary.sysml": summary}
			var all strings.Builder
			for _, doc := range resp.Documents {
				rewritten[doc.Name] = doc.Content
				all.WriteString(doc.Content)
			}
			for _, want := range tc.want {
				if !strings.Contains(all.String(), want) {
					t.Errorf("the rewritten documents lack %s:\n%s", want, all.String())
				}
			}
			documents := inlineDocuments("parts.sysml", rewritten["parts.sysml"], "summary.sysml", rewritten["summary.sysml"])
			again, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
			if err != nil || len(again.Diagnostics) != 0 {
				t.Errorf("the renamed model parses with %v, diagnostics %v", err, again.GetDiagnostics())
			}
		})
	}
}

// An edit that would leave a prose link of a document it does not rewrite naming
// nothing is refused, as one breaking a link of the edited document is.
func TestApplyEditsRefusesBreakingAProseLinkInAnotherDocument(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	hash := mustParsedSources(t, srv,
		"parts.sysml", "package Demo {\n\tpart def Telescope { part mount; part tube; }\n\tpart telescope : Telescope;\n}\n",
		"report.sysml", `package Overview {
	private import DocumentQueries::*;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:Demo::telescope.mount). */
	}
}
`)
	del := func(target string) *pb.ApplyEditsResponse {
		t.Helper()
		resp, err := srv.ApplyEdits(context.Background(), &pb.ApplyEditsRequest{
			ModelHash: hash, Document: "parts.sysml", AcceptDocuments: true,
			Operations: []*pb.EditOperation{{Operation: &pb.EditOperation_Delete{Delete: &pb.DeleteEdit{Target: target}}}},
		})
		if err != nil {
			t.Fatalf("ApplyEdits: %v", err)
		}
		return resp
	}
	if resp := del("Demo::Telescope::mount"); resp.Failure != pb.EditFailure_EDIT_FAILURE_RESULT_INVALID || !strings.Contains(resp.Error, "report.sysml") {
		t.Errorf("deleting a linked feature answered %s %q, want the report's link refused", resp.Failure, resp.Error)
	}
	if resp := del("Demo::Telescope::tube"); resp.Error != "" {
		t.Errorf("deleting a feature no link names is refused: %s", resp.Error)
	}
}

// proseModel is a one-document model holding body as a report's Markdown.
func proseModel(body string) string {
	return "package Demo {\n\tprivate import DocumentQueries::*;\n\tpart def Telescope { part mount; }\n\tpart telescope : Telescope;\n\tpart overview;\n" +
		"\tpart def MassReport :> Document {\n\t\t:>> title = \"Report\";\n\t\trep language \"markdown\" /*\n" + body + "\t\t */\n\t}\n}\n"
}

// renamedProse renames target in the model of body and returns the rewritten
// notation, which must parse clean.
func renamedProse(t *testing.T, srv *Service, body, target, newName string) string {
	t.Helper()
	resp := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", proseModel(body)), renameOp(target, newName))
	content := resp.Documents[0].Content
	mustParsedSources(t, srv, "report.sysml", content)
	return content
}

// A rename writes a prose link's destination so that it is still the link it was, whatever
// the name holds and however the destination is delimited: a second rename finds it.
func TestApplyEditsRenameRoundTripsMarkdownDestinations(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	names := []string{
		"base", "'mount base'", "'mount)'", "'(mount'", "'a>b'", "'a<b'", "'<a>'", `'a\\b'`, `'it\'s'`,
		"'a&amp;b'", "'‹a›'", `'a\\(b'`, `'a\\>b'`, "'a) \"b\" (c'",
	}
	forms := []struct{ name, open, close string }{
		{"bare", "(sysml:", ")"},
		{"angle", "(<sysml:", ">)"},
		{"angle with a qualifier", "(<sysml:Demo::", ">)"},
	}
	for _, form := range forms {
		for _, name := range names {
			t.Run(form.name+"/"+name, func(t *testing.T) {
				body := "\t\t * See [Mount]" + form.open + "telescope.mount" + form.close + " and [again]" + form.open + "telescope.mount" + form.close + ".\n"
				content := renamedProse(t, srv, body, "Demo::Telescope::mount", name)
				again := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", content), renameOp("Demo::Telescope::"+name, "plate"))
				final := again.Documents[0].Content
				mustParsedSources(t, srv, "report.sysml", final)
				if got := strings.Count(final, "telescope.plate"); got != 2 {
					t.Errorf("%d of the 2 links follow both renames:\n%s\nthen\n%s", got, content, final)
				}
			})
		}
	}
}

// A rename is refused, with the reason the body is not read, when a prose body that
// does not parse writes the renamed name: a link in it could not be followed.
func TestApplyEditsRenameRefusesAnUnreadProseBody(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	for name, body := range map[string]string{
		"a link title":      "\t\t * The overview: [overview](https://example.org/overview) and [Mount](sysml:telescope.mount \"the mount\").\n",
		"a link definition": "\t\t * [m]: sysml:telescope.mount\n\t\t *\n\t\t * See [the mount][m] and [it](sysml:telescope.mount).\n",
		"a blank before":    "\t\t * [m]: sysml:telescope.base\n\t\t *\n\t\t * See [it](<sysml: telescope.mount>).\n",
		"a blank within":    "\t\t * [m]: sysml:telescope.base\n\t\t *\n\t\t * See [it](<sysml:telescope. mount>).\n",
	} {
		t.Run(name, func(t *testing.T) {
			parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", proseModel(body))})
			if err != nil || len(parsed.Diagnostics) == 0 {
				t.Fatalf("ParseSources = %v, %v, want the body refused", parsed.GetDiagnostics(), err)
			}
			resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::Telescope::mount", "base"))
			if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || !strings.Contains(resp.Error, "unsupported link") {
				t.Fatalf("rename = (%s) %q, want it refused with why the body is not read; documents %v", resp.Failure, resp.Error, resp.Documents)
			}
			// A name no link of the body writes is renamed, though its text and a longer name hold it.
			if resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::overview", "summary")); resp.Error != "" {
				t.Errorf("an unrelated rename is refused: %s", resp.Error)
			}
		})
	}
}

// An AsciiDoc body left unread for want of its converter refuses the rename of a name one
// of its macros links, and no other.
func TestApplyEditsRenameRefusesAnUnconvertedAsciiDocLink(t *testing.T) {
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "no-such-converter"))
	srv := mustNewService(t, 10)
	defer srv.Close()
	model := strings.Replace(proseModel("\t\t * The overview: sysml:ref[ telescope.mount, the mount].\n"), "markdown", "asciidoc", 1)
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::Telescope::mount", "base"))
	if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED {
		t.Fatalf("rename = (%s) %q, want it refused; documents %v", resp.Failure, resp.Error, resp.Documents)
	}
	if resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::overview", "summary")); resp.Error != "" {
		t.Errorf("an unrelated rename is refused: %s", resp.Error)
	}
}

// A link whose destination names a heading path is left as written when an
// element shares the path's first name.
func TestApplyEditsRenameLeavesHeadingPaths(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	content := renamedProse(t, srv, "\t\t * # Overview\n\t\t *\n\t\t * ## Mass budget\n\t\t *\n\t\t * See [](sysml:overview.mass_budget).\n", "Demo::overview", "summaryPart")
	if want := "[](sysml:overview.mass_budget)"; !strings.Contains(content, want) {
		t.Errorf("the heading path is not left as %s:\n%s", want, content)
	}
}

// A value link and a chain naming two elements alike are rewritten as a reference link is,
// each segment where it is written.
func TestApplyEditsRenameFollowsValueAndChainDestinations(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	model := "package Demo {\n\tprivate import DocumentQueries::*;\n\tpart def Telescope { attribute mass = 3; part mount { part mount; } }\n\tpart telescope : Telescope;\n" +
		"\tpart def MassReport :> Document {\n\t\t:>> title = \"Report\";\n\t\trep language \"markdown\" /*\n" +
		"\t\t * Mass [](sysml:value:telescope.mass), [m](<sysml:value:telescope.mass>) and [a](sysml:telescope.mount.mount).\n\t\t */\n\t}\n}\n"
	for _, tc := range []struct{ target, name, want string }{
		{"Demo::Telescope::mass", "'dry (mass)'", "[](<sysml:value:telescope.'dry (mass)'>), [m](<sysml:value:telescope.'dry (mass)'>)"},
		{"Demo::Telescope::mount", "'a>b'", `[a](<sysml:telescope.'a\>b'.mount>)`},
		{"Demo::Telescope::mount::mount", "'a b'", "[a](<sysml:telescope.mount.'a b'>)"},
	} {
		resp := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", model), renameOp(tc.target, tc.name))
		content := resp.Documents[0].Content
		hash := mustParsedSources(t, srv, "report.sysml", content)
		if _, err := srv.RenderDocument(context.Background(), &pb.RenderDocumentRequest{ModelHash: hash, DocumentId: "Demo::MassReport"}); err != nil {
			t.Errorf("the document renamed to %s does not render: %v", tc.name, err)
		}
		if !strings.Contains(content, tc.want) {
			t.Errorf("renaming %s to %s does not write %s:\n%s", tc.target, tc.name, tc.want, content)
		}
	}
}

// A destination Markdown reads as a link is followed however it is padded or bracketed: one
// ending in a space, and one holding an unescaped opening angle bracket.
func TestApplyEditsRenameFollowsLooselyWrittenDestinations(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	content := renamedProse(t, srv, "\t\t * See [a](<sysml:telescope.mount >).\n", "Demo::Telescope::mount", "base")
	if want := "[a](<sysml:telescope.base >)"; !strings.Contains(content, want) {
		t.Errorf("the padded destination is not rewritten to %s:\n%s", want, content)
	}
	content = renamedProse(t, srv, "\t\t * See [a](sysml:telescope.mount).\n", "Demo::Telescope::mount", "'a<b'")
	content = strings.Replace(content, `\<`, "<", 1)
	again := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", content), renameOp("Demo::Telescope::'a<b'", "plate"))
	if final := again.Documents[0].Content; !strings.Contains(final, "telescope.plate") {
		t.Errorf("the link written with a bare angle bracket is not followed:\n%s", final)
	}
}

// A rename to a name holding a line break is refused when a prose link writes the old
// name: no link destination can hold the break.
func TestApplyEditsRenameRefusesALineBreakInALinkedName(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	hash := mustParsedSources(t, srv, "report.sysml", proseModel("\t\t * See [a](sysml:telescope.mount).\n"))
	resp := applyEdits(t, srv, hash, renameOp("Demo::Telescope::mount", "'mount\nbase'"))
	if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || !strings.Contains(resp.Error, "line break") {
		t.Fatalf("rename = (%s) %q, want it refused for the line break; documents %v", resp.Failure, resp.Error, resp.Documents)
	}
}

// An AsciiDoc macro reads a leading quoted name as a quoted attribute value, so a rename
// that would start a linked target with one is refused; the double answers as the converter does.
func TestApplyEditsRenameRefusesAnAsciiDocTargetTheMacroCannotHold(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the converter double is a shell script")
	}
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("no sh to run the converter double")
	}
	converter := filepath.Join(t.TempDir(), "asciidoctor-json")
	run := `{"blocks":[{"kind":"paragraph","line":1,"runs":[{"kind":"text","style":"plain","text":"See "},{"kind":"ref","target":"%s","text":"%s"},{"kind":"text","style":"plain","text":"."}]}]}`
	script := "#!/bin/sh\nbody=$(cat)\ncase $body in\n*\"ref['\"*) echo '" + fmt.Sprintf(run, "ref", ".mount") +
		"' ;;\n*'ref[scope.'*) echo '" + fmt.Sprintf(run, "scope.mount", "") + "' ;;\n*) echo '" + fmt.Sprintf(run, "telescope.mount", "") + "' ;;\nesac\n"
	if err := os.WriteFile(converter, []byte(script), 0o700); err != nil { // #nosec G306 -- an executable test double
		t.Fatal(err)
	}
	t.Setenv(markup.AsciiDocEnv, converter)
	srv := mustNewService(t, 10)
	defer srv.Close()
	model := strings.Replace(proseModel("\t\t * See sysml:ref[telescope.mount].\n"), "markdown", "asciidoc", 1)
	hash := mustParsedSources(t, srv, "report.sysml", model)
	for _, name := range []string{"'ref'", "'part'", "'a,b'", "'a]b'"} {
		resp := applyEdits(t, srv, hash, renameOp("Demo::telescope", name))
		if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || !strings.Contains(resp.Error, "AsciiDoc") {
			t.Errorf("rename to %s = (%s) %q, want it refused for the macro; documents %v", name, resp.Failure, resp.Error, resp.Documents)
		}
	}
	if resp := applyEdits(t, srv, hash, renameOp("Demo::telescope", "scope")); resp.Error != "" {
		t.Errorf("rename to a name the macro holds is refused: %s", resp.Error)
	}
}

// asciiDocRenameModel is a model whose AsciiDoc prose body writes body, with pkg::mount to link.
func asciiDocRenameModel(body string) string {
	return "package pkg { part mount; }\n" + strings.Replace(proseModel("\t\t * See "+body+" now.\n"), "markdown", "asciidoc", 1)
}

// requireAsciiDocConverter skips the test where the converter is not installed.
func requireAsciiDocConverter(t *testing.T, srv *Service) {
	t.Helper()
	probe, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", asciiDocRenameModel("sysml:ref[pkg::mount]"))})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range probe.Diagnostics {
		if d.Code == "document-plan-markup-tool-missing" {
			if required := testgate.Value("OPENSYSML_REQUIRE_PDF_TOOLCHAIN"); required != "" {
				t.Fatalf("OPENSYSML_REQUIRE_PDF_TOOLCHAIN=%s but %s", required, d.Message)
			}
			t.Skipf("AsciiDoc converter not installed: %s", d.Message)
		}
	}
}

var asciiDocLinkForms = map[string]string{
	"macro": "sysml:ref[%s]", "labelled macro": "sysml:ref[%s,the mount]", "quoted macro": `sysml:ref["%s"]`,
	"angle": "<<%s>>", "labelled angle": "<<%s,the mount>>", "xref": "xref:%s[the mount]",
}

// TestApplyEditsRenameFollowsAsciiDocLinksOfTheInstalledConverter renames through each form of
// AsciiDoc link, alone and beside a second link: it is refused, or the next rename follows.
func TestApplyEditsRenameFollowsAsciiDocLinksOfTheInstalledConverter(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	names := []string{"other", "'ref'", "'a,b'", "'a]b'", "'a>b'", "'my pkg'", "'a[b'", `'a"b'`, "'a<b'", "'a&b'", "'a>>b'", "'(C)'", "'a--b'", "'a=b'"}
	// followed lists renames that must be accepted, by form and the segment renamed.
	followed := map[string]bool{
		"quoted macro/pkg/'ref'": true, "quoted macro/pkg/'my pkg'": true, "quoted macro/pkg/'a,b'": true, "quoted macro/mount/'a,b'": true,
		"labelled angle/mount/'a]b'": true, "xref/mount/'a]b'": true, "labelled angle/mount/'a>b'": true,
		"macro/mount/'ref'": true, "labelled angle/mount/'ref'": true,
	}
	// second is the link written after the one under test: none, the same element again, one
	// that names nothing, and one that already spells the renamed target.
	seconds := []string{"none", "same", "dangling", "spelled"}
	for form, link := range asciiDocLinkForms {
		for _, segment := range []string{"pkg", "mount"} {
			for n, name := range names {
				for _, second := range seconds {
					if second != "none" && n >= 4 {
						continue
					}
					id := form + "/" + segment + "/" + name + "/" + second
					target, renamedTarget, leaf := "pkg", name+"::mount", name+"::mount"
					if segment == "mount" {
						target, renamedTarget, leaf = "pkg::mount", "pkg::"+name, "pkg::"+name
					}
					body, links := fmt.Sprintf(link, "pkg::mount"), 1
					switch second {
					case "same":
						body, links = body+" and "+fmt.Sprintf(link, "pkg::mount"), 2
					case "dangling":
						body += " and sysml:ref[nosuch::mount]"
					case "spelled":
						body, links = body+` and <<`+renamedTarget+`>>`, 2
					}
					parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", asciiDocRenameModel(body))})
					if err != nil {
						t.Fatal(err)
					}
					resp := applyEdits(t, srv, parsed.ModelHash, renameOp(target, name))
					if resp.Error != "" {
						if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || (second == "none" || second == "same") && (followed[form+"/"+segment+"/"+name] || name == "other") {
							t.Errorf("%s: refused (%s) %q", id, resp.Failure, resp.Error)
						}
						continue
					}
					renamed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", resp.Documents[0].Content)})
					if err != nil {
						t.Fatal(err)
					}
					again := applyEdits(t, srv, renamed.ModelHash, renameOp(leaf, "zz9"))
					if again.Error != "" {
						t.Errorf("%s: the next rename is refused: (%s) %q after %s", id, again.Failure, again.Error, resp.Documents[0].Content)
						continue
					}
					line := again.Documents[0].Content[strings.Index(again.Documents[0].Content, "See "):]
					line = line[:strings.Index(line, "\n")]
					// A hand-written second link may not read as one; the link under test must still follow.
					if got := strings.Count(line, "zz9"); got != links && second != "spelled" || !strings.Contains(strings.Split(line, " and ")[0], "zz9") {
						t.Errorf("%s: %d of %d links follow the next rename: %s", id, got, links, line)
					}
				}
			}
		}
	}
}

// TestApplyEditsRenameRefusesAsciiDocLinksWithoutTheConverter pins that no form of AsciiDoc
// link is left behind by a rename on a host that cannot read the body.
func TestApplyEditsRenameRefusesAsciiDocLinksWithoutTheConverter(t *testing.T) {
	t.Setenv(markup.AsciiDocEnv, filepath.Join(t.TempDir(), "absent"))
	srv := mustNewService(t, 10)
	defer srv.Close()
	for form, link := range asciiDocLinkForms {
		parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", asciiDocRenameModel(fmt.Sprintf(link, "pkg::mount")))})
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.Diagnostics) == 0 {
			t.Fatalf("%s: the body is read without a converter", form)
		}
		for _, target := range []string{"pkg", "pkg::mount"} {
			for _, name := range []string{"other", "'ref'", "'a]b'"} {
				if resp := applyEdits(t, srv, parsed.ModelHash, renameOp(target, name)); resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED {
					t.Errorf("%s: renaming %s to %s = (%s) %q, want it refused", form, target, name, resp.Failure, resp.Error)
				}
			}
		}
	}
}

// TestApplyEditsRenameReadsBackEachAsciiDocLink pins that a link the rename breaks is not
// excused by another link of the body that already reads the renamed target.
func TestApplyEditsRenameReadsBackEachAsciiDocLink(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	model := func(body string) string {
		return "package Lib { package 'ref' { part mount; } }\n" + strings.Replace(strings.Replace(
			proseModel("\t\t * See "+body+"\n"), "markdown", "asciidoc", 1),
			"part overview;", "part overview; private import Lib::*; package pkg { part mount; }", 1)
	}
	requireAsciiDocConverter(t, srv)
	seconds := []string{"", ` and sysml:ref["'ref'::mount"]`, ` and <<'ref'::mount,m>>`, ` and xref:Demo::'ref'::mount[m]`, ` and 'ref'::mount and sysml:ref["'ref'::mount"]`}
	for form, link := range asciiDocLinkForms {
		for _, second := range seconds {
			id := form + second
			hash := mustParsedSources(t, srv, "report.sysml", model(fmt.Sprintf(link, "pkg::mount")+second+"."))
			resp := applyEdits(t, srv, hash, renameOp("Demo::pkg", "'ref'"))
			if resp.Error != "" {
				if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || form == "quoted macro" {
					t.Errorf("%s: refused (%s) %q", id, resp.Failure, resp.Error)
				}
				continue
			}
			if form == "macro" || form == "labelled macro" {
				t.Errorf("%s: the rename is not refused: %v", id, resp.Documents)
			}
			again := applyEdits(t, srv, mustParsedSources(t, srv, "report.sysml", resp.Documents[0].Content), renameOp("Demo::'ref'::mount", "zz9"))
			line := again.GetDocuments()[0].Content[strings.Index(again.Documents[0].Content, "See "):]
			if again.Error != "" || !strings.Contains(strings.Split(line, " and ")[0], "zz9") {
				t.Errorf("%s: the link does not follow the next rename: (%s) %q %s", id, again.Failure, again.Error, line[:strings.Index(line, "\n")])
			}
		}
	}
}

// TestApplyEditsRenameReadsAnAsciiDocReferenceAsWritten pins that a name written with a
// character reference is not taken for the name holding the character.
func TestApplyEditsRenameReadsAnAsciiDocReferenceAsWritten(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	model := strings.Replace(asciiDocRenameModel("<<pkg::'a&gt;b',m>> and <<pkg::'a>b',m>>"), "part mount; }", "part mount; part 'a&gt;b'; part 'a>b'; }", 1)
	hash := mustParsedSources(t, srv, "report.sysml", model)
	first := mustApplied(t, srv, hash, renameOp("pkg::'a>b'", "zz9"))
	if !strings.Contains(first.Documents[0].Content, "<<pkg::'a&gt;b',m>> and <<pkg::zz9,m>>") {
		t.Fatalf("renaming 'a>b' rewrote %s", first.Documents[0].Content)
	}
	second := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", first.Documents[0].Content), renameOp("pkg::'a&gt;b'", "yy9"))
	if !strings.Contains(second.Documents[0].Content, "<<pkg::yy9,m>> and <<pkg::zz9,m>>") {
		t.Errorf("renaming 'a&gt;b' rewrote %s", second.Documents[0].Content)
	}
}

// TestApplyEditsRenameFollowsAsciiDocLinksWhereverWritten renames a name linked from a list
// item, a value link, a chain and several links of one line.
func TestApplyEditsRenameFollowsAsciiDocLinksWhereverWritten(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	bodies := map[string]string{
		"list":     "Parts:\n\t\t *\n\t\t * * the sysml:ref[pkg::mount]\n\t\t * * the <<pkg::mount,m>>",
		"value":    "sysml:value[pkg::mount.mass] of sysml:ref[pkg::mount]",
		"chain":    "sysml:ref[pkg::mount] and sysml:ref[pkg::mount.mass] and xref:pkg::mount[m]",
		"repeated": "sysml:ref[pkg::mount], sysml:ref[pkg::mount], <<pkg::mount>>",
	}
	for id, body := range bodies {
		model := strings.Replace(asciiDocRenameModel(body), "package pkg { part mount; }", "package pkg { part mount { attribute mass = 3; } }", 1)
		links := strings.Count(body, "pkg::mount")
		hash := mustParsedSources(t, srv, "report.sysml", model)
		for _, rename := range [][3]string{{"pkg", "other", "other::mount"}, {"pkg::mount", "'a b'", "pkg::'a b'"}, {"pkg::mount", "'a>b'", "pkg::'a>b'"}, {"pkg", "'ref'", "'ref'::mount"}} {
			resp := applyEdits(t, srv, hash, renameOp(rename[0], rename[1]))
			if resp.Error != "" {
				if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || rename[1] == "other" {
					t.Errorf("%s: renaming %s to %s is refused: (%s) %q", id, rename[0], rename[1], resp.Failure, resp.Error)
				}
				continue
			}
			again := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", resp.Documents[0].Content), renameOp(rename[2], "zz9"))
			content := again.Documents[0].Content
			if got := strings.Count(content[strings.Index(content, "/*"):], "zz9"); got != links {
				t.Errorf("%s: %d of %d links follow %s then zz9: %s", id, got, links, rename[1], content[strings.Index(content, "/*"):])
			}
		}
	}
}

// TestApplyEditsRenameReadsBackAnAsciiDocLinkBesideADanglingOne refuses a rename
// the converter reads as plain text though a dangling link already spells its target.
func TestApplyEditsRenameReadsBackAnAsciiDocLinkBesideADanglingOne(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	defer srv.Close()
	requireAsciiDocConverter(t, srv)
	for _, second := range []string{`sysml:ref["'ref'::mount"]`, `<<Demo::'ref'::mount>>`} {
		model := strings.Replace(strings.Replace(proseModel("\t\t * See sysml:ref[pkg::mount] and "+second+".\n"), "markdown", "asciidoc", 1),
			"part overview;", "part overview; package pkg { part mount; }", 1)
		parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model)})
		if err != nil {
			t.Fatal(err)
		}
		if len(parsed.Diagnostics) != 1 || parsed.Diagnostics[0].Code != "document-plan-unknown-ref-target" {
			t.Fatalf("%s: the fixture's second link is not the one dangling link: %v", second, parsed.Diagnostics)
		}
		resp := applyEdits(t, srv, parsed.ModelHash, renameOp("Demo::pkg", "'ref'"))
		if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED {
			t.Errorf("%s: the rename is not refused: (%s) %q %v", second, resp.Failure, resp.Error, resp.Documents)
		}
	}
}
