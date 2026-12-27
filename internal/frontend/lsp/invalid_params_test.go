package lsp

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.lsp.dev/jsonrpc2"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// wantInvalidParams fails unless err is answered under the InvalidParams code
// with a message that does not spell the code out again.
func wantInvalidParams(t *testing.T, what string, err error) {
	t.Helper()
	var wire *jsonrpc2.Error
	if !errors.As(err, &wire) || wire.Code != jsonrpc2.InvalidParams {
		t.Fatalf("%s: err = %v, want an InvalidParams reply", what, err)
	}
	if strings.Contains(wire.Message, "invalid params") {
		t.Errorf("%s: message %q repeats the code", what, wire.Message)
	}
}

// A rename to a name that is no identifier is the client's mistake.
func TestRenameInvalidNewNameIsInvalidParams(t *testing.T) {
	t.Parallel()
	for _, newName := range []string{"", "bad name", "part", "1x"} {
		ws := model.NewWorkspace()
		name := openRenameDoc(t, ws, "/tmp/rename_invalid_params.sysml", "package P { namespace N; }\n")
		_, err := applyRename(t, ws, name, "N;", newName)
		wantInvalidParams(t, "rename to "+newName, err)
	}
}

// Initialize without params initializes a session with no folders.
func TestInitializeWithoutParams(t *testing.T) {
	t.Parallel()
	s := NewServer(model.NewWorkspace())
	res, err := s.Initialize(context.Background(), nil)
	if err != nil || res == nil {
		t.Fatalf("Initialize(nil) = %v, %v; want a result", res, err)
	}
	if len(s.folders) != 0 {
		t.Errorf("folders = %v, want none", s.folders)
	}
}
