package hygiene

import (
	"os/exec"
	"strings"
	"testing"
)

// TestTrackedFilesAreCheckedOutAsCommitted lists every tracked file whose line
// endings git may convert on checkout, which core.autocrlf does on Windows, and
// every file an earlier checkout already converted: git leaves those as they
// are when the attribute arrives, so a clone made before it keeps them.
func TestTrackedFilesAreCheckedOutAsCommitted(t *testing.T) {
	cmd := exec.Command("git", "ls-files", "--eol", "-z")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files --eol: %v", err)
	}

	var convertible, converted []string
	for _, entry := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		info, path, found := strings.Cut(entry, "\t")
		if !found {
			t.Fatalf("git ls-files --eol wrote %q, not its fields and a path", entry)
		}
		fields := strings.Fields(info)
		if len(fields) != 3 || !strings.HasPrefix(fields[2], "attr/") {
			t.Fatalf("git ls-files --eol wrote %q for %s, not an index, a working-tree and an attribute field", info, path)
		}
		if fields[2] != "attr/-text" {
			convertible = append(convertible, path+" ("+fields[2]+")")
		}
		if fields[0] == "i/lf" && fields[1] == "w/crlf" {
			converted = append(converted, path)
		}
	}
	if len(converted) > 0 {
		shown := converted[:min(len(converted), 20)]
		t.Errorf("%d tracked file(s) are committed with LF endings and checked out with CRLF; check them out again with `git rm -r -q --cached . && git reset --hard` in a tree with no changes to keep:\n%s",
			len(converted), strings.Join(shown, "\n"))
	}
	if len(convertible) > 0 {
		shown := convertible[:min(len(convertible), 20)]
		t.Errorf("%d tracked file(s) git may convert the line endings of on checkout; .gitattributes must set -text on them:\n%s",
			len(convertible), strings.Join(shown, "\n"))
	}
}
