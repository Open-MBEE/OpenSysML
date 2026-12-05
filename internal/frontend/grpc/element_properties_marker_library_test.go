package grpc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// A start marker is a Membership whatever the library declares: under a replacement library with no
// Membership metaclass, its element properties are still read.
func TestElementPropertiesReadAStartMarkerUnderALibraryWithoutMembership(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "Custom.kerml"), []byte("package Custom { classifier Widget; }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(libs.LibraryPathEnvVar, dir)
	r := parseForElementPropertiesWithErrors(t, `package P {
	action def Base { action step; }
	action def Derived :> Base { first step; }
}`)
	resp := r.read("P::Derived::step", "memberElement")
	if resp.Error != "" {
		t.Fatalf("GetElementProperties(P::Derived::step): %s", resp.Error)
	}
	if resp.Element.GetMetaclass() != "Membership" {
		t.Errorf("P::Derived::step metaclass = %q, want Membership", resp.Element.GetMetaclass())
	}
	if values := resp.Properties[0].Values; len(values) != 1 || values[0].GetElement().GetQualifiedName() != "P::Base::step" {
		t.Errorf("P::Derived::step memberElement = %v, want P::Base::step", values)
	}
}
