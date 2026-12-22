//go:build !wasm

package layout

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/subprocess"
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
	ctx, cancel := context.WithTimeout(context.Background(), defaultTimeout)
	defer cancel()
	return VersionContext(ctx, path)
}

// VersionContext is Version for a caller that gives up: dot is killed when ctx ends.
func VersionContext(ctx context.Context, path string) (string, error) {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	const versionLimit = 16 << 10
	stdout := subprocess.NewBoundedBuffer(versionLimit, cancel)
	stderr := subprocess.NewTail(diagnosticLimit)
	cmd := exec.Command(path, "-V")
	cmd.Stdout, cmd.Stderr = stdout, stderr
	err := subprocess.Run(runCtx, cmd)
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if stdout.Over() {
		err = fmt.Errorf("version output exceeds %d bytes", versionLimit)
	}
	if err != nil {
		return "", fmt.Errorf("%s -V: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	out, diagnostic := string(stdout.Bytes()), stderr.String()
	for _, stream := range []string{diagnostic, out} {
		if m := versionLine.FindStringSubmatch(stream); m != nil {
			return m[1], nil
		}
	}
	return "", fmt.Errorf("%s -V answered %q, not a graphviz version", path, strings.TrimSpace(out+"\n"+diagnostic))
}
