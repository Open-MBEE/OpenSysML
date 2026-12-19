package lsp

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// An exit read before the stream ended has ended the session, whatever the
// stream ended on; without one, a stream cut off mid-message is an error.
func TestExitReadBeforeTheStreamEndsDecidesWhatRunReturns(t *testing.T) {
	t.Parallel()
	s := NewServer(model.NewWorkspace())
	if err := s.streamEnded(io.EOF); err != nil {
		t.Errorf("streamEnded(io.EOF) = %v, want nil for a stream closed between messages", err)
	}
	if err := s.streamEnded(io.ErrUnexpectedEOF); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("streamEnded(io.ErrUnexpectedEOF) = %v before exit, want the error", err)
	}
	if err := s.Exit(context.Background()); err != nil {
		t.Fatalf("Exit err = %v", err)
	}
	if err := s.streamEnded(io.ErrUnexpectedEOF); err != nil {
		t.Errorf("streamEnded(io.ErrUnexpectedEOF) = %v after exit, want nil", err)
	}
}

// endedSession is the context of a session that is already over.
func endedSession() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

func TestWalkFolderStopsOnceItsContextEnds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.sysml"), []byte("package A;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if paths, _ := walkFolder(context.Background(), dir, -1, nil); len(paths) != 1 {
		t.Fatalf("walkFolder = %v, want the one source", paths)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if paths, unlisted := walkFolder(ctx, dir, -1, nil); len(paths) != 0 || len(unlisted) != 0 {
		t.Errorf("walkFolder = %v, %v with its context ended, want nothing", paths, unlisted)
	}
}

// A rescan whose walk the end of the session cut short has not seen what is on
// disk, so it drops none of the documents it did not reach.
func TestRescanDropsNothingOnceTheSessionEnds(t *testing.T) {
	t.Parallel()
	s, _, _, lib, main := multiFileWorkspace(t)
	if s.ws.Document(lib) == nil || s.ws.Document(main) == nil {
		t.Fatal("the workspace's sources are not indexed before the rescan")
	}
	s.Rescan(endedSession())
	for _, name := range []string{lib, main} {
		if s.ws.Document(name) == nil {
			t.Errorf("%s dropped by a rescan whose session had ended", name)
		}
	}
}

// The same for the walk a change of the library roots makes.
func TestReloadDependenciesDropsNothingOnceTheSessionEnds(t *testing.T) {
	t.Parallel()
	proj, store := interchangeFixture(t)
	s, _ := projectWorkspace(t, proj, map[string]any{"libraryRoots": []any{store}})
	vendored := filepath.Join(store, "acme", "Vendored Parts", "VendoredParts.sysml")
	widgets := filepath.Join(proj, ".sysand", "lib", "acme-widgets_1.0.0", "Widgets.sysml")
	for _, name := range []string{vendored, widgets} {
		if s.ws.Document(name) == nil {
			t.Fatalf("%s is not indexed before the reload", name)
		}
	}
	s.reloadDependencies(endedSession())
	for _, name := range []string{vendored, widgets} {
		if s.ws.Document(name) == nil {
			t.Errorf("%s dropped by a reload whose session had ended", name)
		}
	}
}
