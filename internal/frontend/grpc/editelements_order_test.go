package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// refusedElements makes a transaction that must be refused, and returns the refusal.
func refusedElements(t *testing.T, srv *Service, hash string, failure pb.EditFailure, change int32, changes ...*pb.ElementChange) *pb.EditElementsResponse {
	t.Helper()
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, AcceptDocuments: true, Changes: changes})
	if resp.Error == "" || resp.Failure != failure || resp.ChangeIndex != change {
		t.Fatalf("error %q, failure %v at change %d; want %v at change %d", resp.Error, resp.Failure, resp.ChangeIndex, failure, change)
	}
	if resp.ModelHash != "" || resp.Content != "" || len(resp.Documents) != 0 || len(resp.TextEdits) != 0 {
		t.Fatalf("a refused transaction reports a result: %v", resp)
	}
	return resp
}

// acceptedElements makes a transaction that must be accepted.
func acceptedElements(t *testing.T, srv *Service, hash string, changes ...*pb.ElementChange) *pb.EditElementsResponse {
	t.Helper()
	resp := editElements(t, srv, &pb.EditElementsRequest{ModelHash: hash, AcceptDocuments: true, Changes: changes})
	if resp.Error != "" {
		t.Fatalf("refused: %s (change %d)", resp.Error, resp.ChangeIndex)
	}
	return resp
}

// The model is judged once, after the last change: a usage made in one document
// before its type in another is accepted, and one left without its type is refused.
func TestEditElementsValidatesOnceAfterTheLastChange(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParsedSources(t, srv,
		"defs.sysml", "package P {\n\tpart def Old;\n}\n",
		"use.sysml", "package C {\n\tprivate import P::*;\n\tattribute kept = 1;\n}\n")
	usage := createChange("", elementNamed("C"), &pb.AddMemberEdit{Kind: "part", Name: "n", Type: "New"})
	definition := createChange("", elementNamed("P"), &pb.AddMemberEdit{Kind: "part def", Name: "New"})
	kept := setChange(elementNamed("C::kept"), "value", "2")
	resp := acceptedElements(t, srv, hash, usage, definition, kept)
	if len(resp.Documents) != 2 || !strings.Contains(resp.Documents[0].Content, "part def New;") ||
		!strings.Contains(resp.Documents[1].Content, "part n : New;") || !strings.Contains(resp.Documents[1].Content, "kept = 2;") {
		t.Errorf("documents = %v; want the definition in defs.sysml and the usage in use.sysml", resp.Documents)
	}
	acceptedElements(t, srv, hash, definition, usage)
	resp = refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_RESULT_INVALID, -1, usage, kept)
	if !strings.Contains(resp.Error, "New") || strings.Contains(resp.Error, "ordering the changes") {
		t.Errorf("error %q; want the missing type named and no advice to reorder", resp.Error)
	}

	hash = mustParse(t, srv, "package C {\n}")
	acceptedElements(t, srv, hash,
		createChange("", elementNamed("C"), &pb.AddMemberEdit{Kind: "part", Name: "n", Type: "New"}),
		createChange("", elementNamed("C"), &pb.AddMemberEdit{Kind: "part def", Name: "New"}))
}

// An element and what refers to it are removed in either order, mutual references included,
// and across documents; a reference the transaction leaves written refuses the removal.
func TestEditElementsRemovesInAnyOrder(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package Demo {\n\tpart def Vehicle;\n\tpart car : Vehicle;\n\tpart def Kept;\n}")
	for _, order := range [][]string{{"Demo::Vehicle", "Demo::car"}, {"Demo::car", "Demo::Vehicle"}} {
		resp := acceptedElements(t, srv, hash, removeChange(elementNamed(order[0])), removeChange(elementNamed(order[1])))
		if strings.Contains(resp.Content, "Vehicle") || !strings.Contains(resp.Content, "part def Kept;") || len(resp.Removed) != 2 {
			t.Errorf("removing %v: removed %v, content:\n%s", order, resp.Removed, resp.Content)
		}
	}
	resp := refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED, 0,
		removeChange(elementNamed("Demo::Vehicle")), removeChange(elementNamed("Demo::Kept")))
	if strings.Contains(resp.Error, "cascade") || !strings.Contains(resp.Error, "Demo::car") || !strings.Contains(resp.Error, "same transaction") {
		t.Errorf("error %q; want the referrer named and its removal in the same transaction advised, not a cascade", resp.Error)
	}
	if len(resp.Referrers) != 1 || resp.Referrers[0].Name != "Demo::car" {
		t.Errorf("referrers = %v; want Demo::car", resp.Referrers)
	}
	// A reference rewritten to name another element is owed nothing more.
	resp = acceptedElements(t, srv, hash, removeChange(elementNamed("Demo::Vehicle")),
		removeChange(elementNamed("Demo::car")), createChange("", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "car", Type: "Kept"}))
	if !strings.Contains(resp.Content, "part car : Kept;") {
		t.Errorf("content:\n%s", resp.Content)
	}

	hash = mustParse(t, srv, "package Demo {\n\tpart def A {\n\t\tpart b : B;\n\t}\n\tpart def B {\n\t\tpart a : A;\n\t}\n}")
	resp = acceptedElements(t, srv, hash, removeChange(elementNamed("Demo::A")), removeChange(elementNamed("Demo::B")))
	if strings.Contains(resp.Content, "part def") {
		t.Errorf("content keeps a removed definition:\n%s", resp.Content)
	}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED, 0, removeChange(elementNamed("Demo::A")))

	hash = mustParsedSources(t, srv,
		"defs.sysml", "package P {\n\tpart def Old;\n}\n",
		"use.sysml", "package C {\n\tpart o : P::Old;\n}\n")
	resp = acceptedElements(t, srv, hash, removeChange(elementNamed("P::Old")), removeChange(elementNamed("C::o")))
	if len(resp.Documents) != 2 {
		t.Errorf("documents = %v; want both rewritten", resp.Documents)
	}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED, 0, removeChange(elementNamed("P::Old")))
}

// An element declaring no name is edited by the id reported for it, and by the handle of the change that created it.
func TestEditElementsEditsUnnamedElements(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	src := "package D {\n\tpart def Sys {\n\t\tport def P;\n\t\tpart s {\n\t\t\tport p : P;\n\t\t}\n\t\tpart t {\n\t\t\tport p : P;\n\t\t}\n\t\tconnect s.p to t.p;\n\t\tattribute : ScalarValues::Integer = 1;\n\t}\n}"
	hash := mustParse(t, srv, src)
	cached := mustCached(t, srv, hash)
	unnamed := func(notation string) string {
		t.Helper()
		for i := range 20 {
			id := fmt.Sprintf("D::Sys::@%d", i)
			if syms := cached.LookupElementID(id); len(syms) == 1 && syms[0].Name == "" &&
				strings.HasPrefix(src[syms[0].DeclSpan.Offset:], notation) {
				return id
			}
		}
		t.Fatalf("no reported id for the unnamed %q", notation)
		return ""
	}
	connector, attribute := unnamed("connect"), unnamed("attribute")
	resp := acceptedElements(t, srv, hash, removeChange(elementByID(connector)), setChange(elementByID(attribute), "value", "2"))
	if strings.Contains(resp.Content, "connect") || !strings.Contains(resp.Content, "Integer = 2;") {
		t.Errorf("content:\n%s", resp.Content)
	}
	if len(resp.Removed) != 1 || resp.Removed[0] != connector {
		t.Errorf("removed = %v; want %s", resp.Removed, connector)
	}
	// The connector is removed before the part it connects, or after it.
	acceptedElements(t, srv, hash, removeChange(elementNamed("D::Sys::s")), removeChange(elementByID(connector)))
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED, 0, removeChange(elementNamed("D::Sys::s")))
	resp = refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_NOT_NAMED, 0, setChange(elementByID(connector), "declaredName", "link"))
	if !strings.Contains(resp.Error, "declares no name") {
		t.Errorf("error %q; want the missing name stated", resp.Error)
	}

	hash = mustParse(t, srv, "package D {\n\tpart def Sub {\n\t\tattribute v = 1;\n\t}\n}")
	resp = acceptedElements(t, srv, hash,
		createChange("made", elementNamed("D::Sub"), &pb.AddMemberEdit{Kind: "assert constraint", BodyExpression: "v > 0"}),
		setChange(createdAs("made"), "documentation", "v is positive"))
	if !strings.Contains(resp.Content, "v > 0") || !strings.Contains(resp.Content, "v is positive") {
		t.Errorf("content:\n%s", resp.Content)
	}
	if len(resp.Created) != 1 || resp.Created[0].QualifiedName != "" || !strings.HasPrefix(resp.Created[0].ElementId, "D::Sub::@") {
		t.Errorf("created = %v; want the unnamed element's id and no qualified name", resp.Created)
	}
}

// Changes that cannot affect each other, which are made in one reading of their document, leave
// what the same changes made one at a time do.
func TestEditElementsMakesIndependentChangesTogether(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	var src strings.Builder
	src.WriteString("package P {\n")
	var changes []*pb.ElementChange
	for i := range 40 {
		fmt.Fprintf(&src, "\tpart def D%d {\n\t\tattribute a = 1;\n\t}\n", i)
		changes = append(changes, setChange(elementNamed(fmt.Sprintf("P::D%d::a", i)), "value", "2"),
			createChange("", elementNamed(fmt.Sprintf("P::D%d", i)), &pb.AddMemberEdit{Kind: "attribute", Name: "b"}))
	}
	src.WriteString("}\n")
	hash := mustParse(t, srv, src.String())
	resp := acceptedElements(t, srv, hash, changes...)
	if got := strings.Count(resp.Content, "= 2;"); got != 40 {
		t.Errorf("%d values set; want 40", got)
	}
	// The edits replay in request order, each into the text the ones before it left.
	replayed, last := src.String(), int32(-1)
	for _, e := range resp.TextEdits {
		if e.OperationIndex < last {
			t.Fatalf("the edit of change %d is reported after that of change %d", e.OperationIndex, last)
		}
		last = e.OperationIndex
		start, end := int(e.Offset), int(e.Offset+e.Length)
		if end > len(replayed) || replayed[start:end] != e.OldText {
			t.Fatalf("the edit of change %d replaces %q where the text it found holds something else", e.OperationIndex, e.OldText)
		}
		replayed = replayed[:start] + e.NewText + replayed[end:]
	}
	if replayed != resp.Content {
		t.Errorf("the text edits replayed in order do not make the content answered")
	}
	if got := strings.Count(resp.Content, "attribute b;"); got != 40 {
		t.Errorf("%d attributes created; want 40", got)
	}
}

func TestEditElementsReplacesDocumentation(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package D {\n\tpart def W {\n\t\tdoc /* old */\n\t}\n}")
	resp := acceptedElements(t, srv, hash,
		setChange(elementNamed("D::W"), "documentation", "new"),
		setChange(elementNamed("D::W"), "documentation", "newer"),
		createChange("x", elementNamed("D"), &pb.AddMemberEdit{Kind: "part", Name: "x", Doc: "first"}),
		setChange(createdAs("x"), "documentation", "second"))
	for _, gone := range []string{"old", "new*/", "first"} {
		if strings.Contains(resp.Content, gone) {
			t.Errorf("content keeps %q:\n%s", gone, resp.Content)
		}
	}
	if strings.Count(resp.Content, "doc /*") != 2 || !strings.Contains(resp.Content, "newer") || !strings.Contains(resp.Content, "second") {
		t.Errorf("content:\n%s", resp.Content)
	}
	// On a second commit, over the model the first left.
	resp = acceptedElements(t, srv, resp.ModelHash, setChange(elementNamed("D::W"), "documentation", "third"))
	if strings.Count(resp.Content, "doc /*") != 2 || !strings.Contains(resp.Content, "third") || strings.Contains(resp.Content, "newer") {
		t.Errorf("second commit:\n%s", resp.Content)
	}
}

// Each change is made on the notation the ones before it left, and its text
// edits are offsets into that notation.
func TestEditElementsMakesValueChangesInOrder(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	const model = "package D {\n\tattribute a = 1;\n\tattribute b = 2;\n\tattribute c;\n}"
	hash := mustParse(t, srv, model)
	resp := acceptedElements(t, srv, hash,
		setChange(elementNamed("D::a"), "value", "5"),
		setChange(elementNamed("D::a"), "value", "6"),
		setChange(elementNamed("D::c"), "value", "5"),
		setChange(elementNamed("D::c"), "value", "6"),
		setChange(elementNamed("D::a"), "value", "1000"),
		setChange(elementNamed("D::b"), "value", "3"))
	if want := "package D {\n\tattribute a = 1000;\n\tattribute b = 3;\n\tattribute c = 6;\n}"; resp.Content != want {
		t.Fatalf("content:\n%s\nwant:\n%s", resp.Content, want)
	}
	// Replaying the text edits in order makes the same notation.
	text := model
	for i, e := range resp.TextEdits {
		if int(e.OperationIndex) != i {
			t.Errorf("text edit %d is of change %d", i, e.OperationIndex)
		}
		start, end := int(e.Offset), int(e.Offset+e.Length)
		if end > len(text) || text[start:end] != e.OldText {
			t.Fatalf("text edit %d replaces %q at %d, where the notation it found holds %q", i, e.OldText, start, text[start:min(end, len(text))])
		}
		text = text[:start] + e.NewText + text[end:]
	}
	if text != resp.Content {
		t.Errorf("the text edits make:\n%s\nwant:\n%s", text, resp.Content)
	}
	last := resp.TextEdits[len(resp.TextEdits)-1]
	if last.OldText != "2" || int(last.Offset) != strings.Index(model, "2;")+3 {
		t.Errorf("the last edit replaces %q at %d; want the 2 where the longer value of a left it", last.OldText, last.Offset)
	}
}

// A member written as a reference is reported and edited as the element it declares.
func TestEditElementsCreatesReferenceForms(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package D {\n\taction def Go;\n\taction go : Go;\n\tpart def V;\n}")
	resp := acceptedElements(t, srv, hash,
		createChange("p", elementNamed("D::V"), &pb.AddMemberEdit{Kind: "perform", Name: "D::go"}),
		setChange(createdAs("p"), "documentation", "Performed."))
	if !strings.Contains(resp.Content, "perform D::go {") || !strings.Contains(resp.Content, "Performed.") {
		t.Fatalf("content:\n%s", resp.Content)
	}
	if len(resp.Created) != 1 || resp.Created[0].Handle != "p" || resp.Created[0].QualifiedName != "D::V::go" || resp.Created[0].ElementId == "" {
		t.Fatalf("created = %v; want p as D::V::go with its id", resp.Created)
	}
	if syms := mustCached(t, srv, resp.ModelHash).LookupElementID(resp.Created[0].ElementId); len(syms) != 1 {
		t.Errorf("the reported id %s finds %d elements of the committed model; want one", resp.Created[0].ElementId, len(syms))
	}
}

func TestEditElementsReportsOnlyTheElementsItLeft(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, "package D {\n\tpart def A {\n\t\tattribute n;\n\t}\n\tpart def V :> A;\n}")
	resp := acceptedElements(t, srv, hash,
		createChange("u", elementNamed("D::V"), &pb.AddMemberEdit{Kind: "attribute", Redefines: []string{"n"}, Value: "1"}),
		removeChange(elementNamed("D::V")))
	if len(resp.Created) != 0 {
		t.Errorf("created = %v; want none: the owner of u was removed", resp.Created)
	}
	if len(resp.Removed) != 1 || resp.Removed[0] != "D::V" {
		t.Errorf("removed = %v; want D::V", resp.Removed)
	}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 2,
		createChange("u", elementNamed("D::V"), &pb.AddMemberEdit{Kind: "attribute", Redefines: []string{"n"}, Value: "1"}),
		removeChange(elementNamed("D::V")),
		setChange(createdAs("u"), "value", "2"))
}

// A caller gone is answered as gone, between any two changes, not with a refusal.
func TestEditElementsStopsWithItsCaller(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	var model strings.Builder
	model.WriteString("package D {\n")
	changes := make([]*pb.ElementChange, 0, 201)
	for i := range 200 {
		fmt.Fprintf(&model, "\tpart p%d;\n", i)
		changes = append(changes, setChange(elementNamed(fmt.Sprintf("D::p%d", i)), "declaredName", fmt.Sprintf("q%d", i)))
	}
	model.WriteString("}")
	changes = append(changes, removeChange(elementNamed("D::unknown")))
	hash := mustParse(t, srv, model.String())

	// Gone once the first changes are made: the unknown name after them is never reached.
	ctx := &goneAfter{Context: context.Background()}
	ctx.reads.Store(20)
	resp, err := srv.EditElements(ctx, &pb.EditElementsRequest{ModelHash: hash, Changes: changes})
	if !errors.Is(err, context.Canceled) || resp != nil {
		t.Fatalf("a caller gone mid-transaction: %v, %v; want context.Canceled and no response", resp, err)
	}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 200, changes...)
}

// goneAfter is a context cancelled once its error was read a number of times.
type goneAfter struct {
	context.Context
	reads atomic.Int32
}

func (c *goneAfter) Err() error {
	if c.reads.Add(-1) < 0 {
		return context.Canceled
	}
	return nil
}

func mustCached(t *testing.T, srv *Service, hash string) *CachedModel {
	t.Helper()
	cached, ok := srv.cache.Get(hash)
	if !ok {
		t.Fatalf("model %s is not cached", hash)
	}
	return cached
}

// An element is followed by where it is declared: a name another element takes
// after a rename does not stand in for it.
func TestEditElementsFollowsElementsNotNames(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	const redefining = "package D {\n\tpart def A {\n\t\tattribute n;\n\t}\n\tpart def B :> A {\n\t\tattribute :>> n = 2;\n\t}\n}"
	hash := mustParse(t, srv, redefining)
	rename := setChange(elementNamed("D::A::n"), "declaredName", "num")
	create := createChange("c", elementNamed("D::B"), &pb.AddMemberEdit{Kind: "attribute", Name: "n"})
	cached := mustCached(t, srv, hash)
	redefinition := elementIdentity(cached, cached.ResolveQualifiedName("D::B::n")[0])
	for name, ref := range map[string]*pb.EditElementRef{
		"by name": elementNamed("D::B::n"),
		"by id":   elementByID(redefinition),
	} {
		resp := acceptedElements(t, srv, hash, rename, create, removeChange(ref))
		if strings.Contains(resp.Content, ":>>") || !strings.Contains(resp.Content, "\t\tattribute n;\n") {
			t.Errorf("%s: the redefinition stays or the created attribute is gone:\n%s", name, resp.Content)
		}
		if len(resp.Created) != 1 || resp.Created[0].QualifiedName != "D::B::n" || len(resp.Removed) != 1 {
			t.Errorf("%s: created %v, removed %v; want the created D::B::n and the one redefinition removed", name, resp.Created, resp.Removed)
		}
	}
	resp := acceptedElements(t, srv, hash, rename, create, setChange(elementNamed("D::B::n"), "documentation", "Two."))
	if !strings.Contains(resp.Content, "attribute :>> num = 2 {\n\t\t\tdoc /* Two.*/") {
		t.Errorf("the documentation is not on the redefinition:\n%s", resp.Content)
	}

	hash = mustParse(t, srv, "package D {\n\taction def Go;\n\taction go : Go;\n\tpart def V {\n\t\tperform go;\n\t}\n}")
	resp = acceptedElements(t, srv, hash,
		setChange(elementNamed("D::go"), "declaredName", "run"),
		createChange("c", elementNamed("D::V"), &pb.AddMemberEdit{Kind: "action", Name: "go"}),
		removeChange(elementNamed("D::V::go")))
	if strings.Contains(resp.Content, "perform") || !strings.Contains(resp.Content, "\t\taction go;\n") {
		t.Errorf("the performed action stays or the created action is gone:\n%s", resp.Content)
	}
	if len(resp.Created) != 1 || resp.Created[0].QualifiedName != "D::V::go" {
		t.Errorf("created = %v; want D::V::go", resp.Created)
	}
}

// Of a package declared in several documents, the document of a create chooses the declaration.
func TestEditElementsCreatesInThePackageOfADocument(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParsedSources(t, srv,
		"a.sysml", "package P {\n\tpart def X;\n}\n",
		"b.sysml", "package P {\n\tpart def Y;\n}\n")
	member := &pb.AddMemberEdit{Kind: "part def", Name: "New"}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_AMBIGUOUS_TARGET, 0, createChange("", elementNamed("P"), member))
	in := func(document string, owner *pb.EditElementRef) *pb.ElementChange {
		change := createChange("new", owner, member)
		change.GetCreate().Document = document
		return change
	}
	resp := acceptedElements(t, srv, hash, in("b.sysml", elementNamed("P")),
		createChange("", createdAs("new"), &pb.AddMemberEdit{Kind: "part", Name: "x", Type: "Y"}))
	if len(resp.Documents) != 1 || resp.Documents[0].Name != "b.sysml" || !strings.Contains(resp.Documents[0].Content, "part def New {\n\t\tpart x : Y;") {
		t.Errorf("documents = %v; want New and its part in b.sysml alone", resp.Documents)
	}
	if len(resp.Created) != 2 || resp.Created[0].QualifiedName != "P::New" {
		t.Errorf("created = %v; want P::New and its part", resp.Created)
	}
	refusedElements(t, srv, hash, pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET, 0, in("b.sysml", elementNamed("P::X")))
	_, err := srv.EditElements(context.Background(), &pb.EditElementsRequest{ModelHash: hash, AcceptDocuments: true,
		Changes: []*pb.ElementChange{in("c.sysml", elementNamed("P"))}})
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("a document the model lacks: %v; want InvalidArgument", err)
	}
}

func TestEditElementsDocumentationNeedsItsCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityDocumentationAuthoring)
	hash := mustParse(t, srv, elementEditSource)
	for name, change := range map[string]*pb.ElementChange{
		"set":    setChange(elementNamed("Demo::Vehicle"), "documentation", "A vehicle."),
		"create": createChange("", elementNamed("Demo"), &pb.AddMemberEdit{Kind: "part", Name: "x", Doc: "A part."}),
	} {
		_, err := srv.EditElements(context.Background(), &pb.EditElementsRequest{ModelHash: hash, Changes: []*pb.ElementChange{change}})
		if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), CapabilityDocumentationAuthoring) {
			t.Errorf("%s documentation without %s: %v; want Unimplemented naming it", name, CapabilityDocumentationAuthoring, err)
		}
	}
	acceptedElements(t, srv, hash, setChange(elementNamed("Demo::Vehicle::mass"), "value", "2.0"))
}

// A commit that leaves the text as it was still answers the one document of its model.
func TestEditElementsAnswersTheDocumentItLeftAsItWas(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	const model = "package D { attribute a = 1; }\n"
	hash := mustParse(t, srv, model)
	for name, changes := range map[string][]*pb.ElementChange{
		"same value":    {setChange(elementNamed("D::a"), "value", "1")},
		"same name":     {setChange(elementNamed("D::a"), "declaredName", "a")},
		"away and back": {setChange(elementNamed("D::a"), "declaredName", "b"), setChange(elementNamed("D::a"), "declaredName", "a")},
	} {
		resp := acceptedElements(t, srv, hash, changes...)
		if resp.ModelHash == "" || resp.Content != model || len(resp.Documents) != 1 || resp.Documents[0].Content != model {
			t.Errorf("%s: hash %q, content %q, documents %v; want the document as it was", name, resp.ModelHash, resp.Content, resp.Documents)
		}
	}
}
