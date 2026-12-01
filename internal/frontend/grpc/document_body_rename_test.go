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
)

// A rename follows the names a document's prose body links: an element, a
// feature of a chain, and the document a heading of another report is in.
func TestApplyEditsRenameFollowsProseLinks(t *testing.T) {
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

// TestApplyEditsRenameFollowsAsciiDocLinksOfTheInstalledConverter renames through each form
// of AsciiDoc link with the pinned converter: an accepted rename is followed by the next.
func TestApplyEditsRenameFollowsAsciiDocLinksOfTheInstalledConverter(t *testing.T) {
	srv := mustNewService(t, 10)
	defer srv.Close()
	model := func(link string) string {
		return "package pkg { part mount; }\n" + strings.Replace(proseModel("\t\t * See "+link+" now.\n"), "markdown", "asciidoc", 1)
	}
	probe, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: inlineDocuments("report.sysml", model("sysml:ref[pkg::mount]"))})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range probe.Diagnostics {
		if d.Code == "document-plan-markup-tool-missing" {
			if required := os.Getenv("OPENSYSML_REQUIRE_PDF_TOOLCHAIN"); required != "" {
				t.Fatalf("OPENSYSML_REQUIRE_PDF_TOOLCHAIN=%s but %s", required, d.Message)
			}
			t.Skipf("AsciiDoc converter not installed: %s", d.Message)
		}
	}
	forms := map[string]string{
		"macro": "sysml:ref[%s]", "labelled macro": "sysml:ref[%s,the mount]", "quoted macro": `sysml:ref["%s"]`,
		"angle": "<<%s>>", "labelled angle": "<<%s,the mount>>", "xref": "xref:%s[the mount]",
	}
	names := []string{"other", "'ref'", "'my pkg'", "'a,b'", "'a]b'", "'a[b'", `'a"b'`, "'a>b'", "'a<b'", "'a&b'", "'a>>b'", "'(C)'", "'a--b'", "'a=b'"}
	// followed lists renames that must be accepted, by form and the segment renamed.
	followed := map[string]bool{
		"quoted macro/pkg/'ref'": true, "quoted macro/pkg/'my pkg'": true, "quoted macro/pkg/'a,b'": true, "quoted macro/mount/'a,b'": true,
		"labelled angle/mount/'a]b'": true, "xref/mount/'a]b'": true, "labelled angle/mount/'a>b'": true,
		"macro/mount/'ref'": true, "labelled angle/mount/'ref'": true,
	}
	for form, link := range forms {
		hash := mustParsedSources(t, srv, "report.sysml", model(fmt.Sprintf(link, "pkg::mount")))
		for _, segment := range []string{"pkg", "mount"} {
			for _, name := range names {
				id := form + "/" + segment + "/" + name
				target, next := "pkg", "pkg::mount"
				if segment == "mount" {
					target, next = "pkg::mount", "pkg::"+name
				}
				resp := applyEdits(t, srv, hash, renameOp(target, name))
				if resp.Error != "" {
					if resp.Failure != pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED || followed[id] || name == "other" {
						t.Errorf("%s: refused (%s) %q", id, resp.Failure, resp.Error)
					}
					continue
				}
				if segment == "pkg" {
					next = name + "::mount"
				}
				renamed := mustParsedSources(t, srv, "report.sysml", resp.Documents[0].Content)
				again := applyEdits(t, srv, renamed, renameOp(next, "base"))
				if again.Error != "" || !strings.Contains(again.Documents[0].Content, "base") || segment == "mount" && strings.Contains(again.Documents[0].Content, name) {
					t.Errorf("%s: the next rename is not followed: (%s) %q %v", id, again.Failure, again.Error, again.Documents)
				}
			}
		}
	}
}
