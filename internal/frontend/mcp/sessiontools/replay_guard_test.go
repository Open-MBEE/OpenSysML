package sessiontools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// A replay schedule names a witness file, which is read only under the
// workspace root however the schedule is set, and never quoted when refused.
func TestAReplayScheduleReadsNoFileOutsideTheRoot(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOPSECRET first line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	linked := filepath.Join(root, "linked.txt")
	if err := os.Symlink(secret, linked); err != nil {
		t.Skip(err)
	}
	cs := connect(t, root)
	must(t, cs, "session_submit", args("text", "package Replayed { action def A; }"), nil)

	refused := func(what string, res *sdk.CallToolResult) {
		t.Helper()
		if !res.IsError || !strings.Contains(errText(res), "the workspace root") {
			t.Errorf("%s = %v, %s; want a refusal naming the workspace root", what, res.IsError, errText(res))
		}
		if strings.Contains(errText(res), "TOPSECRET") {
			t.Errorf("%s quoted the file outside the root: %s", what, errText(res))
		}
	}
	for _, path := range []string{secret, linked} {
		for _, line := range []string{"%replay " + path, "%schedule replay:" + path} {
			res := call(t, cs, "repl_command", args("line", line), nil)
			refused("repl_command("+line+")", res)
		}
		res := call(t, cs, "session_run", args("kind", "action", "name", "Replayed::A", "schedule", "replay:"+path), nil)
		refused("session_run(schedule replay:"+path+")", res)
	}
	// A `..` is refused: after a link it leaves the link's target, not the directory spelled.
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(root, "out")); err != nil {
		t.Skip(err)
	}
	through := root + "/out/../secret.txt"
	for _, tool := range []map[string]any{
		args("line", "%replay "+through),
		args("line", "%schedule replay:"+through),
	} {
		res := call(t, cs, "repl_command", tool, nil)
		if !res.IsError || strings.Contains(errText(res), "TOPSECRET") {
			t.Errorf("repl_command(%v) = %v, %s; want a refusal quoting nothing", tool, res.IsError, errText(res))
		}
	}
	res := call(t, cs, "session_run", args("kind", "action", "name", "Replayed::A", "schedule", "replay:"+through), nil)
	if !res.IsError || strings.Contains(errText(res), "TOPSECRET") {
		t.Errorf("session_run(schedule replay:%s) = %v, %s; want a refusal quoting nothing", through, res.IsError, errText(res))
	}
	res = call(t, cs, "repl_command", args("line", "%schedule"), nil)
	if res.IsError || strings.Contains(errText(res), "replay") {
		t.Errorf("after the refusals %%schedule = %v, %s; want the session's own policy", res.IsError, errText(res))
	}

	witness := filepath.Join(root, "witness.txt")
	if err := os.WriteFile(witness, []byte("step 3: 3@right first of 2@left, 3@right\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res = call(t, cs, "repl_command", args("line", "%replay "+witness), nil)
	if res.IsError || !strings.Contains(errText(res), "schedule: replay:"+witness) {
		t.Errorf("%%replay of a witness under the root = %v, %s; want it installed", res.IsError, errText(res))
	}
}
