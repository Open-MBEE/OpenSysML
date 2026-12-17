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
	// A `..` after a link leaves the link's target, not the directory spelled.
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(root, "out")); err != nil {
		t.Skip(err)
	}
	through := root + "/out/../secret.txt"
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
	for _, path := range []string{secret, linked, through} {
		for _, line := range []string{"%replay " + path, "%schedule replay:" + path} {
			res := call(t, cs, "repl_command", args("line", line), nil)
			refused("repl_command("+line+")", res)
		}
		res := call(t, cs, "session_run", args("kind", "action", "name", "Replayed::A", "schedule", "replay:"+path), nil)
		refused("session_run(schedule replay:"+path+")", res)
	}
	res := call(t, cs, "repl_command", args("line", "%schedule"), nil)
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
	// A `..` that stays under the root names a file there.
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	around := root + "/sub/../witness.txt"
	for _, line := range []string{"%replay " + around, "%schedule replay:" + around} {
		res := call(t, cs, "repl_command", args("line", line), nil)
		if res.IsError || !strings.Contains(errText(res), "schedule: replay:"+around) {
			t.Errorf("repl_command(%s) = %v, %s; want the witness installed", line, res.IsError, errText(res))
		}
	}
	res = call(t, cs, "session_run", args("kind", "action", "name", "Replayed::A", "schedule", "replay:"+around), nil)
	if res.IsError {
		t.Errorf("session_run(schedule replay:%s) = %s; want the witness read", around, errText(res))
	}
}

// A path a session opens as spelled is judged as the system opens it: a `..`
// after a link out of the root leaves the link's target, outside the root.
func TestTheFileGuardJudgesTheFileOpenedThroughALink(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "model.sysml"), []byte("package Escaped;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "sub"), filepath.Join(root, "out")); err != nil {
		t.Skip(err)
	}
	if err := os.Mkdir(filepath.Join(root, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "model.sysml"), []byte("package Kept;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, root)
	must(t, cs, "session_submit", args("text", "package Mine;"), nil)
	for _, line := range []string{"%load " + root + "/out/../model.sysml", "%save " + root + "/out/../saved.sysml"} {
		res := call(t, cs, "repl_command", args("line", line), nil)
		if !res.IsError || !strings.Contains(errText(res), "the workspace root") {
			t.Errorf("repl_command(%s) = %v, %s; want a refusal naming the workspace root", line, res.IsError, errText(res))
		}
	}
	if _, err := os.Stat(filepath.Join(outside, "saved.sysml")); err == nil {
		t.Error("a save through a link and `..` wrote outside the root")
	}
	res := call(t, cs, "repl_command", args("line", "%symbols"), nil)
	if strings.Contains(errText(res), "Escaped") {
		t.Errorf("%%load through a link and `..` read the model outside the root: %s", errText(res))
	}
	must(t, cs, "repl_command", args("line", "%load "+root+"/sub/../model.sysml"), nil)
	// A spelling with no `..` names the file its cleaned form does, a link to a file not yet there included.
	if err := os.Symlink(filepath.Join(root, "target.sysml"), filepath.Join(root, "dangling.sysml")); err != nil {
		t.Fatal(err)
	}
	must(t, cs, "repl_command", args("line", "%save "+root+"/./dangling.sysml"), nil)
	if _, err := os.Stat(filepath.Join(root, "target.sysml")); err != nil {
		t.Errorf("%%save through a link to a file not yet under the root did not write it: %v", err)
	}
}
