package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

const mintedModelHead = `package P { @IdentityMetadata::ProjectRef { projectId = "p"; branch = "main"; } part def A; `

// mintInto applies the model to a branch holding seed, minting ids, and returns what the CLI said,
// its exit status and the path the annotated model was asked for.
func mintInto(t *testing.T, seed *rdf.Graph, model string) (stacks *projectStacks, stack *fakeStack, out string, code int, annotated string) {
	t.Helper()
	stack = newFakeStack(t, seed)
	stacks = &projectStacks{server: stack.server}
	dir := t.TempDir()
	annotated = filepath.Join(dir, "annotated.sysml")
	out, code = exitCode(t, stacks.command(buildCLI(t), writeModel(t, dir, "model.sysml", model),
		"-sync-apply", stack.server.URL, "-sync-mint-ids", "-sync-annotate", annotated))
	return stacks, stack, out, code, annotated
}

// A private or protected member's name resolves only inside its owner, so its annotation goes there;
// the model written back then agrees with the branch.
func TestSyncAnnotatesHiddenMembersWhereTheirNamesResolve(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	for name, test := range map[string]struct{ model, clause string }{
		"private":              {`part def B { private part hidden : A; } }`, `part def B { metadata : IdentityMetadata::ElementId about hidden { id = `},
		"protected":            {`part def B { protected part hidden : A; } }`, `part def B { metadata : IdentityMetadata::ElementId about hidden { id = `},
		"both":                 {`part def B { part open : A; private part hidden : A; protected part kept : A; } }`, ` about kept { id = `},
		"below a private one":  {`part def B { private part hidden : A { part 'the deep' : A; } } }`, ` about hidden::'the deep' { id = `},
		"private in private":   {`part def B { private part hidden : A { private part deep : A; } } }`, `part hidden : A { metadata : IdentityMetadata::ElementId about deep { id = `},
		"package member":       {`private part def Z; package Q { private part w : A; } }`, ` about Z { id = `},
		"calculation":          {`calc def C { private attribute k : ScalarValues::Real; in x : ScalarValues::Real; return y : ScalarValues::Real = x + k; } }`, `calc def C { metadata : IdentityMetadata::ElementId about k { id = `},
		"positional neighbors": {`part def B { part : A { @IdentityMetadata::ElementId { id = "anon"; } part inner : A { @IdentityMetadata::ElementId { id = "in"; } } } private part hidden : A; doc /* about B */ } }`, ` about hidden { id = `},
		"port":                 {`part def B { private port def Plug { attribute volts : ScalarValues::Real; } } }`, ` about Plug { id = `},
		"own lines, comments": {"part def B { // the body\n\t\t// its first member\n\t\tprivate part hidden : A;\n\t} }",
			"\t\t// its first member\n\t\tprivate part hidden"},
		"private root":        {"}\nprivate package R { part def D; }", "\nmetadata : IdentityMetadata::ElementId about R::D { id = "},
		"no final line break": {`part def B { private part hidden : A; } } // end`, " // end\nmetadata : "},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			model := mintedModelHead + test.model
			if name != "no final line break" {
				model += "\n"
			}
			stacks, stack, out, code, annotated := mintInto(t, rdf.NewGraph(), model)
			if code != 0 || len(stack.posted()) != 1 {
				t.Fatalf("exit %d, %d commit(s):\n%s", code, len(stack.posted()), out)
			}
			text, err := os.ReadFile(annotated)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(text), test.clause) {
				t.Errorf("the annotated model does not hold %q:\n%s", test.clause, text)
			}
			if out, code := exitCode(t, stacks.command(buildCLI(t), annotated, "-sync-diff", stack.server.URL)); code != 0 || !strings.Contains(out, "nothing to change") {
				t.Errorf("the annotated model against the branch: exit %d:\n%s\n%s", code, out, text)
			}
		})
	}
}

// The clauses change nothing else in the model's text.
func TestSyncAnnotateKeepsTheTextAroundHiddenMembers(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	model := mintedModelHead + "\r\n\tpart def B { // note\r\n\t\tprivate part hidden : A; /* aside */\r\n\t}\r\n}\r\n"
	_, _, out, code, annotated := mintInto(t, rdf.NewGraph(), model)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	text, err := os.ReadFile(annotated)
	if err != nil {
		t.Fatal(err)
	}
	clause := regexp.MustCompile(`metadata : IdentityMetadata::ElementId about [^{]+\{ id = "[^"]+"; \}\r?\n?\s*`)
	if got := clause.ReplaceAllString(string(text), ""); got != model {
		t.Errorf("without its clauses the annotated model is %q, want %q", got, model)
	}
}

// Minted ids no annotation can hold are refused before anything is written: a clause names the first
// of two members with one name, whichever of them it was meant for.
func TestSyncApplyRefusesMintedIDsAnAnnotationDoesNotReach(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	for name, members := range map[string]string{
		"two of one name":        `part def B { part twin : A; part twin : A; } }`,
		"two private":            `part def B { private part twin : A; private part twin : A; } }`,
		"the second of one name": `part def B { part twin : A { @IdentityMetadata::ElementId { id = "first"; } } part twin : A; } }`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			_, stack, out, code, annotated := mintInto(t, rdf.NewGraph(), mintedModelHead+members+"\n")
			if code != 1 || len(stack.posted()) != 0 {
				t.Fatalf("exit %d, %d commit(s):\n%s", code, len(stack.posted()), out)
			}
			if !strings.Contains(out, "refused to apply") || !strings.Contains(out, "not what an annotation written against their name resolves to: ") {
				t.Errorf("the refusal does not say why:\n%s", out)
			}
			for _, path := range []string{annotated, filepath.Join(filepath.Dir(annotated), "model.sysml.sync.json")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Errorf("a refused apply wrote %s", filepath.Base(path))
				}
			}
		})
	}
}

// A new port definition reaches a branch that already holds elements, with no sync state recorded.
func TestSyncApplyAddsAPortDefinitionWithoutSyncState(t *testing.T) {
	needs(t, syncFeature)
	t.Parallel()
	const seed = mintedModelHead + "}\n"
	const added = mintedModelHead + `port def PowerPort { attribute voltage : ScalarValues::Real; } requirement def R; part a : A; part b { satisfy requirement met : R by a; } }` + "\n"
	stacks, stack, out, code, annotated := mintInto(t, liveGraph(t, seed), added)
	if code != 0 || len(stack.posted()) != 1 || strings.Contains(out, "conflict ") {
		t.Fatalf("exit %d, %d commit(s):\n%s", code, len(stack.posted()), out)
	}
	if out, code := exitCode(t, stacks.command(buildCLI(t), annotated, "-sync-diff", stack.server.URL)); code != 0 || !strings.Contains(out, "nothing to change") {
		t.Errorf("the annotated model against the branch: exit %d:\n%s", code, out)
	}
}
