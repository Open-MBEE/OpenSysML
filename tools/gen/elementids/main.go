// Command elementids writes the index of the element ids the bundled library's
// documents are converted with, which package export embeds to read a library
// element back by an id no catalog derives. -check compares the committed index
// with the one the tree generates instead of writing it.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
)

// exportDir is the directory of package export, under the repository root.
const exportDir = "internal/translate/export"

// logPrefix opens every diagnostic the tool writes.
const logPrefix = "elementids:"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run is main without the process exit, so tests can drive it in-process.
func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("elementids", flag.ContinueOnError)
	flags.SetOutput(stderr)
	dir := flags.String("dir", "", "directory holding "+export.LibraryElementIndexName+" (default "+exportDir+" under the repository root)")
	check := flags.Bool("check", false, "compare the committed index with the generated one instead of writing it")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if repo.NeedsRoot(*dir) {
		root, err := repo.Root()
		if err != nil {
			fmt.Fprintln(stderr, logPrefix, err)
			return 1
		}
		*dir = repo.Resolve(root, *dir)
		if *dir == "" {
			*dir = filepath.Join(root, filepath.FromSlash(exportDir))
		}
	}
	data, err := export.BuildLibraryElementIndex(context.Background(), libs.BundledSource())
	if err != nil {
		fmt.Fprintln(stderr, logPrefix, err)
		return 1
	}
	path := filepath.Join(*dir, export.LibraryElementIndexName)
	if *check {
		// #nosec G304 -- the index sits in the directory named on the command line.
		committed, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintln(stderr, logPrefix, err)
			return 1
		}
		if !bytes.Equal(committed, data) {
			fmt.Fprintf(stderr, "%s %s is not the index the library and the conversion generate; run `make stdlib-element-ids` and commit the result\n", logPrefix, path)
			return 1
		}
		fmt.Fprintf(stdout, "%s is current (%d bytes)\n", path, len(data))
		return 0
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		fmt.Fprintln(stderr, logPrefix, err)
		return 1
	}
	fmt.Fprintf(stdout, "wrote %s (%d bytes)\n", path, len(data))
	return 0
}
