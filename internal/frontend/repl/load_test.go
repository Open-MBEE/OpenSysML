package repl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

func writeFile(t *testing.T, path, content string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The declarations a file references may live in a file loaded after it: every
// file of a load is accepted before the buffer is analyzed.
func TestSubmitAllIsOrderIndependent(t *testing.T) {
	a := "package A { part def Wheel; }\n"
	b := "package B { private import A::*; part w : Wheel; }\n"

	for _, order := range [][]string{{b, a}, {a, b}} {
		s := NewSession()
		res := s.SubmitAll(order)
		if len(res.Diagnostics) != 0 {
			t.Fatalf("B loaded first should still resolve A, got %v", res.Diagnostics)
		}
		if len(res.Declared) != 2 {
			t.Fatalf("want both packages declared, got %v", res.Declared)
		}
	}
}

// The same models loaded one submission at a time only resolve in dependency
// order, which is what loading a project as one submission avoids.
func TestLoadingADirectoryResolvesRegardlessOfFileName(t *testing.T) {
	dir := t.TempDir()
	// Sorted order puts the referencing file first.
	writeFile(t, filepath.Join(dir, "a-uses.sysml"), "package Uses { private import Defs::*; part w : Wheel; }\n")
	writeFile(t, filepath.Join(dir, "b-defs.sysml"), "package Defs { part def Wheel; }\n")
	writeFile(t, filepath.Join(dir, "ignored.json"), "not API JSON")

	s := NewSession()
	out, err := s.LoadPaths([]string{dir})
	if err != nil {
		t.Fatalf("LoadPaths: %v", err)
	}
	joined := strings.Join(out, "\n")
	if strings.Contains(joined, "error") || strings.Contains(joined, "unresolved") {
		t.Fatalf("directory load reported problems:\n%s", joined)
	}
	if !strings.Contains(joined, "loaded 2 files") {
		t.Fatalf("load did not report both files:\n%s", joined)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("want 2 snippets in the session, got %d: %v", len(got), got)
	}
}

func TestLoadPathsReportConvertsAPIJSONAndReportsWarnings(t *testing.T) {
	path := filepath.Join("..", "..", "..", "tests", "export", "testdata", "interchange", "library_identity.toolkit.full.json")
	session := NewSessionWithSourceConverter(convert.ModelSource)

	report, err := session.LoadPathsReport([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors {
		t.Fatalf("converted API JSON did not analyze cleanly: %v", report.Found)
	}
	if len(report.Declared) == 0 {
		t.Fatal("converted API JSON declared no root symbols")
	}
	if !strings.Contains(strings.Join(report.Found, "\n"), "warning: the library element") {
		t.Fatalf("load report omitted the conversion warning: %v", report.Found)
	}
}

func TestLoadPathsReportKeepsConvertedSourceKind(t *testing.T) {
	path := writeFile(t, filepath.Join(t.TempDir(), "model.json"), "API JSON")
	text := []byte("package P { part all; }\n")
	session := NewSessionWithSourceConverter(func(name string, data []byte, warn func(string)) ([]byte, string, error) {
		if filepath.Ext(name) != ".json" {
			return data, "", nil
		}
		return text, "sysml", nil
	})

	_, err := session.LoadPathsReport([]string{path})
	if err != nil {
		t.Fatal(err)
	}
	doc := session.ws.Document(path)
	if doc == nil {
		t.Fatalf("workspace did not open %s", path)
	}
	if doc.Kind() != source.KindSysML {
		t.Fatalf("document kind = %v, want SysML", doc.Kind())
	}
	if len(doc.ParseDiagnostics) != 0 {
		t.Fatalf("converted SysML has parse diagnostics: %v", doc.ParseDiagnostics)
	}
	if len(doc.AST.Members) != 1 {
		t.Fatalf("converted SysML AST has %d root members, want one", len(doc.AST.Members))
	}
	rootMember, ok := doc.AST.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("converted SysML root member = %T, want membership", doc.AST.Members[0])
	}
	pkg, ok := rootMember.Member.(*ast.Package)
	if !ok || len(pkg.Members) != 1 {
		t.Fatalf("converted SysML AST has package members %v, want one package member", doc.AST.Members)
	}
	pkgMember, ok := pkg.Members[0].(*ast.Membership)
	if !ok {
		t.Fatalf("converted SysML package member = %T, want membership", pkg.Members[0])
	}
	usage, ok := pkgMember.Member.(*ast.Usage)
	if !ok || usage.Ident.Name != "all" || usage.IsAll {
		t.Fatalf("converted SysML part = %#v, want named `all` without the all modifier", pkg.Members[0])
	}
}

func TestLoadingADirectoryIgnoresJSONFiles(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "model.sysml"), "package OnlySysML { part def A; }\n")
	writeFile(t, filepath.Join(dir, "not-a-model.json"), "not API JSON")

	session := NewSession()
	report, err := session.LoadPathsReport([]string{dir})
	if err != nil {
		t.Fatal(err)
	}
	if report.Errors || len(report.Declared) != 1 || !strings.Contains(report.Declared[0], "OnlySysML") {
		t.Fatalf("directory load did not ignore .json: %+v", report)
	}
}

func TestMetaLoadAcceptsADirectory(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sysml"), "package A { }\n")
	writeFile(t, filepath.Join(dir, "nested", "b.sysml"), "package B { }\n")

	s := NewSession()
	out, _, err := s.RunMeta("%load " + dir)
	if err != nil {
		t.Fatalf("%%load <dir>: %v", err)
	}
	if !strings.Contains(strings.Join(out, "\n"), "loaded 2 files") {
		t.Fatalf("unexpected output: %v", out)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("want 2 snippets, got %v", got)
	}
}

func TestMetaLoadAcceptsAGlob(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sysml"), "package A { }\n")
	writeFile(t, filepath.Join(dir, "b.sysml"), "package B { }\n")
	writeFile(t, filepath.Join(dir, "notes.md"), "not a model\n")

	s := NewSession()
	if _, _, err := s.RunMeta("%load " + filepath.Join(dir, "*.sysml")); err != nil {
		t.Fatalf("%%load <glob>: %v", err)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("want 2 snippets, got %v", got)
	}
}

func TestMetaLoadAcceptsSeveralPaths(t *testing.T) {
	dir := t.TempDir()
	a := writeFile(t, filepath.Join(dir, "a.sysml"), "package A { }\n")
	sub := filepath.Join(dir, "sub")
	writeFile(t, filepath.Join(sub, "b.sysml"), "package B { }\n")

	s := NewSession()
	if _, _, err := s.RunMeta("%load " + a + " " + sub); err != nil {
		t.Fatalf("%%load <file> <dir>: %v", err)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("want 2 snippets, got %v", got)
	}
}

func TestMetaLoadReportsADirectoryWithNoModels(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "nothing to load\n")

	s := NewSession()
	_, _, err := s.RunMeta("%load " + dir)
	if err == nil || !strings.Contains(err.Error(), "no .sysml or .kerml files") {
		t.Fatalf("want a no-model-files error, got %v", err)
	}
}

func TestMetaLoadReportsAMissingFile(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope.sysml")
	s := NewSession()
	_, _, err := s.RunMeta("%load " + missing)
	if err == nil || !strings.Contains(err.Error(), "nope.sysml") {
		t.Fatalf("want an error naming the missing file, got %v", err)
	}
}

func TestMetaLoadWithoutArgumentsShowsUsage(t *testing.T) {
	s := NewSession()
	out, _, err := s.RunMeta("%load")
	if err != nil {
		t.Fatalf("%%load: %v", err)
	}
	if len(out) != 1 || !strings.HasPrefix(out[0], "usage: %load") {
		t.Fatalf("unexpected output: %v", out)
	}
}

// Two files of one load are both part of the model: name-based replacement is
// for redeclaring at the prompt, so it must not drop a file of the same load.
func TestFilesOfOneLoadDoNotReplaceEachOther(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sysml"), "package Defs { part def Wheel; }\n")
	writeFile(t, filepath.Join(dir, "b.sysml"), "package Defs { part def Axle; }\n")

	s := NewSession()
	if _, err := s.LoadPaths([]string{dir}); err != nil {
		t.Fatalf("LoadPaths: %v", err)
	}
	got := s.List()
	if len(got) != 2 {
		t.Fatalf("a file of the load was dropped, want 2 snippets, got %v", got)
	}
	joined := strings.Join(got, "\n")
	if !strings.Contains(joined, "Wheel") || !strings.Contains(joined, "Axle") {
		t.Fatalf("both declarations should survive the load: %q", joined)
	}
}

// Retyping a declaration still supersedes what an earlier submission loaded.
func TestASubmissionStillReplacesAnEarlierLoad(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sysml"), "package P { part def Wheel; }\n")

	s := NewSession()
	if _, err := s.LoadPaths([]string{dir}); err != nil {
		t.Fatalf("LoadPaths: %v", err)
	}
	s.Submit("package P { part def Axle; }")
	got := s.List()
	if len(got) != 1 {
		t.Fatalf("want the loaded package replaced, got %v", got)
	}
	if strings.Contains(got[0], "Wheel") {
		t.Fatalf("stale declaration survived: %q", got[0])
	}
}

// A diagnostic in the second file of a load is reported against that file, at
// the line it has in it — not at its line in the accumulated buffer.
func TestDiagnosticsOfALoadNameTheirFileAndItsLines(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.sysml"), "package A { }\n\n\n\npackage A2 { }\n")
	bad := writeFile(t, filepath.Join(dir, "b.sysml"), "package B {\n  import Missing::X;\n}\n")

	s := NewSession()
	out, err := s.LoadPaths([]string{dir})
	if err != nil {
		t.Fatalf("LoadPaths: %v", err)
	}
	joined := strings.Join(out, "\n")
	if !strings.Contains(joined, bad+":2:") {
		t.Fatalf("want a diagnostic reported at %s:2, got:\n%s", bad, joined)
	}
}

// A submission typed at the prompt comes from no file, and is still numbered
// from the line the user typed.
func TestPromptDiagnosticsAreNotAttributedToAFile(t *testing.T) {
	s := NewSession()
	s.Submit("package First { }")
	r := s.Submit("namespace N { import Missing::X; }")
	out := renderResult(r, VerbosityNormal)
	joined := strings.Join(out, "\n")
	if !strings.Contains(joined, "1:") {
		t.Fatalf("want the diagnostic on line 1 of the submission, got:\n%s", joined)
	}
	if strings.Contains(joined, ".sysml:") {
		t.Fatalf("prompt diagnostic should name no file:\n%s", joined)
	}
}

// A comment-only file is a file of the load, not documentation for the next one:
// it keeps its own snippet, and a diagnostic in a later file is still that
// file's.
func TestACommentOnlyFileKeepsItsIdentity(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a-notes.sysml"), "// notes about this project\n")
	decl := writeFile(t, filepath.Join(dir, "b-defs.sysml"), "package P {\n  import Missing::X;\n}\n")

	s := NewSession()
	out, err := s.LoadPaths([]string{dir})
	if err != nil {
		t.Fatalf("LoadPaths: %v", err)
	}
	if got := s.List(); len(got) != 2 {
		t.Fatalf("the comment file was folded away, want 2 snippets, got %v", got)
	}
	if joined := strings.Join(out, "\n"); !strings.Contains(joined, decl+":2:") {
		t.Fatalf("want a diagnostic reported at %s:2, got:\n%s", decl, joined)
	}
	// Retyping the declaration must not take the comment file with it.
	s.Submit("package P { }")
	if got := s.List(); len(got) != 2 || !strings.Contains(got[0], "notes about this project") {
		t.Fatalf("the comment file was deleted with the redeclaration: %v", got)
	}
}

// A file whose import names a root namespace a sibling file declares loads that
// sibling too, so the reference resolves as it does when the directory is named.
func TestLoadingOneFilePullsInTheSiblingsItImports(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Lib::*;\n    part w : Widget;\n}\n")
	writeFile(t, filepath.Join(dir, "parts", "lib.sysml"), "package Lib {\n    part def Widget;\n}\n")
	writeFile(t, filepath.Join(dir, "broken.sysml"), "package Broken {\n    part b : Nowhere;\n}\n")

	s := NewSession()
	rep, err := s.LoadPathsReport([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors {
		t.Errorf("load reported errors: %v", rep.Found)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 2 files:") || !strings.Contains(got, "lib.sysml") || strings.Contains(got, "broken.sysml") {
		t.Errorf("loaded = %q, want main and lib only", got)
	}
	if _, _, err := s.lookupSymbol("Lib::Widget"); err != nil {
		t.Errorf("Lib::Widget did not resolve: %v", err)
	}

	sum := NewSession()
	if _, err := sum.LoadFilesSummary([]string{main}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := sum.lookupSymbol("Lib::Widget"); err != nil {
		t.Errorf("Lib::Widget did not resolve through LoadFilesSummary: %v", err)
	}
}

func TestLoadFilePullsInTheSiblingsItImports(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Lib::*;\n    part w : Widget;\n}\n")
	writeFile(t, filepath.Join(dir, "parts", "lib.sysml"), "package Lib {\n    part def Widget;\n}\n")
	writeFile(t, filepath.Join(dir, "broken.sysml"), "package Broken {\n    part b : Nowhere;\n}\n")

	s := NewSession()
	out, err := s.LoadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	if diags := s.DiagnosticLines(); len(diags) != 0 {
		t.Errorf("load reported diagnostics: %v", diags)
	}
	if got := strings.Join(out, "\n"); !strings.Contains(got, "Main") || !strings.Contains(got, "Lib") || strings.Contains(got, "Broken") {
		t.Errorf("output = %q, want Main and Lib declared and not Broken", got)
	}
	if _, _, err := s.lookupSymbol("Lib::Widget"); err != nil {
		t.Errorf("Lib::Widget did not resolve: %v", err)
	}
	if _, _, err := s.lookupSymbol("Broken"); err == nil {
		t.Error("broken.sysml was loaded, want only main and lib")
	}
}

// A loaded file's qualified names are followed to its neighbours as its
// imports are: a library package naming another's view definition only by
// qualified name brings that package's file in, so the reference resolves.
func TestLoadingOneFilePullsInTheSiblingsItNamesByQualifiedName(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Method::*;\n    part p : Project;\n}\n")
	writeFile(t, filepath.Join(dir, "lib", "Method.sysml"), "library package Method {\n    part def Project {\n        view cover : MethodViews::ProjectView { expose this; }\n    }\n}\n")
	writeFile(t, filepath.Join(dir, "lib", "MethodViews.sysml"), "library package MethodViews {\n    private import Method::*;\n    view def ProjectView;\n}\n")
	writeFile(t, filepath.Join(dir, "lib", "Other.sysml"), "package Other {\n    view def ProjectView;\n}\n")

	s := NewSession()
	rep, err := s.LoadPathsReport([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors {
		t.Errorf("load reported errors: %v", rep.Found)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 3 files:") || !strings.Contains(got, "MethodViews.sysml") || strings.Contains(got, "Other.sysml") {
		t.Errorf("loaded = %q, want main, Method and MethodViews only", got)
	}
	if _, _, err := s.lookupSymbol("MethodViews::ProjectView"); err != nil {
		t.Errorf("MethodViews::ProjectView did not resolve: %v", err)
	}
}

// A qualified name an import already answers is not searched for: with
// Lib::Inner reached through Lib::*, Inner::Thing leaves an unrelated sibling
// declaring a root Inner alone, as the search is for what resolution left
// unresolved rather than for every root a file names.
func TestLoadingOneFileLeavesAloneTheSiblingsItsImportsAnswerFor(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Lib::*;\n    part t : Inner::Thing;\n}\n")
	writeFile(t, filepath.Join(dir, "lib.sysml"), "package Lib {\n    package Inner {\n        part def Thing;\n    }\n}\n")
	writeFile(t, filepath.Join(dir, "inner.sysml"), "package Inner {\n    part broken : Nowhere;\n}\n")

	s := NewSession()
	rep, err := s.LoadPathsReport([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors {
		t.Errorf("load reported errors: %v", rep.Found)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 2 files:") || !strings.Contains(got, "lib.sysml") || strings.Contains(got, "inner.sysml") {
		t.Errorf("loaded = %q, want main and lib only", got)
	}
}

// The files loaded for a reference are read for their own references in turn:
// a qualified name leads to a file whose import leads to a third.
func TestLoadingOneFileFollowsTheReferencesOfTheFilesItPulledIn(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    part p : Method::Project;\n}\n")
	writeFile(t, filepath.Join(dir, "lib", "Method.sysml"), "library package Method {\n    private import Gearbox::*;\n    part def Project :> Thing;\n}\n")
	writeFile(t, filepath.Join(dir, "lib", "Gearbox.sysml"), "library package Gearbox {\n    part def Thing;\n}\n")

	s := NewSession()
	rep, err := s.LoadPathsReport([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors {
		t.Errorf("load reported errors: %v", rep.Found)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 3 files:") || !strings.Contains(got, "Gearbox.sysml") {
		t.Errorf("loaded = %q, want main, Method and Gearbox", got)
	}
}

func TestReloadingAFileFindsTheRootItNoLongerDeclaresBesideIt(t *testing.T) {
	dir := t.TempDir()
	model := writeFile(t, filepath.Join(dir, "model.sysml"), "package Lib {\n    part def Old;\n}\n")

	s := NewSession()
	if _, err := s.LoadPathsReport([]string{model}); err != nil {
		t.Fatal(err)
	}
	writeFile(t, model, "package Main {\n    part x : Lib::Thing;\n}\n")
	writeFile(t, filepath.Join(dir, "lib.sysml"), "package Lib {\n    part def Thing;\n}\n")
	rep, err := s.LoadPathsReport([]string{model})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Errors {
		t.Errorf("reload reported errors: %v", rep.Found)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 2 files:") || !strings.Contains(got, "lib.sysml") {
		t.Errorf("loaded = %q, want model.sysml and lib.sysml", got)
	}
	if _, _, err := s.lookupSymbol("Lib::Thing"); err != nil {
		t.Errorf("Lib::Thing did not resolve: %v", err)
	}
}

func TestAnImportNoFileAnswersDoesNotKeepTheQualifiedNamesWaiting(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Missing::*;\n    part p : Available::Part;\n}\n")
	writeFile(t, filepath.Join(dir, "available.sysml"), "package Available {\n    part def Part;\n}\n")

	s := NewSession()
	rep, err := s.LoadPathsReport([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(rep.Loaded, "\n"); !strings.Contains(got, "loaded 2 files:") || !strings.Contains(got, "available.sysml") {
		t.Errorf("loaded = %q, want main and available", got)
	}
	found := strings.Join(rep.Found, "\n")
	if !strings.Contains(found, "unresolved reference: Missing") || strings.Contains(found, "Available") {
		t.Errorf("want Missing alone unresolved:\n%s", found)
	}
	if _, _, err := s.lookupSymbol("Available::Part"); err != nil {
		t.Errorf("Available::Part did not resolve: %v", err)
	}
}

func TestLoadFilesSummarySummarizesThePulledFilesToo(t *testing.T) {
	dir := t.TempDir()
	main := writeFile(t, filepath.Join(dir, "main.sysml"), "package Main {\n    private import Lib::*;\n    part w : Widget;\n}\n")
	writeFile(t, filepath.Join(dir, "lib.sysml"), "package Lib {\n    part def Widget;\n}\n")

	s := NewSession()
	out, err := s.LoadFilesSummary([]string{main})
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(out, "\n")
	if !strings.Contains(got, "package Main") || !strings.Contains(got, "package Lib") {
		t.Errorf("summary = %q, want Main and the pulled Lib summarized", got)
	}
}
