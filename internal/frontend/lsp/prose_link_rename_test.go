package lsp

import (
	"context"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const proseLinkParts = `package Demo {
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

const proseLinkSummary = `package Overview {
	private import DocumentQueries::*;
	private import Demo::*;
	part def Summary :> Document {
		:>> title = "Summary";
		rep language "markdown" /* See [m](<sysml:Demo::telescope.mount>). */
	}
}
`

func openProseLinkDocs(t *testing.T) (ws *model.Workspace, parts, summary string) {
	t.Helper()
	ws = model.NewWorkspace()
	parts = openRenameDoc(t, ws, "/tmp/prose_parts.sysml", proseLinkParts)
	summary = openRenameDoc(t, ws, "/tmp/prose_summary.sysml", proseLinkSummary)
	return ws, parts, summary
}

// A rename follows the names a document's prose body links, in every workspace document.
func TestRenameFollowsProseLinks(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		cursor, newName string
		parts, summary  string
	}{
		"feature": {"telescope :", "scope", "[](sysml:scope.mount)", "[m](<sysml:Demo::scope.mount>)"},
		"chained": {"mount;", "base", "[](sysml:telescope.base)", "[m](<sysml:Demo::telescope.base>)"},
		"type":    {"Telescope {", "Scope", "[](sysml:Demo::Scope)", ""},
		"package": {"Demo {", "Site", "[](sysml:Site::Telescope)", "[m](<sysml:Site::telescope.mount>)"},
	} {
		t.Run(name, func(t *testing.T) {
			ws, parts, summary := openProseLinkDocs(t)
			got, err := applyRename(t, ws, parts, tc.cursor, tc.newName)
			if err != nil {
				t.Fatalf("Rename err = %v", err)
			}
			if !strings.Contains(got[parts], tc.parts) {
				t.Errorf("parts lacks %s:\n%s", tc.parts, got[parts])
			}
			if tc.summary != "" && !strings.Contains(got[summary], tc.summary) {
				t.Errorf("summary lacks %s:\n%s", tc.summary, got[summary])
			}
		})
	}
}

// References lists the names a prose body's links write, each at its own segment.
func TestReferencesFindsProseLinks(t *testing.T) {
	t.Parallel()
	ws, parts, summary := openProseLinkDocs(t)
	s := NewServer(ws)
	locs, err := s.References(context.Background(), &protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(parts)},
			Position:     offsetToPosition([]byte(proseLinkParts), strings.Index(proseLinkParts, "mount;")),
		},
	})
	if err != nil {
		t.Fatalf("References err = %v", err)
	}
	want := map[string]string{parts: proseLinkParts, summary: proseLinkSummary}
	found := map[string]int{}
	for _, loc := range locs {
		doc := uriToName(loc.URI)
		src := []byte(want[doc])
		start, end := positionToOffset(src, loc.Range.Start), positionToOffset(src, loc.Range.End)
		if got := string(src[start:end]); got != "mount" {
			t.Errorf("reference in %s covers %q, want \"mount\"", doc, got)
		}
		if !strings.HasPrefix(string(src[:start]), string(src[:strings.Index(string(src), "sysml:")])) || !strings.Contains(string(src[:start]), "sysml:") {
			t.Errorf("reference in %s at %d is not in a prose link", doc, start)
		}
		found[doc]++
	}
	if found[parts] != 1 || found[summary] != 1 {
		t.Fatalf("references = %v, want one prose link in each document", found)
	}
}

// A prose body that does not parse and links the name refuses the rename: the link would not follow.
func TestRenameRefusesAnUnreadProseBody(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	src := strings.Replace(proseLinkParts, "of [](sysml:Demo::Telescope).", "[m]: sysml:telescope.mount", 1)
	src = strings.Replace(src, "The mount is at [](sysml:telescope.mount), ", "See [the mount][m] and [it](sysml:telescope.mount).\n		 *\n		 * ", 1)
	name := openRenameDoc(t, ws, "/tmp/prose_unread.sysml", src)
	if _, err := applyRename(t, ws, name, "mount;", "base"); err == nil || !strings.Contains(err.Error(), "cannot be read") {
		t.Fatalf("Rename err = %v, want a refusal naming the unread prose body", err)
	}
	if got, err := applyRename(t, ws, name, "Telescope {", "Scope"); err != nil || !strings.Contains(got[name], "part def Scope {") {
		t.Fatalf("renaming a name the body does not link: %v\n%s", err, got[name])
	}
}

// A prose link written before a notation use of the same element is listed before it.
func TestReferencesListsProseLinksInPositionOrder(t *testing.T) {
	t.Parallel()
	ws := model.NewWorkspace()
	src := strings.Replace(proseLinkParts, "\t}\n}\n", "\t\tpart again : Telescope;\n\t}\n}\n", 1)
	name := openRenameDoc(t, ws, "/tmp/prose_order.sysml", src)
	locs, err := NewServer(ws).References(context.Background(), &protocol.ReferenceParams{
		TextDocumentPositionParams: protocol.TextDocumentPositionParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: uri.File(name)},
			Position:     offsetToPosition([]byte(src), strings.Index(src, "Telescope {")),
		},
	})
	if err != nil || len(locs) != 3 {
		t.Fatalf("References = %v, %v, want two typings around the prose link", locs, err)
	}
	for i := 1; i < len(locs); i++ {
		if locs[i-1].Range.Start.Line > locs[i].Range.Start.Line {
			t.Errorf("references out of position order: %v before %v", locs[i-1].Range.Start, locs[i].Range.Start)
		}
	}
}
