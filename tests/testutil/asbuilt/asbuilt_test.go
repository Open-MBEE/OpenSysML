package asbuilt

import (
	"bytes"
	"testing"
)

// The as-built package is one text whatever the host builds for: a different
// operating system, architecture or tag set in the environment must not move it.
func TestListIsTheSameUnderAnyAmbientBuild(t *testing.T) {
	want, err := List("../../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range [][2]string{
		{"GOOS", "windows"},
		{"GOOS", "darwin"},
		{"GOARCH", "arm64"},
		{"CGO_ENABLED", "1"},
		{"GOFLAGS", "-tags=sysml_re,sysml_nosync,sysml_norewrite"},
	} {
		t.Run(env[0]+"="+env[1], func(t *testing.T) {
			t.Setenv(env[0], env[1])
			got, err := List("../../..")
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(Render(got), Render(want)) {
				t.Errorf("the as-built package differs under %s=%s", env[0], env[1])
			}
		})
	}
}
