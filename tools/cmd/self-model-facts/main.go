// Command self-model-facts writes the as-built half of the architecture self-model,
// the OpenSysMLAsBuilt package, from the import graph `go list` reports.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/asbuilt"
)

func main() {
	module := flag.String("module", "..", "directory of the root module")
	out := flag.String("o", "", "file to write; standard output when empty")
	list := flag.Bool("facts", false, "write the facts the self-model enumerates, one a line, instead of the as-built package")
	flag.Parse()
	if err := run(*module, *out, *list); err != nil {
		fmt.Fprintln(os.Stderr, "self-model-facts:", err)
		os.Exit(1)
	}
}

func run(module, out string, list bool) error {
	var text []byte
	if list {
		lines, err := facts(module)
		if err != nil {
			return err
		}
		text = []byte(strings.Join(lines, "\n") + "\n")
	} else {
		pkgs, err := asbuilt.List(module)
		if err != nil {
			return err
		}
		text = asbuilt.Render(pkgs)
	}
	if out == "" {
		_, err := os.Stdout.Write(text)
		return err
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o750); err != nil {
		return err
	}
	return os.WriteFile(out, text, 0o600)
}
