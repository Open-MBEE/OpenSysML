//go:build !js && !wasip1

package markup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// locateAsciiDoc finds the converter: the executable the variable names, else
// the tool on PATH.
func locateAsciiDoc() (string, error) {
	name, named := asciiDocName()
	path, err := exec.LookPath(name)
	if err != nil {
		return "", &ToolError{Tool: name, EnvVar: AsciiDocEnv, Named: named, Missing: true}
	}
	if !filepath.IsAbs(path) {
		if path, err = filepath.Abs(path); err != nil {
			return "", &ToolError{Tool: name, EnvVar: AsciiDocEnv, Named: named, Missing: true, Detail: err.Error()}
		}
	}
	return path, nil
}

// asciiDocSlots bounds the converters running at once in this process, each a
// process of its own, to one per processor: a caller past it waits its turn.
var asciiDocSlots = make(chan struct{}, max(1, runtime.GOMAXPROCS(0)))

const (
	// asciiDocOutputLimit bounds the JSON one converter run may answer.
	asciiDocOutputLimit = 32 << 20
	// asciiDocErrorLimit bounds what is kept of what the converter says of a failure.
	asciiDocErrorLimit = 64 << 10
	// asciiDocWaitDelay bounds the wait for a stopped converter's pipes to close.
	asciiDocWaitDelay = 5 * time.Second
)

// capped keeps the first limit bytes written to it. Past them it refuses the
// write when strict, which stops the copy feeding it, and drops it otherwise.
type capped struct {
	kept     bytes.Buffer
	limit    int
	strict   bool
	exceeded bool
}

func (c *capped) Write(p []byte) (int, error) {
	room := c.limit - c.kept.Len()
	if len(p) <= room {
		return c.kept.Write(p)
	}
	c.exceeded = true
	c.kept.Write(p[:room])
	if c.strict {
		return room, fmt.Errorf("more than %d bytes", c.limit)
	}
	return len(p), nil
}

// runAsciiDoc feeds the body to the converter and returns its JSON. A done ctx
// stops the wait for a turn and the converter itself, and is then the error.
func runAsciiDoc(ctx context.Context, body string) ([]byte, error) {
	path, err := locateAsciiDoc()
	if err != nil {
		return nil, err
	}
	select {
	case asciiDocSlots <- struct{}{}:
		defer func() { <-asciiDocSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	run, cancel := context.WithTimeout(ctx, asciiDocTimeout)
	defer cancel()
	cmd := exec.CommandContext(run, path) // #nosec G204 -- the operator names the converter
	cmd.WaitDelay = asciiDocWaitDelay
	cmd.Stdin = strings.NewReader(body)
	stdout := &capped{limit: asciiDocOutputLimit, strict: true}
	stderr := &capped{limit: asciiDocErrorLimit}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		if stopped := ctx.Err(); stopped != nil {
			return nil, stopped
		}
		detail := strings.TrimSpace(stderr.kept.String())
		if detail == "" {
			detail = err.Error()
		}
		switch {
		case stdout.exceeded:
			detail = fmt.Sprintf("it answered more than %d MiB", asciiDocOutputLimit>>20)
		case errors.Is(run.Err(), context.DeadlineExceeded):
			detail = fmt.Sprintf("no answer within %s", asciiDocTimeout)
		}
		return nil, &ToolError{Tool: path, EnvVar: AsciiDocEnv, Detail: detail}
	}
	return stdout.kept.Bytes(), nil
}
