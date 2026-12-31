//go:build review_repro

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func main() {
	dir, err := os.MkdirTemp("", "layout-repro-")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)

	// 1) Unbounded stderr capture: fake dot writes 32 MiB to stderr and fails.
	big := filepath.Join(dir, "dot-big")
	script := "#!/bin/sh\nhead -c 33554432 /dev/zero >&2\nexit 1\n"
	if err := os.WriteFile(big, []byte(script), 0o700); err != nil {
		panic(err)
	}
	_, err = layout.Place(context.Background(), big, layout.Graph{})
	var perr *layout.Error
	if !errors.As(err, &perr) {
		fmt.Fprintf(os.Stderr, "expected *layout.Error, got %v\n", err)
		os.Exit(2)
	}
	fmt.Printf("layout.Place captured stderr bytes with no bound: %d (expected <= a bounded tail)\n", len(perr.Stderr))

	// 2) No context/deadline: fake dot sleeps 1.5s; layout.Place has no ctx to cancel it.
	slow := filepath.Join(dir, "dot-slow")
	script = "#!/bin/sh\nsleep 1.5\nexit 1\n"
	if err := os.WriteFile(slow, []byte(script), 0o700); err != nil {
		panic(err)
	}
	start := time.Now()
	done := make(chan struct{})
	go func() {
		_, _ = layout.Place(context.Background(), slow, layout.Graph{})
		close(done)
	}()
	select {
	case <-done:
		fmt.Fprintf(os.Stderr, "layout.Place returned sooner than expected\n")
		os.Exit(2)
	case <-time.After(300 * time.Millisecond):
	}
	select {
	case <-done:
		// finished just after the check; still showed >300ms block
	case <-time.After(3 * time.Second):
	}
	fmt.Printf("layout.Place blocked %.1fs on slow tool; API takes no context and cannot cancel it\n", time.Since(start).Seconds())
	if len(perr.Stderr) >= 32<<20 || time.Since(start) > time.Second {
		fmt.Println("BUG: layout.Place has unbounded stderr capture and no cancellation/deadline")
		os.Exit(1)
	}
}
