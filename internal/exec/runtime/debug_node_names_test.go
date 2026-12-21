package runtime

import (
	"strings"
	"testing"
)

// A node answers to its short name too, and a node of a flow another node owns is listed after its own.
func TestNodeNamesListShortNamesAndOwnedFlows(t *testing.T) {
	ctx, sym := loadAction(t, `package test {
	action outer {
		first start;
		then action <w> work {
			action <i> inner;
			action;
		}
		then action <only>;
		then done;
	}
}`, "outer")
	exec, err := ctx.CreateActionExecutor(sym)
	if err != nil {
		t.Fatalf("CreateActionExecutor: %v", err)
	}
	got := strings.Join(exec.NodeNames(), ",")
	if want := "start,work,w,only,done,inner,i"; got != want {
		t.Errorf("NodeNames() = %s, want %s", got, want)
	}
}
