// Command self-model-facts writes the as-built half of the architecture self-model,
// the OpenSysMLAsBuilt package, from the import graph `go list` reports.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/asbuilt"
)

func main() {
	os.Exit(execute(os.Args[1:], os.Stdout, os.Stderr))
}

// execute runs one command line and returns the exit code, reporting a failure as one
// line on stderr.
func execute(args []string, stdout, stderr io.Writer) int {
	if err := command(args, stdout); err != nil {
		fmt.Fprintln(stderr, "self-model-facts:", err)
		return 1
	}
	return 0
}

// command runs one command line; a request for help writes the usage to stdout and is
// no failure, and any other error of the command line is returned for main to report.
func command(args []string, stdout io.Writer) error {
	module, out, list, err := parse(args, stdout)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	return run(module, out, list)
}

// parse reads the command line, refusing -facts of a module named with -module and
// writing the usage to stdout when it is asked for.
func parse(args []string, stdout io.Writer) (module, out string, list bool, err error) {
	flags := flag.NewFlagSet("self-model-facts", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.StringVar(&module, "module", "..", "directory of the root module whose import graph is read; not accepted with -facts")
	flags.StringVar(&out, "o", "", "file to write; standard output when empty")
	flags.BoolVar(&list, "facts", false, "write the facts the self-model enumerates of the checkout this command is built from, one a line, instead of the as-built package")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			flags.SetOutput(stdout)
			fmt.Fprintln(stdout, "Usage of self-model-facts:")
			flags.PrintDefaults()
		}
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
