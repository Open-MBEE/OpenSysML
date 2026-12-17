package repl

import (
	"fmt"

	sedit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// ApplyModelEdit applies ops to the session document named name, as the
// editor's panel applies its edits, and answers each document they rewrite.
func (s *Session) ApplyModelEdit(name string, ops []sedit.Operation) (*model.EditResult, error) {
	defer s.enter()()
	res, _, ok, err := s.ws.ApplyEdit(name, ops, nil)
	if err == nil && !ok {
		err = fmt.Errorf("%s is not a document of the session", name)
	}
	return res, err
}

// Refactor applies ops, each naming its target by qualified name, through the
// document declaring the first one's, and answers each document they rewrite.
func (s *Session) Refactor(ops []sedit.Operation) (*model.EditResult, error) {
	defer s.enter()()
	if len(ops) == 0 {
		return nil, &sedit.Error{Failure: sedit.FailureNoOperations, Message: "no edit operations requested"}
	}
	name, err := s.ws.DeclaringDocument(ops[0].Target)
	if err != nil {
		return nil, err
	}
	res, _, _, err := s.ws.ApplyEdit(name, ops, nil)
	return res, err
}

// FixPlan is what PlanFixes found to fix in one loaded file.
type FixPlan struct {
	Document model.DocumentEdit
	// Resolved are the diagnostics the plan's fixes resolve.
	Resolved []diag.Resolution
}

// PlanFixes plans the unprompted fixes of each loaded file paths name, leaving the session
// as it is. A file loaded only because another refers to it is not one of them.
func (s *Session) PlanFixes(paths []string) ([]FixPlan, error) {
	defer s.enter()()
	named, err := s.namedFiles(paths)
	if err != nil {
		return nil, err
	}
	var out []FixPlan
	for _, sn := range s.snippets {
		// An open submission is not analyzed.
		if sn.open || !named[sn.origin] {
			continue
		}
		if fixed, resolved, ok := s.ws.Fixes(sn.origin); ok && len(resolved) > 0 {
			out = append(out, FixPlan{Document: fixed, Resolved: resolved})
		}
	}
	return out, nil
}

// NamedFiles is the session documents that are the files paths name, each read
// whole from its own file: not one loaded for its references, nor a notebook's cell.
func (s *Session) NamedFiles(paths []string) (map[string]bool, error) {
	defer s.enter()()
	return s.namedFiles(paths)
}

func (s *Session) namedFiles(paths []string) (map[string]bool, error) {
	files, err := s.expandPaths(paths)
	if err != nil {
		return nil, err
	}
	keys := make(map[string]bool, len(files))
	for _, file := range files {
		keys[fileKeyOf(file)] = true
	}
	named := map[string]bool{}
	for _, sn := range s.snippets {
		if sn.origin != "" && sn.of == "" && keys[sn.key] {
			named[sn.origin] = true
		}
	}
	return named, nil
}
