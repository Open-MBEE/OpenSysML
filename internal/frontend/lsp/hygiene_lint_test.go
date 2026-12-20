package lsp

import (
	"context"
	"slices"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// hygieneServer is a server whose workspace keeps the opt-in lints named.
func hygieneServer(t *testing.T, lints ...string) (*Server, *model.Workspace) {
	t.Helper()
	ws := model.NewWorkspace(model.WithEnabledLints(lints...))
	return NewServer(ws), ws
}

// fixesOf asks for the quick fixes of the whole of the named document.
func fixesOf(t *testing.T, s *Server, name string) []protocol.CodeAction {
	t.Helper()
	acts, err := codeActions(t, s, context.Background(), &protocol.CodeActionParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
		Range:        wholeFile,
		Context:      protocol.CodeActionContext{Only: []protocol.CodeActionKind{protocol.CodeActionKindQuickFix}},
	})
	if err != nil {
		t.Fatalf("CodeAction err = %v", err)
	}
	return acts
}

// codesOf lists the lint codes reported for the named document, sorted.
func codesOf(ws *model.Workspace, name string) []string {
	var out []string
	for _, d := range ws.Diagnostics(name) {
		out = append(out, d.Code)
	}
	slices.Sort(out)
	return out
}

func TestHygieneLintsAreOffUntilEnabled(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    part def vehicle;\n    enum def Color;\n}\n"
	name := uri.File("/tmp/hygiene_off.sysml").FsPath()
	s, ws := hygieneServer(t)
	ws.Open(name, []byte(src), 1)
	if got := codesOf(ws, name); len(got) != 0 {
		t.Fatalf("diagnostics with no lint enabled = %v", got)
	}
	if acts := fixesOf(t, s, name); len(acts) != 0 {
		t.Fatalf("quick fixes with no lint enabled = %+v", acts)
	}
	if err := ws.SetEnabledLints([]string{passes.CodeMissingDoc, passes.CodeEmptyEnum}); err != nil {
		t.Fatal(err)
	}
	want := []string{passes.CodeEmptyEnum, passes.CodeMissingDoc, passes.CodeMissingDoc}
	if got := codesOf(ws, name); !slices.Equal(got, want) {
		t.Fatalf("diagnostics = %v, want %v", got, want)
	}
}

func TestCodeActionAddsDocumentationStub(t *testing.T) {
	t.Parallel()
	const file = "/tmp/hygiene_doc.sysml"
	const src = "package P {\n    part def Wheel {\n        attribute size;\n    }\n    part w : Wheel;\n}\n"
	s, ws := hygieneServer(t, passes.CodeMissingDoc)
	name := uri.File(file).FsPath()
	ws.Open(name, []byte(src), 1)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Add a documentation stub" {
		t.Fatalf("actions = %+v, want the documentation stub", acts)
	}
	got := apply(t, src, edit(t, acts[0], file))
	const want = "package P {\n    part def Wheel {\n        doc /* TODO: describe Wheel */\n        attribute size;\n    }\n    part w : Wheel;\n}\n"
	if got != want {
		t.Fatalf("fixed to %q, want %q", got, want)
	}
	ws.Open(name, []byte(got), 2)
	if codes := codesOf(ws, name); len(codes) != 0 {
		t.Fatalf("the fixed document reports %v", codes)
	}
}

func TestCodeActionAddsPlaceholderEnumValue(t *testing.T) {
	t.Parallel()
	const file = "/tmp/hygiene_enum.sysml"
	const src = "package P {\n    enum def Color;\n    attribute c : Color;\n}\n"
	s, ws := hygieneServer(t, passes.CodeEmptyEnum)
	name := uri.File(file).FsPath()
	ws.Open(name, []byte(src), 1)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Add a placeholder enumerated value" {
		t.Fatalf("actions = %+v, want the placeholder value", acts)
	}
	got := apply(t, src, edit(t, acts[0], file))
	const want = "package P {\n    enum def Color { enum value1; }\n    attribute c : Color;\n}\n"
	if got != want {
		t.Fatalf("fixed to %q, want %q", got, want)
	}
	ws.Open(name, []byte(got), 2)
	if codes := codesOf(ws, name); len(codes) != 0 {
		t.Fatalf("the fixed document reports %v", codes)
	}
}

// The naming fix renames the declaration and every name reaching it, in every
// workspace document.
func TestCodeActionRenamesToTheConvention(t *testing.T) {
	t.Parallel()
	const srcA = "package A {\n    part def wheel;\n    part w : wheel;\n}\n"
	const srcB = "package B {\n    private import A::*;\n    part spare : A::wheel;\n}\n"
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	a, b := uri.File("/tmp/hygiene_name_a.sysml").FsPath(), uri.File("/tmp/hygiene_name_b.sysml").FsPath()
	ws.Open(a, []byte(srcA), 1)
	ws.Open(b, []byte(srcB), 1)
	acts := fixesOf(t, s, a)
	if len(acts) != 1 || acts[0].Title != "Rename 'wheel' to 'Wheel'" {
		t.Fatalf("actions = %+v, want the rename", acts)
	}
	if actionKind(acts[0]) != protocol.CodeActionKindQuickFix || len(acts[0].Diagnostics) != 1 {
		t.Fatalf("action = %+v, want a quick fix carrying its diagnostic", acts[0])
	}
	changes := acts[0].Edit.Changes
	if len(changes[uri.File(a)]) != 2 || len(changes[uri.File(b)]) != 1 {
		t.Fatalf("edits = %v, want two in the declaring document and one in the other", changes)
	}
	fixedB := apply(t, srcB, changes[uri.File(b)][0])
	if want := "package B {\n    private import A::*;\n    part spare : A::Wheel;\n}\n"; fixedB != want {
		t.Fatalf("other document fixed to %q, want %q", fixedB, want)
	}
	for _, edits := range changes {
		for _, e := range edits {
			if e.NewText != "Wheel" {
				t.Errorf("edit writes %q, want Wheel", e.NewText)
			}
		}
	}
}

// A declaration called by its short name alone is renamed by that name.
func TestCodeActionRenamesAShortNameAlone(t *testing.T) {
	t.Parallel()
	const src = "package A {\n    part def <wheel>;\n    part w : wheel;\n}\n"
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_short_name.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Rename 'wheel' to 'Wheel'" {
		t.Fatalf("actions = %+v, want the rename", acts)
	}
	fixed := src
	edits := acts[0].Edit.Changes[uri.File(name)]
	if len(edits) != 2 {
		t.Fatalf("edits = %v, want the declaration and its one use", edits)
	}
	slices.SortFunc(edits, func(a, b protocol.TextEdit) int { return int(b.Range.Start.Line) - int(a.Range.Start.Line) })
	for _, e := range edits {
		fixed = apply(t, fixed, e)
	}
	if want := "package A {\n    part def <Wheel>;\n    part w : Wheel;\n}\n"; fixed != want {
		t.Fatalf("fixed to %q, want %q", fixed, want)
	}
}

// A rename the workspace refuses is not offered.
func TestCodeActionOffersNoConflictingRename(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    part def wheel;\n    part def Wheel;\n    part a : wheel;\n    part b : Wheel;\n}\n"
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_name_conflict.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	if got := codesOf(ws, name); !slices.Equal(got, []string{passes.CodeNamingConvention}) {
		t.Fatalf("diagnostics = %v, want the naming finding", got)
	}
	if acts := fixesOf(t, s, name); len(acts) != 0 {
		t.Fatalf("actions = %+v, want none: Wheel is taken", acts)
	}
}

// A definition another document names is used, until that document stops naming it.
func TestUnusedDefinitionFollowsOtherDocuments(t *testing.T) {
	t.Parallel()
	const srcA = "package A {\n    part def Wheel;\n    part def Spare;\n}\n"
	const srcB = "package B {\n    part w : A::Wheel;\n}\n"
	_, ws := hygieneServer(t, passes.CodeUnusedDefinition)
	a, b := uri.File("/tmp/hygiene_unused_a.sysml").FsPath(), uri.File("/tmp/hygiene_unused_b.sysml").FsPath()
	ws.Open(a, []byte(srcA), 1)
	ws.Open(b, []byte(srcB), 1)
	unused := func() []string {
		var out []string
		for _, d := range ws.Diagnostics(a) {
			out = append(out, d.Message[:len("part def Wheel")])
		}
		return out
	}
	if got := unused(); !slices.Equal(got, []string{"part def Spare"}) {
		t.Fatalf("unused = %v, want Spare alone", got)
	}
	ws.Open(b, []byte("package B {\n    part w : A::Spare;\n}\n"), 2)
	if got := unused(); !slices.Equal(got, []string{"part def Wheel"}) {
		t.Fatalf("after the other document moved, unused = %v, want Wheel alone", got)
	}
	ws.Close(b)
	if got := unused(); !slices.Equal(got, []string{"part def Wheel", "part def Spare"}) {
		t.Fatalf("after the other document closed, unused = %v, want both", got)
	}
}

// A usage whose conventional spelling is a keyword, and a name that needs its
// quotes, a reserved word among them, are not reported or offered a rename.
func TestNamingConventionOffersNoInvalidRename(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    part To;\n    part def 'élan';\n    part def 'part';\n    part def <'def'>;\n    part Car;\n}\n"
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_keyword.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	var reported []string
	for _, d := range ws.Diagnostics(name) {
		reported = append(reported, d.Message)
	}
	if len(reported) != 1 || !strings.Contains(reported[0], "usage Car") {
		t.Errorf("diagnostics = %q, want only the one on Car", reported)
	}
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Rename 'Car' to 'car'" {
		t.Errorf("actions = %+v, want only the rename of Car", acts)
	}
	for _, act := range acts {
		for _, edits := range act.Edit.Changes {
			for _, edit := range edits {
				if validateNewName(edit.NewText) != nil {
					t.Errorf("%s writes %q, which the rename request refuses", act.Title, edit.NewText)
				}
			}
		}
	}
}

// A word that only KerML reserves is a plain name in SysML, and is renamed.
func TestCodeActionRenamesTheOtherLanguagesKeyword(t *testing.T) {
	t.Parallel()
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_other_keyword.sysml").FsPath()
	ws.Open(name, []byte("package P {\n    part def type;\n}\n"), 1)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Rename 'type' to 'Type'" {
		t.Errorf("actions = %+v, want the rename of type", acts)
	}
}

// The language is the one the document was opened as, not its extension's, so
// a buffer opened as SysML under another name is renamed the same way.
func TestCodeActionJudgesAKeywordByTheLanguageOpened(t *testing.T) {
	t.Parallel()
	s, ws := hygieneServer(t, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_cells.ipynb").FsPath()
	ws.OpenWithKind(name, []byte("package P {\n    part def type;\n}\n"), 1, source.KindSysML)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Rename 'type' to 'Type'" {
		t.Errorf("actions = %+v, want the rename of type", acts)
	}
	kerml := uri.File("/tmp/hygiene_kerml_cells.ipynb").FsPath()
	ws.OpenWithKind(kerml, []byte("package K {\n    class part;\n    class 'type';\n}\n"), 1, source.KindKerML)
	if acts := fixesOf(t, s, kerml); len(acts) != 1 || acts[0].Title != "Rename 'part' to 'Part'" {
		t.Errorf("KerML actions = %+v, want the rename of part", acts)
	}
	// A buffer of no known language is read as SysML, by the lint and the fix alike.
	untitled := uri.File("/tmp/hygiene_untitled").FsPath()
	ws.Open(untitled, []byte("package Q {\n    part def type;\n    part def 'part';\n}\n"), 1)
	if got := codesOf(ws, untitled); len(got) != 1 {
		t.Errorf("codes = %v, want the one finding on type", got)
	}
	if acts := fixesOf(t, s, untitled); len(acts) != 1 || acts[0].Title != "Rename 'type' to 'Type'" {
		t.Errorf("untitled actions = %+v, want the rename of type", acts)
	}
}

// titlesOf lists the titles of acts, sorted.
func titlesOf(acts []protocol.CodeAction) []string {
	var out []string
	for _, act := range acts {
		out = append(out, act.Title)
	}
	slices.Sort(out)
	return out
}

// A port definition is reached through its implied conjugate too: it is
// reported, and its fixes offered, once.
func TestHygieneLintsOfferAPortDefinitionsFixesOnce(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    port def plug;\n}\n"
	s, ws := hygieneServer(t, passes.CodeMissingDoc, passes.CodeNamingConvention)
	name := uri.File("/tmp/hygiene_port.sysml").FsPath()
	ws.Open(name, []byte(src), 1)
	if got, want := codesOf(ws, name), []string{passes.CodeMissingDoc, passes.CodeNamingConvention}; !slices.Equal(got, want) {
		t.Errorf("diagnostics = %v, want %v", got, want)
	}
	want := []string{"Add a documentation stub", "Rename 'plug' to 'Plug'"}
	if got := titlesOf(fixesOf(t, s, name)); !slices.Equal(got, want) {
		t.Errorf("fixes = %q, want %q", got, want)
	}
}

// A KerML classifier is renamed as a definition is, and reported when unused.
func TestHygieneLintsReadKerMLClassifiersAsDefinitions(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    class Animal;\n    class dog;\n    struct Unused;\n    feature pets : dog, Animal;\n}\n"
	s, ws := hygieneServer(t, passes.CodeNamingConvention, passes.CodeUnusedDefinition)
	name := uri.File("/tmp/hygiene_classifiers.kerml").FsPath()
	ws.Open(name, []byte(src), 1)
	var reported []string
	for _, d := range ws.Diagnostics(name) {
		if d.Code == passes.CodeNamingConvention || d.Code == passes.CodeUnusedDefinition {
			reported = append(reported, d.Code+": "+d.Message[:strings.Index(d.Message, " is ")])
		}
	}
	slices.Sort(reported)
	if want := []string{"naming-convention: class dog", "unused-definition: struct Unused"}; !slices.Equal(reported, want) {
		t.Errorf("diagnostics = %q, want %q", reported, want)
	}
	if got, want := titlesOf(fixesOf(t, s, name)), []string{"Rename 'dog' to 'Dog'"}; !slices.Equal(got, want) {
		t.Errorf("fixes = %q, want %q", got, want)
	}
}

func TestCodeActionParenthesizesTheMeasuredResult(t *testing.T) {
	t.Parallel()
	const src = "package P {\n    private import SI::*;\n    attribute pace = 1 / 15 [km];\n}\n"
	const file = "/tmp/hygiene_unit.sysml"
	s, ws := hygieneServer(t, passes.CodeUnitPrecedence)
	name := uri.File(file).FsPath()
	ws.Open(name, []byte(src), 1)
	acts := fixesOf(t, s, name)
	if len(acts) != 1 || acts[0].Title != "Measure the whole result in km" {
		t.Fatalf("quick fixes = %v, want the one parenthesizing the result", titlesOf(acts))
	}
	got := applyAll(t, src, acts[0], file)
	if want := strings.Replace(src, "1 / 15 [km]", "(1 / 15) [km]", 1); got != want {
		t.Fatalf("fixed text = %q, want %q", got, want)
	}
}
