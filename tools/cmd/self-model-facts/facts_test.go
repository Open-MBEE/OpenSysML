package main

import (
	"bytes"
	"errors"
	"io"
	"sort"
	"strings"
	"testing"
)

// TestFactsListEveryKind checks the list names facts of every kind the self-model
// enumerates, sorted and without repeats, so two lists compare line by line.
func TestFactsListEveryKind(t *testing.T) {
	lines, err := facts("../../..")
	if err != nil {
		t.Fatal(err)
	}
	if !sort.StringsAreSorted(lines) {
		t.Error("the facts are not sorted")
	}
	seen := map[string]bool{}
	kinds := map[string]int{}
	for _, line := range lines {
		if seen[line] {
			t.Errorf("%q is listed twice", line)
		}
		seen[line] = true
		kind, _, _ := strings.Cut(line, " ")
		kinds[kind]++
	}
	for _, kind := range []string{"package", "pass", "rpc", "mcp-tool", "flag", "variable"} {
		if kinds[kind] == 0 {
			t.Errorf("no %s is listed", kind)
		}
		delete(kinds, kind)
	}
	for kind := range kinds {
		t.Errorf("facts of the unknown kind %q are listed", kind)
	}
	for _, want := range []string{
		"package internal/syntax/parser",
		"pass GrammarViolationPass at syntax",
		"rpc Convert",
		"mcp-tool rename",
		"flag sysml -eval",
		"flag sysml-lsp -keep-line-breaks",
		"variable sysml OPENSYSML_MAX_STEPS",
	} {
		if !seen[want] {
			t.Errorf("%q is not listed", want)
		}
	}
}

// The passes, RPCs and MCP tools are the ones linked into the command, so -facts of
// another module would mix two trees and is refused.
func TestFactsOfAnotherModuleAreRefused(t *testing.T) {
	if _, _, _, err := parse([]string{"-facts", "-module", "../../.."}, io.Discard); !errors.Is(err, errFactsOfAnotherModule) {
		t.Errorf("-facts -module: got %v, want %v", err, errFactsOfAnotherModule)
	}
	if module, _, list, err := parse([]string{"-facts"}, io.Discard); err != nil || !list || module != ".." {
		t.Errorf("-facts: got module %q, facts %v, %v", module, list, err)
	}
	if module, _, list, err := parse([]string{"-module", "elsewhere"}, io.Discard); err != nil || list || module != "elsewhere" {
		t.Errorf("-module: got module %q, facts %v, %v", module, list, err)
	}
}

// TestHelpIsNoFailure checks -help writes the usage to stdout and exits 0, while a flag
// the command does not have exits 1 with one line on stderr and no usage.
func TestHelpIsNoFailure(t *testing.T) {
	for _, arg := range []string{"-help", "-h", "--help"} {
		var stdout, stderr bytes.Buffer
		if code := execute([]string{arg}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
			t.Errorf("%s: got exit code %d and stderr %q, want 0 and nothing written", arg, code, &stderr)
		}
		for _, want := range []string{"Usage of self-model-facts:", "-facts", "-module", "-o "} {
			if !strings.Contains(stdout.String(), want) {
				t.Errorf("%s: the usage on stdout lacks %q:\n%s", arg, want, &stdout)
			}
		}
	}
	var stdout, stderr bytes.Buffer
	code := execute([]string{"-no-such-flag"}, &stdout, &stderr)
	if want := "self-model-facts: flag provided but not defined: -no-such-flag\n"; code != 1 || stderr.String() != want || stdout.Len() != 0 {
		t.Errorf("-no-such-flag: got exit code %d, stderr %q and stdout %q, want 1, %q and nothing", code, &stderr, &stdout, want)
	}
}
