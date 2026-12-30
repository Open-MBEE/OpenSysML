package hygiene

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestDocIDCheckCoversEveryReaderFacingPage fails when scripts/check-doc-ids.py accepts an
// internal work-item label planted under any entry of docs/ but docs/project/.
func TestDocIDCheckCoversEveryReaderFacingPage(t *testing.T) {
	script, err := filepath.Abs("../../scripts/check-doc-ids.py")
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("../../docs")
	if err != nil {
		t.Fatal(err)
	}
	var pages []string
	for _, entry := range entries {
		switch {
		case entry.IsDir() && entry.Name() != "assets":
			pages = append(pages, filepath.Join("docs", entry.Name(), "nested", "page.md"))
		case strings.HasSuffix(entry.Name(), ".md"):
			pages = append(pages, filepath.Join("docs", entry.Name()))
		}
	}
	pages = append(pages, "docs/added-later/page.md", "docs/project/archive/CHANGELOG-0.0-0.8.md", "README.md", "CHANGELOG.md", "changes/unreleased/1.fixed.md")
	if len(pages) < 15 {
		t.Fatalf("docs/ lists only %v", pages)
	}
	run := func(t *testing.T, page, text string) (string, error) {
		root := t.TempDir()
		path := filepath.Join(root, page)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", script) // #nosec G204 -- a script of this repository
		cmd.Dir = root
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	const label = "The W4B slice landed in wave 3.\n"
	for _, page := range pages {
		t.Run(page, func(t *testing.T) {
			out, err := run(t, page, label)
			record := strings.HasPrefix(page, filepath.Join("docs", "project")+string(filepath.Separator)) && !strings.Contains(page, "CHANGELOG")
			switch {
			case record && err != nil:
				t.Errorf("an engineering record may use its own labels, but the check failed:\n%s", out)
			case !record && err == nil:
				t.Errorf("an internal label in %s was accepted:\n%s", page, out)
			case !record && !strings.Contains(out, filepath.ToSlash(page)):
				t.Errorf("the failure does not name %s:\n%s", page, out)
			}
			if out, err := run(t, page, "Nothing internal here.\n"); err != nil {
				t.Errorf("a clean %s was rejected: %v\n%s", page, err, out)
			}
		})
	}
}
