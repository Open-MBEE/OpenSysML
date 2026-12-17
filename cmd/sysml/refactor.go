//go:build !sysml_re && !sysml_norewrite

package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"

	modeledit "github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

var (
	fixModel     bool
	refactorings refactoringList
)

func init() {
	rewriteFeature.link(func(fs *flag.FlagSet) {
		fs.BoolVar(&fixModel, "fix", false, "Rewrite the model files in place with the fix of every diagnostic that has one to apply unprompted — its preferred fix, or its only one — and analyze again until none is left; the lints kept by -enable-lint and -disable-lint are the ones fixed, and -dry-run prints the first round as a diff instead")
		fs.Var(renameFlag{&refactorings}, "rename", "Rename the element `<element>=<name>` names by qualified name, and every reference to it in the files given, in place; refused when a reference would not survive (repeatable, applied in order with -extract-definition and -inline-definition)")
		fs.Var(extractFlag{&refactorings}, "extract-definition", "Extract the usage `<usage>[=<name>]` names by qualified name into a definition of its kind, in place: `part engine : A { … }` becomes `part def Engine :> A { … }` followed by `part engine : Engine;`; without a name the definition takes the usage's, capitalized; refused when a reference would no longer reach what it does (repeatable)")
		fs.Var(inlineFlag{&refactorings}, "inline-definition", "Inline the `<definition>` named by qualified name into the one usage it defines, in place, the inverse of -extract-definition: the usage takes the definition's generals as its types and its body, and the definition is removed; refused when anything else names the definition (repeatable)")
	})
}

// runRewrite rewrites the model files as the run's flags ask.
func runRewrite(files []string) error {
	if fixModel {
		return runFix(files)
	}
	return runRefactorings(files)
}

// refactoringList is -rename, -extract-definition and -inline-definition as
// written: the operations one run applies, in the order they were given.
type refactoringList struct {
	ops     []modeledit.Operation
	written []string
}

// named splits `<element>=<name>` at its last `=`; a value without one names the element alone.
func named(value string) (element, name string) {
	if i := strings.LastIndex(value, "="); i >= 0 {
		return strings.TrimSpace(value[:i]), strings.TrimSpace(value[i+1:])
	}
	return strings.TrimSpace(value), ""
}

type renameFlag struct{ list *refactoringList }

func (f renameFlag) String() string { return "" }

func (f renameFlag) Set(value string) error {
	element, name := named(value)
	if element == "" || name == "" {
		return errors.New("write the element and its new name as <element>=<name>")
	}
	f.list.ops = append(f.list.ops, modeledit.Rename(element, name))
	f.list.written = append(f.list.written, "-rename "+value)
	return nil
}

type extractFlag struct{ list *refactoringList }

func (f extractFlag) String() string { return "" }

func (f extractFlag) Set(value string) error {
	element, name := named(value)
	if element == "" {
		return errors.New("name the usage to extract a definition from, as <usage> or <usage>=<name>")
	}
	f.list.ops = append(f.list.ops, modeledit.ExtractDefinition(element, name))
	f.list.written = append(f.list.written, "-extract-definition "+value)
	return nil
}

type inlineFlag struct{ list *refactoringList }

func (f inlineFlag) String() string { return "" }

func (f inlineFlag) Set(value string) error {
	if strings.TrimSpace(value) == "" {
		return errors.New("name the definition to inline")
	}
	f.list.ops = append(f.list.ops, modeledit.InlineDefinition(strings.TrimSpace(value)))
	f.list.written = append(f.list.written, "-inline-definition "+value)
	return nil
}

// rewritesModel reports a run asked to rewrite the model files in place.
func rewritesModel() bool { return fixModel || len(refactorings.ops) > 0 }

// rewriteFlags names the flags that ask for it, for a message.
func rewriteFlags() string {
	if fixModel {
		return "-fix"
	}
	return "-rename, -extract-definition and -inline-definition"
}

// rewriteMisuse says why the run's other flags do not go with a rewrite, or "".
func rewriteMisuse() string {
	switch {
	case fixModel && len(refactorings.ops) > 0:
		return "-fix applies the fixes analysis found and " + refactorings.written[0] + " rewrites what it names; ask for one per run"
	case importDiagramPath != "":
		return rewriteFlags() + " and -import-diagram each rewrite the model; ask for one per run"
	case renderView != "" || renderAllDir != "" || convertFormat != "" || migrateFormat != "" || graphsSubject != "" || renderDoc != "" || renderDocsDir != "":
		return rewriteFlags() + " writes the model; -render, -render-all, -render-document, -render-documents, -convert, -migrate and -graphs each write documents out; ask for one per run"
	case outputPath != "":
		return rewriteFlags() + " writes the model files in place and cannot be combined with -output"
	case queryText != "" || len(evalExprs) > 0 || fromFormat != "":
		return rewriteFlags() + " cannot be combined with -query, -eval or -from"
	case flagGiven("sync-diff") || flagGiven("sync-apply") || compileCalc != "" || modelChecks.compare != "" || flagGiven("list"):
		return rewriteFlags() + " writes the model files; it cannot be combined with -sync-diff, -sync-apply, -compile, -compare-results or -list"
	}
	return ""
}

// loadToRewrite loads files as the model a rewrite is planned over; findings do
// not stop it, as a rewrite is refused only for the errors it would add.
func loadToRewrite(files []string) (*repl.Session, error) {
	if len(files) == 0 {
		return nil, errors.New("no model to rewrite; name its files, as `sysml model.sysml " + strings.Fields(rewriteFlags())[0] + "`")
	}
	sess := newSession()
	if _, err := sess.LoadPathsReport(files); err != nil {
		return nil, err
	}
	return sess, nil
}

// runRefactorings applies the run's refactorings as one edit: all of them are
// written, or none is.
func runRefactorings(files []string) error {
	sess, err := loadToRewrite(files)
	if err != nil {
		return err
	}
	result, err := sess.Refactor(refactorings.ops)
	if err != nil {
		var refusal *modeledit.Error
		if errors.As(err, &refusal) {
			if i := refusal.OperationIndex; i >= 0 && i < len(refactorings.written) {
				return fmt.Errorf("%s: %s; nothing was written", refactorings.written[i], refusal.Message)
			}
			return fmt.Errorf("%s; nothing was written", refusal.Message)
		}
		return err
	}
	if err := rewritable(sess, files, result.Documents); err != nil {
		return err
	}
	return writeRewrite(result.Documents, fmt.Sprintf("%d refactorings planned", len(refactorings.ops)))
}

// rewritable refuses a rewrite of a file the run did not name, or of one whose
// text on disk is not the notation it was loaded as: a graph format, a notebook.
func rewritable(sess *repl.Session, files []string, documents []model.DocumentEdit) error {
	named, err := sess.NamedFiles(files)
	if err != nil {
		return err
	}
	for _, edited := range documents {
		if bytes.Equal(edited.Original, edited.Content) {
			continue
		}
		// A model read from standard input has no file to write: its rewrite can only be previewed.
		if edited.Name == project.StdinName && slices.ContainsFunc(files, project.IsStdin) {
			if dryRun {
				continue
			}
			return errors.New("the model read from standard input has no file to rewrite; preview the rewrite with -dry-run; nothing was written")
		}
		if !named[edited.Name] {
			return fmt.Errorf("%s would be rewritten, and was loaded only because a file given refers to it; name it as well to rewrite it; nothing was written", edited.Name)
		}
		// #nosec G304 -- a model file the user named on the command line.
		onDisk, err := os.ReadFile(edited.Name)
		if err != nil {
			return err
		}
		if !bytes.Equal(onDisk, edited.Original) {
			return fmt.Errorf("%s is not written as the notation it was loaded as, so it cannot be rewritten in place; convert it with -convert sysml first; nothing was written", edited.Name)
		}
	}
	return nil
}

// writeRewrite commits the rewritten documents, or under -dry-run prints their diff.
func writeRewrite(documents []model.DocumentEdit, planned string) error {
	if dryRun {
		for _, edited := range documents {
			fmt.Fprint(os.Stdout, model.UnifiedDiff(edited.Name, edited.Original, edited.Content))
		}
		fmt.Fprintf(os.Stderr, "dry run: %s, nothing written\n", planned)
		return nil
	}
	if err := commitEditedDocuments(documents); err != nil {
		return err
	}
	for _, edited := range documents {
		if !bytes.Equal(edited.Original, edited.Content) {
			fmt.Fprintf(os.Stderr, "%s: written\n", edited.Name)
		}
	}
	return nil
}

// fixRounds bounds the rounds of -fix: a fix that uncovers another finding is
// followed, and one that keeps restoring what another removed does not loop.
const fixRounds = 10

// runFix applies the unprompted fixes of the files' diagnostics and analyzes
// again, until a round fixes nothing.
func runFix(files []string) error {
	fixed := 0
	for round := 0; round < fixRounds; round++ {
		sess, err := loadToRewrite(files)
		if err != nil {
			return err
		}
		plans, err := sess.PlanFixes(files)
		if err != nil {
			return err
		}
		if len(plans) == 0 {
			break
		}
		documents := make([]model.DocumentEdit, 0, len(plans))
		planned := 0
		for _, plan := range plans {
			documents = append(documents, plan.Document)
			lines := source.New(plan.Document.Name, plan.Document.Original).Lines()
			for _, r := range plan.Resolved {
				at := lines.PosAt(r.Diagnostic.Span.Offset)
				fmt.Fprintf(os.Stderr, "%s:%d:%d: %s: %s\n", plan.Document.Name, at.Line, at.Col, r.Diagnostic.Message, fixTitle(r.Fix.Title))
			}
			planned += len(plan.Resolved)
		}
		if err := rewritable(sess, files, documents); err != nil {
			return err
		}
		if dryRun {
			return writeRewrite(documents, fmt.Sprintf("%d fixes planned", planned))
		}
		if err := writeRewrite(documents, ""); err != nil {
			return err
		}
		fixed += planned
	}
	if fixed == 0 {
		fmt.Fprintln(os.Stderr, "nothing to fix: no diagnostic of the model has a fix to apply unprompted")
		return nil
	}
	fmt.Fprintf(os.Stderr, "%d fixes applied; check the model again for what is left\n", fixed)
	return nil
}

// fixTitle words a fix for the line reporting it.
func fixTitle(title string) string {
	if title == "" {
		return "fixed"
	}
	return "fixed (" + title + ")"
}
