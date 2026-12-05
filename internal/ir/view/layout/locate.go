//go:build !wasm

package layout

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// Locate is the absolute path of the dot to run: the one EnvVar names, else
// the one on PATH. On a host that starts no process the error is ErrUnavailable.
func Locate() (string, error) {
	if err := checkSpawn(); err != nil {
		return "", err
	}
	override := strings.TrimSpace(os.Getenv(EnvVar))
	subject := override
	if subject == "" {
		subject = Tool
	}
	path, err := exec.LookPath(subject)
	if err != nil {
		return "", &NotFoundError{Override: override}
	}
	return filepath.Abs(path)
}

var versionLine = regexp.MustCompile(`graphviz version (\S+)`)

// Version is the Graphviz version the dot at path reports with -V, "16.1.0" say.
func Version(path string) (string, error) {
	out, err := exec.Command(path, "-V").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s -V: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	m := versionLine.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("%s -V answered %q, not a graphviz version", path, strings.TrimSpace(string(out)))
	}
	return string(m[1]), nil
}
