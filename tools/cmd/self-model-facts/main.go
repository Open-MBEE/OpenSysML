// Command self-model-facts writes the as-built half of the architecture self-model,
// the OpenSysMLAsBuilt package, from the import graph `go list` reports.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/asbuilt"
)

func main() {
	module, out, list, err := parse(os.Args[1:])
	if err == nil {
		err = run(module, out, list)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "self-model-facts:", err)
		os.Exit(1)
	}
}

// parse reads the command line, refusing -facts of a module named with -module.
func parse(args []string) (module, out string, list bool, err error) {
	flags := flag.NewFlagSet("self-model-facts", flag.ContinueOnError)
	flags.StringVar(&module, "module", "..", "directory of the root module whose import graph is read; not accepted with -facts")
	flags.StringVar(&out, "o", "", "file to write; standard output when empty")
	flags.BoolVar(&list, "facts", false, "write the facts the self-model enumerates of the checkout this command is built from, one a line, instead of the as-built package")
	if err := flags.Parse(args); err != nil {
		return "", "", false, err
	}
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "module" && list {
			err = errFactsOfAnotherModule
		}
	})
	return module, out, list, err
}

// errFactsOfAnotherModule refuses -facts with -module: the passes, RPCs and MCP tools are the
// ones linked into this command, so the packages and manual pages of another tree would not match.
var errFactsOfAnotherModule = errors.New("-facts lists the checkout this command is built from and takes no -module; run it with `go run -C <checkout>/tools`")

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
