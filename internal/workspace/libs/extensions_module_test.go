package libs_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	extensionslibrary "github.com/Open-MBEE/OpenSysML-Extensions-Library"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// The embedded source serves the Extensions Library module's units under
// ExtensionsDir, byte for byte, and nothing else there.
func TestEmbeddedSourceServesTheExtensionsModule(t *testing.T) {
	src := libs.EmbeddedSource()
	served := map[string]bool{}
	for _, name := range src.List() {
		if strings.HasPrefix(name, libs.ExtensionsDir+"/") {
			served[name] = true
		}
	}
	units, err := fs.ReadDir(extensionslibrary.FS(), "libraries")
	if err != nil {
		t.Fatal(err)
	}
	if len(units) == 0 {
		t.Fatal("the module embeds no units")
	}
	for _, unit := range units {
		name := libs.ExtensionsDir + "/" + unit.Name()
		want, err := fs.ReadFile(extensionslibrary.FS(), "libraries/"+unit.Name())
		if err != nil {
			t.Fatal(err)
		}
		got, err := src.Read(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s: the served bytes differ from the module's", name)
		}
		if !served[name] {
			t.Errorf("%s is in the module but not listed", name)
		}
		delete(served, name)
	}
	for name := range served {
		t.Errorf("%s is listed but the module does not carry it", name)
	}

	want, err := fs.ReadFile(extensionslibrary.FS(), "engine-contract.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := src.Read(libs.ExtensionsDir + "/engine-contract.json")
	if err != nil || !bytes.Equal(got, want) {
		t.Errorf("engine-contract.json is not served as the module carries it: %v", err)
	}
	if _, err := src.Read(libs.ExtensionsDir + "/../Systems Library/Parts.sysml"); err == nil {
		t.Error("a name leaving the extensions directory was read")
	}
}

// The module is the only copy: the embedded tree holds no extensions directory.
func TestNoExtensionsAreVendored(t *testing.T) {
	if _, err := os.Stat(filepath.Join("stdlib", libs.ExtensionsDir)); !os.IsNotExist(err) {
		t.Errorf("stdlib/%s exists (%v); the units come from the Extensions Library module", libs.ExtensionsDir, err)
	}
}
