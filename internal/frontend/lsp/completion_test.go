package lsp

import (
	"context"
	"sort"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

func TestCompletionIncludesMembersAndKeywords(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	// Use an absolute name so uri.File(name).FsPath() round-trips to the
	// same key the document was opened under.
	name := uri.File("/tmp/c.sysml").FsPath()
	src := "package Alpha { namespace Nested; }\n"
	ws.Open(name, []byte(src), 1)

	// Cursor at end of file (top-level scope).
	pos := offsetToPosition([]byte(src), len(src))
	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     pos,
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	if list == nil {
		t.Fatal("Completion returned nil list")
	}

	labels := map[string]protocol.CompletionItemKind{}
	for _, it := range list.Items {
		labels[it.Label] = it.Kind
	}
	if _, ok := labels["Alpha"]; !ok {
		t.Error("completion missing member 'Alpha'")
	}
	if k := labels["package"]; k != protocol.CompletionItemKindKeyword {
		t.Errorf("'package' kind = %v, want Keyword", k)
	}
	if list.IsIncomplete {
		t.Error("IsIncomplete = true, want false")
	}
}

func TestCompletionUnknownDocStillReturnsKeywords(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("missing.sysml")},
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	if list == nil || len(list.Items) == 0 {
		t.Fatal("expected keyword completions even for unknown doc")
	}
	found := false
	for _, it := range list.Items {
		if it.Label == "package" && it.Kind == protocol.CompletionItemKindKeyword {
			found = true
		}
	}
	if !found {
		t.Error("keyword 'package' not offered for unknown doc")
	}
}

const completionSrc = `package P {
	part def Wheel {
		attribute pressure;
	}
	// A vehicle under test.
	part def Vehicle {
		part wheel : Wheel;
		action drive;
	}
	part v : Vehicle;
	part done : Vehicle {
		v.
	}
}
`

// completionAt returns the completion items offered with the cursor placed
// right after the first occurrence of marker in src, keyed by label.
func completionAt(t *testing.T, src, marker string) map[string]protocol.CompletionItem {
	t.Helper()
	return completionAtFor(t, src, marker, false)
}

// completionAtFor is completionAt for a client that does or does not render
// Markdown in completion item documentation.
func completionAtFor(t *testing.T, src, marker string, markdown bool) map[string]protocol.CompletionItem {
	t.Helper()
	return completionInFile(t, "/tmp/completion.sysml", src, marker, markdown)
}

// completionInFile is completionAtFor for a document of the given path, whose extension picks the language.
func completionInFile(t *testing.T, path, src, marker string, markdown bool) map[string]protocol.CompletionItem {
	t.Helper()
	cut := strings.Index(src, marker)
	if cut < 0 {
		t.Fatalf("marker %q not found in source", marker)
	}
	ws := model.NewWorkspace()
	s := NewServer(ws)
	if markdown {
		initMarkdownCompletion(t, s)
	}
	name := uri.File(path).FsPath()
	ws.Open(name, []byte(src), 1)

	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), cut+len(marker)),
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	if list == nil {
		t.Fatal("Completion returned nil list")
	}
	items := map[string]protocol.CompletionItem{}
	for _, it := range list.Items {
		items[it.Label] = it
	}
	return items
}

func TestCompletionCarriesKindDetailAndDocumentation(t *testing.T) {
	t.Parallel()
	items := completionAt(t, completionSrc, "part v : Vehicle;")

	def, ok := items["Vehicle"]
	if !ok {
		t.Fatal("completion missing 'Vehicle'")
	}
	if def.Kind != protocol.CompletionItemKindClass {
		t.Errorf("'Vehicle' kind = %v, want Class", def.Kind)
	}
	if optString(def.Detail) != "part def" {
		t.Errorf("'Vehicle' detail = %q, want %q", optString(def.Detail), "part def")
	}
	if doc, _ := def.Documentation.(*protocol.MarkupContent); !strings.Contains(doc.Value, "A vehicle under test.") {
		t.Errorf("'Vehicle' documentation = %#v, want the declaration's comment", def.Documentation)
	}

	usage, ok := items["v"]
	if !ok {
		t.Fatal("completion missing 'v'")
	}
	if usage.Kind != protocol.CompletionItemKindField {
		t.Errorf("'v' kind = %v, want Field", usage.Kind)
	}
	if optString(usage.Detail) != "part : Vehicle" {
		t.Errorf("'v' detail = %q, want %q", optString(usage.Detail), "part : Vehicle")
	}
}

func TestCompletionOnDotOffersMembersOfType(t *testing.T) {
	t.Parallel()
	items := completionAt(t, completionSrc, "\t\tv.")

	wheel, ok := items["wheel"]
	if !ok {
		t.Fatalf("completion after 'v.' missing 'wheel'; got %v", labelsOf(items))
	}
	if optString(wheel.Detail) != "part : Wheel" {
		t.Errorf("'wheel' detail = %q, want %q", optString(wheel.Detail), "part : Wheel")
	}
	if drive, ok := items["drive"]; !ok {
		t.Error("completion after 'v.' missing 'drive'")
	} else if drive.Kind != protocol.CompletionItemKindMethod {
		t.Errorf("'drive' kind = %v, want Method", drive.Kind)
	}
	if _, ok := items["package"]; ok {
		t.Error("completion after 'v.' offered the keyword 'package'")
	}
	if _, ok := items["Vehicle"]; ok {
		t.Error("completion after 'v.' offered the in-scope name 'Vehicle'")
	}
}

func TestCompletionOnDotOffersNestedMembers(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "\t\tv.\n", "\t\tv.wheel.\n", 1)
	items := completionAt(t, src, "v.wheel.")
	if _, ok := items["pressure"]; !ok {
		t.Errorf("completion after 'v.wheel.' missing 'pressure'; got %v", labelsOf(items))
	}
}

// A collection body's parameter is in scope inside the body, so a member read through it
// completes by the parameter's declared type or, when it declares none, the collection's.
func TestCompletionOnDotOffersMembersOfABodyParameter(t *testing.T) {
	t.Parallel()
	for _, body := range []string{"in v : Vehicle; v.", "in u; u."} {
		src := "package P {\n" +
			"\tpart def Vehicle { attribute mass : ScalarValues::Real; }\n" +
			"\tpart vs : Vehicle[*];\n" +
			"\tattribute m = vs.{ " + body + " };\n" +
			"}\n"
		items := completionAt(t, src, body)
		mass, ok := items["mass"]
		if !ok {
			t.Errorf("completion after %q missing 'mass'; got %v", body, labelsOf(items))
			continue
		}
		if mass.Kind != protocol.CompletionItemKindProperty {
			t.Errorf("'mass' kind after %q = %v, want Property", body, mass.Kind)
		}
	}
}

func TestCompletionOnDotOutsideABodyKeepsTheOuterName(t *testing.T) {
	t.Parallel()
	const decls = "\tpart def Vehicle { attribute mass : ScalarValues::Real; }\n" +
		"\tpart def Engine { attribute power : ScalarValues::Real; }\n"
	for _, tc := range []struct{ name, model, marker string }{
		{"parameter value", "\tpart vs : Vehicle[*];\n\tpart v : Engine;\n" +
			"\tattribute m = vs.{ in v : Vehicle = v.; v.mass };\n", "= v."},
		{"for collection", "\taction def A {\n\t\tpart x : Engine;\n" +
			"\t\tfor y : Vehicle in x.p { part x : Vehicle; }\n\t}\n", "in x.p"},
		{"while condition", "\taction def A {\n\t\tpart x : Engine;\n" +
			"\t\twhile x.p { part x : Vehicle; }\n\t}\n", "while x.p"},
		{"until condition", "\taction def A {\n\t\tpart x : Engine;\n" +
			"\t\tloop { part x : Vehicle; } until x.p;\n\t}\n", "until x.p"},
	} {
		items := completionAt(t, "package P {\n"+decls+tc.model+"}\n", tc.marker)
		if _, ok := items["power"]; !ok {
			t.Errorf("%s: completion after %q missing the outer 'power'; got %v", tc.name, tc.marker, labelsOf(items))
		}
		if _, ok := items["mass"]; ok {
			t.Errorf("%s: completion after %q offers the body's 'mass'", tc.name, tc.marker)
		}
	}
}

// A `for` loop owns its sequence beside its variable (SysML v2 §8.2.2.17.7 ForLoopNode), so the
// sequence names the variable ahead of an outer feature of that name.
func TestCompletionOnDotInAForSequenceNamesTheLoopVariable(t *testing.T) {
	t.Parallel()
	items := completionAt(t, "package P {\n"+
		"\tpart def Vehicle { attribute mass : ScalarValues::Real; }\n"+
		"\tpart def Engine { attribute power : ScalarValues::Real; }\n"+
		"\taction def A {\n\t\tpart x : Engine;\n\t\tfor x : Vehicle in x.p { }\n\t}\n}\n", "in x.p")
	if _, ok := items["mass"]; !ok {
		t.Errorf("completion in the sequence missing the variable's 'mass'; got %v", labelsOf(items))
	}
	if _, ok := items["power"]; ok {
		t.Errorf("completion in the sequence offers the outer 'power'")
	}
}

// A body expression written in the sequence declares its own parameters, which completion inside it reads.
func TestCompletionOnDotInABodyExpressionOfAForSequence(t *testing.T) {
	t.Parallel()
	items := completionAt(t, "package P {\n"+
		"\tprivate import ControlFunctions::*;\n"+
		"\tpart def Vehicle { attribute mass : ScalarValues::Real; }\n"+
		"\taction def A {\n\t\tpart vs : Vehicle[*];\n\t\tfor x in vs->select { in y : Vehicle; y.m } { }\n\t}\n}\n", "y.m")
	if _, ok := items["mass"]; !ok {
		t.Errorf("completion in a body expression of the sequence missing 'mass'; got %v", labelsOf(items))
	}
}

func TestCompletionOnDotStillFiltersOnTheTypedPrefix(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "\t\tv.\n", "\t\tv.whe\n", 1)
	items := completionAt(t, src, "v.whe")
	if _, ok := items["wheel"]; !ok {
		t.Errorf("completion after 'v.whe' missing 'wheel'; got %v", labelsOf(items))
	}
}

func TestCompletionOffersLibrarySymbols(t *testing.T) {
	t.Parallel()
	items := completionAt(t, completionSrc, "part v : Vehicle;")
	if _, ok := items["ScalarValues"]; !ok {
		t.Errorf("completion missing library package 'ScalarValues'; got %v", labelsOf(items))
	}
}

func TestCompletionOnQualifiedNameOffersLibraryMembers(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "\t\tv.\n", "\t\tattribute x : ScalarValues::\n", 1)
	items := completionAt(t, src, "ScalarValues::")
	realItem, ok := items["Real"]
	if !ok {
		t.Fatalf("completion after 'ScalarValues::' missing 'Real'; got %v", labelsOf(items))
	}
	if realItem.Kind == protocol.CompletionItemKindKeyword {
		t.Errorf("'Real' kind = %v, want a declaration kind", realItem.Kind)
	}
}

func TestCompletionUnresolvedPathOffersNothing(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "\t\tv.\n", "\t\tnosuch.\n", 1)
	if items := completionAt(t, src, "nosuch."); len(items) != 0 {
		t.Errorf("completion after an unresolved path offered %v", labelsOf(items))
	}
}

// A private import surfaces names at the root of the index; KerML 8.2.3.3 keeps
// them out of every other document, so completion must not offer them there.
func TestCompletionHidesAnotherDocumentsPrivateImport(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	importer := uri.File("/tmp/importer.sysml").FsPath()
	ws.Open(importer, []byte("private import ScalarValues::*;\npackage Importer;\n"), 1)

	other := uri.File("/tmp/other.sysml").FsPath()
	src := "package Other {\n\t\n}\n"
	ws.Open(other, []byte(src), 1)

	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(other)},
			Position:     offsetToPosition([]byte(src), strings.Index(src, "\t")+1),
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	for _, it := range list.Items {
		if it.Label == "Real" {
			t.Error("completion offered 'Real', which only another document's private import surfaced")
		}
	}
}

// A private import is visible inside the document that wrote it, so completion
// there must offer the names it brought in.
func TestCompletionOffersTheDocumentsOwnPrivateImport(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/importer.sysml").FsPath()
	src := "private import ScalarValues::*;\npackage Importer {\n\t\n}\n"
	ws.Open(name, []byte(src), 1)

	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), strings.Index(src, "\t")+1),
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	for _, it := range list.Items {
		if it.Label == "Real" {
			return
		}
	}
	t.Error("completion missing 'Real', which this document's own private import surfaced")
}

// A name a package's own private import brought in is a member of it only from
// within (KerML 8.2.3.3), so `Mid::` offers it inside Mid and nowhere else.
func TestCompletionOnQualifiedNameHidesPrivateImports(t *testing.T) {
	t.Parallel()
	src := "package Mid {\n\tprivate import ScalarValues::*;\n\tpart def Own;\n\tpackage Inner {\n\t\tpart p : Mid::\n\t}\n}\npackage Out {\n\tpart q : Mid::\n}\n"

	inside := completionAt(t, src, "part p : Mid::")
	if _, ok := inside["Real"]; !ok {
		t.Errorf("completion inside Mid missing privately imported 'Real'; got %v", labelsOf(inside))
	}

	outside := completionAt(t, src, "part q : Mid::")
	if _, ok := outside["Real"]; ok {
		t.Error("completion outside Mid offered 'Real', which only Mid's private import surfaced")
	}
	if _, ok := outside["Own"]; !ok {
		t.Errorf("completion outside Mid missing 'Own'; got %v", labelsOf(outside))
	}
}

// The dot in a numeric literal is not a member access, so completion there must
// still offer the ordinary scope and keyword list.
func TestCompletionAfterNumericLiteralOffersTheScopeList(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "\t\tv.\n", "\t\tattribute mass = 1.\n", 1)
	items := completionAt(t, src, "= 1.")
	if _, ok := items["package"]; !ok {
		t.Errorf("completion after '1.' missing keywords; got %v", labelsOf(items))
	}
	if _, ok := items["Vehicle"]; !ok {
		t.Errorf("completion after '1.' missing in-scope name 'Vehicle'; got %v", labelsOf(items))
	}
}

func TestMemberPathBefore(t *testing.T) {
	t.Parallel()
	cases := []struct {
		text string
		want []string
	}{
		{"v.", []string{"v"}},
		{"v.whe", []string{"v"}},
		{"a.b.c.", []string{"a", "b", "c"}},
		{"A::B::", []string{"A", "B"}},
		{"A::b.", []string{"A", "b"}},
		{"= 1.", nil},
		{"= 2.5", nil},
		{"x1.", []string{"x1"}},
		{"part x", nil},
		{"", nil},
		{".", nil},
	}
	for _, tc := range cases {
		got, ok := memberPathBefore([]byte(tc.text), len(tc.text))
		if ok != (tc.want != nil) {
			t.Errorf("memberPathBefore(%q) ok = %v, want %v", tc.text, ok, tc.want != nil)
			continue
		}
		if len(got) != len(tc.want) {
			t.Errorf("memberPathBefore(%q) = %v, want %v", tc.text, got, tc.want)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("memberPathBefore(%q) = %v, want %v", tc.text, got, tc.want)
				break
			}
		}
	}
}

// A short name is a name the element is referable by, so completion must offer
// it alongside the long name, both in scope and as a member.
func TestCompletionOffersShortNames(t *testing.T) {
	t.Parallel()
	src := strings.Replace(completionSrc, "part def Vehicle {", "part def <veh> Vehicle {", 1)
	src = strings.Replace(src, "part wheel : Wheel;", "part <w> wheel : Wheel;", 1)

	items := completionAt(t, src, "part v : Vehicle;")
	short, ok := items["veh"]
	if !ok {
		t.Fatalf("completion missing short name 'veh'; got %v", labelsOf(items))
	}
	if short.Kind != protocol.CompletionItemKindClass || optString(short.Detail) != "part def" {
		t.Errorf("'veh' = kind %v detail %q, want the same as 'Vehicle'", short.Kind, optString(short.Detail))
	}

	members := completionAt(t, src, "v.")
	if _, ok := members["w"]; !ok {
		t.Errorf("member completion missing short name 'w'; got %v", labelsOf(members))
	}
}

func labelsOf(items map[string]protocol.CompletionItem) []string {
	out := make([]string, 0, len(items))
	for label := range items {
		out = append(out, label)
	}
	sort.Strings(out)
	return out
}

// initMarkdownCompletion initializes s as a client that renders Markdown in
// completion item documentation.
func initMarkdownCompletion(t *testing.T, s *Server) {
	t.Helper()
	_, err := s.Initialize(context.Background(), &protocol.InitializeParams{
		Capabilities: protocol.ClientCapabilities{
			TextDocument: &protocol.TextDocumentClientCapabilities{
				Completion: &protocol.CompletionClientCapabilities{
					CompletionItem: &protocol.ClientCompletionItemOptions{
						DocumentationFormat: []protocol.MarkupKind{protocol.MarkupKindMarkdown, protocol.MarkupKindPlainText},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
}

const documentedSrc = `package P {
	part def Wheel {
		doc /* A wheel. */
		doc /* Load-bearing. */
	}
	/* A comment of P, about P. */
	//* Carries the wheels.
	   Two axles. */
	part def Vehicle;
	part v : Vehicle;
}
`

// Markdown documentation reads as prose: each owned doc is an undelimited paragraph,
// a note keeps its line breaks, and the namespace's bare comment is not shown.
func TestCompletionDocumentationIsProseWhenTheClientRendersMarkdown(t *testing.T) {
	t.Parallel()
	items := completionAtFor(t, documentedSrc, "part v : Vehicle;", true)

	wheel, ok := items["Wheel"]
	if !ok {
		t.Fatal("completion missing 'Wheel'")
	}
	doc, ok := wheel.Documentation.(*protocol.MarkupContent)
	if !ok {
		t.Fatalf("'Wheel' documentation = %#v, want MarkupContent", wheel.Documentation)
	}
	if doc.Kind != protocol.MarkupKindMarkdown {
		t.Errorf("'Wheel' documentation kind = %q, want %q", doc.Kind, protocol.MarkupKindMarkdown)
	}
	if doc.Value != "A wheel.\n\nLoad-bearing." {
		t.Errorf("'Wheel' documentation = %q, want two undelimited paragraphs", doc.Value)
	}

	vehicle, ok := items["Vehicle"]
	if !ok {
		t.Fatal("completion missing 'Vehicle'")
	}
	vdoc, _ := vehicle.Documentation.(*protocol.MarkupContent)
	if vdoc.Value != "Carries the wheels.  \nTwo axles." {
		t.Errorf("'Vehicle' documentation = %q, want the block note alone, with its line break kept", vdoc.Value)
	}
}

// A client that never advertised Markdown keeps the plain text it can render.
func TestCompletionDocumentationStaysPlainTextWithoutMarkdown(t *testing.T) {
	t.Parallel()
	items := completionAtFor(t, documentedSrc, "part v : Vehicle;", false)
	doc, _ := items["Wheel"].Documentation.(*protocol.MarkupContent)
	if doc.Kind != protocol.MarkupKindPlainText {
		t.Errorf("documentation kind = %q, want %q", doc.Kind, protocol.MarkupKindPlainText)
	}
	if !strings.Contains(doc.Value, "A wheel.") {
		t.Errorf("documentation = %q, want the declaration's comment", doc.Value)
	}
}

// A root-level name two imports bring as distinct elements is hidden from the
// document's root namespace, so completion does not offer it there.
func TestCompletionOmitsHiddenRootImports(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/hidden.sysml").FsPath()
	src := "package Left { part def Engine; }\npackage Right { part def Engine; }\nprivate import Left::*;\nprivate import Right::*;\npart e : Eng"
	ws.Open(name, []byte(src), 1)

	pos := offsetToPosition([]byte(src), len(src))
	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     pos,
		},
	})
	if err != nil {
		t.Fatalf("Completion err = %v", err)
	}
	labels := map[string]bool{}
	for _, it := range list.Items {
		labels[it.Label] = true
	}
	if labels["Engine"] {
		t.Error("completion offers the hidden 'Engine'")
	}
	for _, want := range []string{"Left", "Right", "e"} {
		if !labels[want] {
			t.Errorf("completion missing %q", want)
		}
	}
}

// A namespace that hides an imported name has no member of it, so completing
// a qualified name under it does not offer the name; the namespaces that own
// the elements still do.
func TestCompletionOmitsHiddenQualifiedMembers(t *testing.T) {
	t.Parallel()
	src := "package Left { part def Engine; part def Wheel; }\npackage Right { part def Engine; }\npackage Both { public import Left::*; public import Right::*; }\npart b : Both::\npart l : Left::\n"
	both := completionAt(t, src, "part b : Both::")
	if _, ok := both["Engine"]; ok {
		t.Error("completion under Both:: offers the hidden 'Engine'")
	}
	if _, ok := both["Wheel"]; !ok {
		t.Errorf("completion under Both:: missing 'Wheel'; got %v", labelsOf(both))
	}
	left := completionAt(t, src, "part l : Left::")
	if _, ok := left["Engine"]; !ok {
		t.Errorf("completion under Left:: missing 'Engine'; got %v", labelsOf(left))
	}
}

// An element a hiding re-export cannot bring is still offered where a direct
// import of its own namespace brings it.
func TestCompletionOffersDirectImportBesideHidingReexport(t *testing.T) {
	t.Parallel()
	src := "package Left { part def Engine; }\npackage Right { part def Engine; }\npackage Both { public import Left::*; public import Right::*; }\nprivate import Both::*;\nprivate import Left::*;\npart e : Eng"
	items := completionAt(t, src, "part e : Eng")
	if _, ok := items["Engine"]; !ok {
		t.Errorf("completion missing 'Engine', which import Left::* brings; got %v", labelsOf(items))
	}
}

// An unrelated recursive import beside a hiding re-export brings nothing under
// the hidden name, so qualified completion into the importer still omits it.
func TestCompletionIgnoresUnrelatedRecursiveImportRoute(t *testing.T) {
	t.Parallel()
	src := "package Left { part def Engine; }\npackage Right { part def Engine; }\npackage Both { public import Left::*; public import Right::*; }\npackage Other { part def Wheel; package Inner { part def Axle; } }\npackage Use { public import Both::*; public import Other::**; }\npart u : Use::\npart o : Other::\n"
	use := completionAt(t, src, "part u : Use::")
	if _, ok := use["Engine"]; ok {
		t.Error("completion under Use:: offers the hidden 'Engine'")
	}
	other := completionAt(t, src, "part o : Other::")
	if _, ok := other["Wheel"]; !ok {
		t.Errorf("completion under Other:: missing 'Wheel'; got %v", labelsOf(other))
	}
}

// A redefining feature that declares no name of its own is offered under the
// short name it takes from the redefined feature (KerML
// Feature::effectiveShortName), not only under the name, and the redefined
// feature itself is not offered beside it.
func TestCompletionOnDotOffersTheDerivedShortName(t *testing.T) {
	t.Parallel()
	const src = `package P {
	part def TMS { attribute mass; }
	part def ADS { part <tms> t : TMS; }
	part gear : ADS { part :>> t { } }
	part ctx {
		ref part sua :> gear;
		sua.
	}
}
`
	items := completionAt(t, src, "\t\tsua.")
	for _, label := range []string{"tms", "t"} {
		if _, ok := items[label]; !ok {
			t.Errorf("completion after 'sua.' missing %q; got %v", label, labelsOf(items))
		}
	}
}

// TestCompletionDetailWritesTheAbstractKeyword pins the completion detail as
// the notation writes an abstract or variation declaration.
func TestCompletionDetailWritesTheAbstractKeyword(t *testing.T) {
	t.Parallel()
	src := "package P {\n\tabstract part def Vehicle;\n\tvariation part def Models :> Vehicle;\n\tabstract part fleet : Vehicle;\n\tpart v : Vehicle;\n}\n"
	items := completionAt(t, src, "part v : Vehicle;")
	for label, want := range map[string]string{"Vehicle": "abstract part def", "Models": "variation part def", "fleet": "abstract part : Vehicle"} {
		it, ok := items[label]
		if !ok {
			t.Errorf("completion missing %q", label)
			continue
		}
		if optString(it.Detail) != want {
			t.Errorf("%q detail = %q, want %q", label, optString(it.Detail), want)
		}
	}
}

// After `u.` the subject is offered as the role the case declares and as the library's
// `subj`, which the chain still reads through the library usage `u` subsets; the pilot
// accepts both `u.s` and `u.subj`.
func TestCompletionOnDotOffersARoleUnderBothItsNames(t *testing.T) {
	t.Parallel()
	src := `package P {
	use case def U {
		subject s : ScalarValues::Integer;
	}
	use case u : U;
	part reader {
		u.
	}
}
`
	items := completionAt(t, src, "\t\tu.")
	if _, ok := items["s"]; !ok {
		t.Errorf("completion after 'u.' missing the declared subject 's'; got %v", labelsOf(items))
	}
	if _, ok := items["subj"]; !ok {
		t.Errorf("completion after 'u.' missing 'subj', which the chain u.subj reads; got %v", labelsOf(items))
	}
}

// A standard-library candidate carries its own doc, read from the bundled
// library text, as hover shows it.
func TestCompletionDocumentsAStandardLibraryCandidate(t *testing.T) {
	t.Parallel()
	src := "package Q {\n\tattribute a : Base::Anyth;\n}\n"
	items := completionAtFor(t, src, "Base::Anyth", true)
	item, ok := items["Anything"]
	if !ok {
		t.Fatalf("Anything not offered among %d items", len(items))
	}
	doc, ok := item.Documentation.(*protocol.MarkupContent)
	if !ok || doc == nil {
		t.Fatalf("Anything documentation = %#v, want Markdown", item.Documentation)
	}
	if !strings.Contains(doc.Value, "Anything is the top level generalized type in the language.") || strings.Contains(doc.Value, "Base package") {
		t.Errorf("Anything documentation = %q, want its own doc only", doc.Value)
	}
}

// Where a filter decides which namespace a wildcard import's target names, the
// index registers nothing under the importer for name lookup to read, so completion
// asks name lookup for the names the import may bring: it offers the one the
// import does bring, and not the one of the namespace the filter rejects.
func TestCompletionOffersWhatAnImportBelowAFilteredNameBrings(t *testing.T) {
	t.Parallel()
	src := "package Meta { metadata def Mark; }\n" +
		"package R { package X { part def Rejected; } }\n" +
		"package P {\n\tpackage X { part def Brought; }\n" +
		"\tpackage K {\n\t\tprivate import R::X;\n\t\tfilter @Meta::Mark;\n" +
		"\t\tpackage N { public import X::*; }\n\t}\n" +
		"\tpart p : K::N::\n}\n"
	items := completionAt(t, src, "part p : K::N::")
	if _, ok := items["Brought"]; !ok {
		t.Errorf("completion missing 'Brought', which N's import brings; got %v", labelsOf(items))
	}
	if _, ok := items["Rejected"]; ok {
		t.Error("completion offered 'Rejected', a member of the namespace K's filter rejects")
	}
}

// The index registers nothing a recursive import brings, so completion asks name
// lookup for the names of what the imports bring below a namespace one reaches: it
// offers a member nested below the imported namespace, and not a name two imports
// bring different elements under.
func TestCompletionOffersWhatARecursiveImportBrings(t *testing.T) {
	t.Parallel()
	src := "package A { part def Twice; part def Only; }\n" +
		"package X { part def Twice; package Inner { part def Nested; } }\n" +
		"package App { public import A::*; public import X::**; }\n" +
		"package Far { public import App::*; }\n" +
		"package P {\n\tpart p : App::\n\tpart q : Far::\n}\n"
	for _, at := range []string{"part p : App::", "part q : Far::"} {
		items := completionAt(t, src, at)
		for _, name := range []string{"Only", "Inner", "Nested"} {
			if _, ok := items[name]; !ok {
				t.Errorf("%s: completion missing %q, which the imports bring; got %v", at, name, labelsOf(items))
			}
		}
		if _, ok := items["Twice"]; ok {
			t.Errorf("%s: completion offered 'Twice', which A and X each declare", at)
		}
	}
}

func TestCompletionOffersWhatANamedImportOfARecursivelyImportedMemberBrings(t *testing.T) {
	t.Parallel()
	src := "package X { part def Top; package Inner { part def Nested; } }\n" +
		"package M { public import X::**; }\n" +
		"package A { part def Only; }\n" +
		"package Both { public import M::Nested; public import A::*; }\n" +
		"package P {\n\tpart p : Both::\n}\n"
	items := completionAt(t, src, "part p : Both::")
	for _, name := range []string{"Only", "Nested"} {
		if _, ok := items[name]; !ok {
			t.Errorf("completion missing %q, which the imports bring; got %v", name, labelsOf(items))
		}
	}
	if _, ok := items["Top"]; ok {
		t.Errorf("completion offered 'Top', which no import of Both brings")
	}
}

// Below a model package of a library package's name, completion offers what a name
// reads as there: the element the model imports, not the library's member of the name.
func TestCompletionOffersAModelImportOverALibraryMemberOfItsName(t *testing.T) {
	t.Parallel()
	src := "package Other { part def Real { attribute mine = 1; } }\n" +
		"package ScalarValues { public import Other::Real; }\n" +
		"package P {\n\tpart p : ScalarValues::\n}\n"
	items := completionAt(t, src, "part p : ScalarValues::")
	item, ok := items["Real"]
	if !ok {
		t.Fatalf("completion missing 'Real'; got %v", labelsOf(items))
	}
	if detail := optString(item.Detail); detail != "part def" {
		t.Errorf("completion offers Real as a %q, want the part def the model imports", detail)
	}
	// A reference by ScalarValues::Integer does not resolve there (KerML 8.2.3.5), so it is not offered.
	if _, ok := items["Integer"]; ok {
		t.Errorf("completion offers 'Integer', which the model package has no member under; got %v", labelsOf(items))
	}
}

// Below such a model package, completion offers an alias under the alias's name and not its
// target's, which the package has no member under, and a request keeps nothing in the resolver.
func TestCompletionBelowAModelPackageOfALibraryNameOffersAnAliasAsItself(t *testing.T) {
	t.Parallel()
	src := "package Other { part def Custom; }\n" +
		"package ScalarValues { alias Real for Other::Custom; }\n" +
		"package P {\n\tpart p : ScalarValues::\n}\n"
	items := completionAt(t, src, "part p : ScalarValues::")
	if item, ok := items["Real"]; !ok || optString(item.Detail) != "alias" {
		t.Errorf("completion offers Real as %q (offered: %t), want the alias; got %v", optString(item.Detail), ok, labelsOf(items))
	}
	if _, ok := items["Custom"]; ok {
		t.Errorf("completion offers 'Custom', which ScalarValues::Custom does not resolve to; got %v", labelsOf(items))
	}
}

// A quoted name that spells `::` is offered whole, and under its short name: the part
// after its last `::` is no name of it.
func TestCompletionOffersAQuotedNameSpellingASeparatorWhole(t *testing.T) {
	t.Parallel()
	src := "package Lib { part def <Spare> 'pkg::T'; }\n" +
		"package Far { public import Lib::*; }\n" +
		"package P {\n\tpart p : Far::\n}\n"
	items := completionAt(t, src, "part p : Far::")
	for _, name := range []string{"pkg::T", "Spare"} {
		if _, ok := items[name]; !ok {
			t.Errorf("completion missing %q; got %v", name, labelsOf(items))
		}
	}
	if _, ok := items["T"]; ok {
		t.Errorf("completion offers 'T', which Far::T does not resolve to; got %v", labelsOf(items))
	}
}

// A name that is no basic name is inserted quoted, so what is completed reads as that
// one name: `Far::pkg::T` would name the T of a pkg, and `a b` is no name at all.
func TestCompletionInsertsANameNeedingQuotesQuoted(t *testing.T) {
	t.Parallel()
	src := "package Lib { part def <Spare> 'pkg::T'; part def 'a b'; part def Plain; part def <'s n'> Short; }\n" +
		"package Far { public import Lib::*; alias 'an alias' for Lib::Plain; package pkg { part def T; } }\n" +
		"package P {\n\tpart p : Far::\n}\n"
	items := completionAt(t, src, "part p : Far::")
	for label, want := range map[string]string{
		"pkg::T": "'pkg::T'", "a b": "'a b'", "s n": "'s n'", "an alias": "'an alias'",
		"Plain": "", "Spare": "", "Short": "", "pkg": "",
	} {
		item, ok := items[label]
		if !ok {
			t.Errorf("completion missing %q; got %v", label, labelsOf(items))
			continue
		}
		if got, _ := item.InsertText.Get(); got != want {
			t.Errorf("%q inserts %q, want %q", label, got, want)
		}
	}
}

// A name spelling a keyword is another word than the keyword: `'part'` is offered
// quoted beside `part`, which stays offered.
func TestCompletionOffersAKeywordBesideANameSpellingIt(t *testing.T) {
	t.Parallel()
	src := "package P {\n\tpart def 'part';\n\tpart def Plain;\n\t\n}\n"
	cut := strings.Index(src, "\t\n") + 1
	ws := model.NewWorkspace()
	s := NewServer(ws)
	name := uri.File("/tmp/completion.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	list, err := completions(t, s, context.Background(), &protocol.CompletionParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), cut),
		},
	})
	if err != nil || list == nil {
		t.Fatalf("Completion = %v, %v", list, err)
	}
	var keyword, named int
	for _, item := range list.Items {
		if item.Label != "part" {
			continue
		}
		switch inserted, _ := item.InsertText.Get(); {
		case item.Kind == protocol.CompletionItemKindKeyword && inserted == "":
			keyword++
		case inserted == "'part'":
			named++
		default:
			t.Errorf("part is offered as %v inserting %q", item.Kind, inserted)
		}
	}
	if keyword != 1 || named != 1 {
		t.Errorf("part is offered %d times as the keyword and %d as the name, want once each", keyword, named)
	}
}
