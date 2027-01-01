package main

import (
	"errors"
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
	if _, _, _, err := parse([]string{"-facts", "-module", "../../.."}); !errors.Is(err, errFactsOfAnotherModule) {
		t.Errorf("-facts -module: got %v, want %v", err, errFactsOfAnotherModule)
	}
	if module, _, list, err := parse([]string{"-facts"}); err != nil || !list || module != ".." {
		t.Errorf("-facts: got module %q, facts %v, %v", module, list, err)
	}
	if module, _, list, err := parse([]string{"-module", "elsewhere"}); err != nil || list || module != "elsewhere" {
		t.Errorf("-module: got module %q, facts %v, %v", module, list, err)
	}
}
