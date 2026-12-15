package libs_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	extensionslibrary "github.com/Open-MBEE/OpenSysML-Extensions-Library"
)

// vendoredExtensionProject reads the vendored copy from the tree under the
// path each file has in the published project.
func vendoredExtensionProject(t *testing.T) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for path, content := range vendoredExtensionUnits(t) {
		files[path] = content
	}
	onDisk := map[string]string{
		"engine-contract.json": filepath.Join("stdlib", "OpenSysML Libraries", "engine-contract.json"),
		".project.json":        filepath.Join("extensions-project", ".project.json"),
		".meta.json":           filepath.Join("extensions-project", ".meta.json"),
		"LICENSE":              filepath.Join("extensions-project", "LICENSE"),
	}
	for path, file := range onDisk {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		files[path] = content
	}
	return files
}

// The required Extensions Library module carries exactly the vendored files,
// byte for byte, so reading the module instead of the copy changes nothing.
func TestExtensionsModuleEqualsTheVendoredCopy(t *testing.T) {
	vendored := vendoredExtensionProject(t)
	module := map[string][]byte{}
	err := fs.WalkDir(extensionslibrary.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		content, err := fs.ReadFile(extensionslibrary.FS(), path)
		module[path] = content
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(module) == 0 {
		t.Fatal("the module embeds no files")
	}
	for path, want := range vendored {
		got, ok := module[path]
		if !ok {
			t.Errorf("%s is vendored but the module does not carry it", path)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the module's bytes differ from the vendored copy", path)
		}
	}
	var extra []string
	for path := range module {
		if _, ok := vendored[path]; !ok {
			extra = append(extra, path)
		}
	}
	sort.Strings(extra)
	if len(extra) > 0 {
		t.Errorf("the module carries files that are not vendored: %s", strings.Join(extra, ", "))
	}
}
