//go:build !sysml_re && !sysml_norewrite

package repl

import (
	"errors"
	"fmt"
	"strings"

	sedit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

func refactorLinked() bool { return true }

const refactorUsage = "usage: %refactor rename <element> <name> | extract <usage> [as <name>] | inline <definition>, then [dry-run]"

// doRefactor reads one refactoring and rewrites the session's model by it.
func (s *Session) doRefactor(tail string) ([]string, bool, error) {
	args := parseArgs(strings.TrimSpace(tail))
	dry := len(args) > 0 && args[len(args)-1] == "dry-run"
	if dry {
		args = args[:len(args)-1]
	}
	var op sedit.Operation
	var done string
	switch {
	case len(args) == 3 && args[0] == "rename":
		op, done = sedit.Rename(args[1], args[2]), fmt.Sprintf("renamed %s to %s", args[1], args[2])
	case len(args) == 2 && args[0] == "extract":
		op, done = sedit.ExtractDefinition(args[1], ""), fmt.Sprintf("extracted %s into a definition", args[1])
	case len(args) == 4 && args[0] == "extract" && args[2] == "as":
		op, done = sedit.ExtractDefinition(args[1], args[3]), fmt.Sprintf("extracted %s into the definition %s", args[1], args[3])
	case len(args) == 2 && args[0] == "inline":
		op, done = sedit.InlineDefinition(args[1]), fmt.Sprintf("inlined %s into the usage it defines", args[1])
	default:
		return s.usage(refactorUsage), false, nil
	}
	return s.refactor(op, done, dry).Lines, false, nil
}

// refactor applies op through the document declaring its target and commits the
// rewrite to the snippets holding it, or, dry, only shows it.
func (s *Session) refactor(op sedit.Operation, done string, dry bool) Verdict {
	fail := func(err error) Verdict {
		return Verdict{Subject: op.Target, Status: VerdictFails, Lines: []string{errPrefix + err.Error(), "  the model was left unchanged"}}
	}
	name, err := s.ws.DeclaringDocument(op.Target)
	if err != nil {
		return fail(err)
	}
	result, _, _, err := s.ws.ApplyEdit(name, []sedit.Operation{op}, nil)
	if err != nil {
		var refusal *sedit.Error
		if errors.As(err, &refusal) {
			return fail(errors.New(refusal.Message))
		}
		return fail(err)
	}
	edited, err := s.diagramSnippets(result.Documents)
	if err != nil {
		return fail(err)
	}
	head := "✓ " + done
	if dry {
		head = "dry run: would have " + done + "; the model is unchanged"
	} else if err := s.commitImport(edited); err != nil {
		return fail(err)
	}
	lines := []string{head}
	for _, d := range result.Documents {
		label := d.Name
		if label == docName {
			label = "the session"
		}
		if diff := model.UnifiedDiff(label, d.Original, d.Content); diff != "" {
			lines = append(lines, strings.Split(strings.TrimRight(diff, "\n"), "\n")...)
		}
	}
	return Verdict{Subject: op.Target, Status: VerdictHolds, Lines: lines}
}
