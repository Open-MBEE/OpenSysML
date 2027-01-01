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

// TestHelpIsNoFailure checks -help writes the usage to stdout and is not reported as an
// error, while a flag the command does not have still is and writes nothing there.
func TestHelpIsNoFailure(t *testing.T) {
	for _, arg := range []string{"-help", "-h", "--help"} {
		var stdout bytes.Buffer
		if err := command([]string{arg}, &stdout); err != nil {
			t.Errorf("%s: got %v, want no error", arg, err)
		}
		for _, want := range []string{"Usage of self-model-facts:", "-facts", "-module", "-o "} {
			if !strings.Contains(stdout.String(), want) {
				t.Errorf("%s: the usage on stdout lacks %q:\n%s", arg, want, &stdout)
			}
		}
	}
	var stdout bytes.Buffer
	if err := command([]string{"-no-such-flag"}, &stdout); err == nil || stdout.Len() != 0 {
		t.Errorf("-no-such-flag: got error %v and stdout %q, want an error and nothing written", err, &stdout)
	}
}
