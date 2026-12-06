package main

import (
	"encoding/json"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/report/junit"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/report/sarif"
	"io"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/doc/queryexec"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// The prefix this command reports a failure under, as `prog: ` does in any Unix
// tool, and the one the prompt renders the same failure under.
const (
	commandPrefix = "sysml: "
	promptPrefix  = "error: "
)

// asCommandProblem restates the lines of a check that could not be made in the
// command's prefix. A line locating a finding in the source
// (`model.sysml:1:42: error: …`) is about the model, and keeps its own shape.
func asCommandProblem(lines []string) []string {
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, promptPrefix); ok {
			line = commandPrefix + rest
		}
		out = append(out, line)
	}
	return out
}

// reporter collects what a check mode run decided and reports it, either as the
// lines the prompt prints or as one JSON document. It also owns the exit status,
// which is the same in both forms: the worst verdict reached, or the status of a
// check that could not be made.
type reporter struct {
	out io.Writer
	err io.Writer
	// format is the report's format; machine says it is one document written
	// at the end rather than lines printed as the run goes.
	format  string
	machine bool
	// output names the file the document is written to, stdout when empty.
	output string
	// root is the workspace root the report's paths are relative to, and files
	// the model files checked, which a JUnit report has a suite for each of.
	root  string
	files []string
	// suppressed is how many findings the -baseline file kept out.
	suppressed int
	// warningsAsErrors is the exit policy -warnings-as-errors sets.
	warningsAsErrors bool

	verdicts       []repl.Verdict
	statusVerdicts []repl.Verdict
	report         checkReport
	// findings counts the model errors the run itself produced, which are
	// reported as diagnostics and decide no check.
	findings int
}

// checkReport is the JSON document -json writes: what was checked, what analysis
// found, what stopped a check, and the status the exit code reports. It is the
// contract a caller parses, so the fields are always present, `null` for what a
// run produced nothing of.
type checkReport struct {
	// Status is the worst verdict reached: holds, fails or unresolved.
	Status string `json:"status"`
	Exit   int    `json:"exit"`
	// Checks are the verdicts and runs, in the order they were decided.
	Checks []checkResult `json:"checks"`
	// Diagnostics is what analysis of the model found.
	Diagnostics []diagnostic `json:"diagnostics"`
	// Output is what the run printed about itself: loads, evaluations, objects.
	Output []string `json:"output"`
	// Errors is what stopped a check from being made.
	Errors []string `json:"errors"`
	// Suppressed is how many findings the -baseline file kept out of Diagnostics.
	Suppressed int `json:"suppressed,omitempty"`
}

// diagnostic is one finding about the model, as the JSON report spells it.
type diagnostic struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	// File is the model file the finding is in, which Line and Column locate it in.
	File   string `json:"file"`
	Line   int    `json:"line"`
	Column int    `json:"column"`
	Pass   string `json:"pass"`
	Code   string `json:"code"`
	// Fixes are the edits that resolve the finding, when analysis knows them.
	Fixes []fix `json:"fixes,omitempty"`
	// utf16Column is Column in UTF-16 code units, which SARIF counts columns in.
	utf16Column int
}

// fix is one way to resolve a diagnostic, as the JSON report spells it.
type fix struct {
	Title     string `json:"title"`
	Preferred bool   `json:"preferred,omitempty"`
	Edits     []edit `json:"edits"`
}

// edit replaces the text from line:column up to endLine:endColumn (exclusive)
// of the finding's file with newText.
type edit struct {
	Line      int    `json:"line"`
	Column    int    `json:"column"`
	EndLine   int    `json:"endLine"`
	EndColumn int    `json:"endColumn"`
	NewText   string `json:"newText"`
	// The columns in UTF-16 code units, for SARIF.
	utf16Column, utf16EndColumn int
}

// namedValue is one value a check or run produced, as the JSON report spells it.
type namedValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	// OrderDependent counts the run's unresolved choice points touching the
	// value; absent for a value nothing order-dependent wrote.
	OrderDependent int `json:"orderDependent,omitempty"`
}

// namedValues converts what a verdict produced into the reported form.
func namedValues(values []repl.NamedValue) []namedValue {
	if len(values) == 0 {
		return nil
	}
	out := make([]namedValue, 0, len(values))
	for _, v := range values {
		out = append(out, namedValue{Name: v.Name, Value: v.Value, OrderDependent: v.OrderDependent})
	}
	return out
}

// checkResult is one verdict or run in the JSON report.
type checkResult struct {
	Subject string `json:"subject"`
	Status  string `json:"status"`
	// Values are what the check or run produced: a calculation's result, a
	// machine's configuration.
	Values []namedValue `json:"values"`
	// Lines is the verdict as the prompt prints it.
	Lines []string `json:"lines"`
	// Outcome is the QVTS record behind a document query that could not be run:
	// `pathError` or `modelError` with its step and frontier; absent otherwise.
	Outcome *queryexec.Outcome `json:"outcome,omitempty"`
	// ResultView is a document query's answer as a QVTSView::QueryResult view, under -as-view.
	ResultView string `json:"resultView,omitempty"`
	// Verifications are the verdicts the bodies of the verification cases
	// verifying the requirement produced, reported beside its own.
	Verifications []verificationVerdict `json:"verifications,omitempty"`
	// Evaluations are the applications an analysis run made of its own calcs as
	// values — a trade study's evaluation of each alternative — in the order made.
	Evaluations []caseEvaluation `json:"evaluations,omitempty"`
	// Rows are the runs a sweep made, one per row of its table; `null` for every
	// other kind of check.
	Rows []checkRow `json:"rows"`
	// Table is the row set a document query returned, as data; only a query has one.
	Table *checkTable `json:"table,omitempty"`
	// Outcomes are the distinct outcomes an exploration reached, in canonical
	// order, and Exploration how it ended; only a run under `explore` has them.
	Outcomes    []checkOutcome    `json:"outcomes,omitempty"`
	Exploration *checkExploration `json:"exploration,omitempty"`
	// Plan is how the engines answered and Results what each answered, one entry
	// per engine that ran (empty when every engine refused); only a check put to
	// the engines has them.
	Plan    *checkPlan      `json:"plan,omitempty"`
	Results []checkResultOf `json:"results,omitzero"`
}

// checkPlan is how a check was answered in the JSON report: the selection made,
// every engine consulted in order, the standing that stood, the disagreements resolved
// and what the plan's workers cost.
type checkPlan struct {
	// Engine is the selection: auto, all, or the engine named.
	Engine   string      `json:"engine"`
	Standing string      `json:"standing"`
	Steps    []checkStep `json:"steps"`
	// Disagreements are the contradictions all resolved, each in the interpreter's favor.
	Disagreements []checkDisagreement `json:"disagreements,omitempty"`
	// Workers is how many workers the plan built for its engines' runs, and Warming the
	// wall time in milliseconds building them took; the human-readable report omits both.
	Workers int     `json:"workers"`
	Warming float64 `json:"warming"`
}

// checkStep is one engine's part in the plan.
type checkStep struct {
	Engine string `json:"engine"`
	// Status is answered, refused, failed or cancelled.
	Status string `json:"status"`
	// Detail is the refusal or the fault, empty for an engine that answered.
	Detail string `json:"detail,omitempty"`
	// Bounds is the bound a cancelled engine reached.
	Bounds []checkBound `json:"bounds,omitempty"`
}

// checkDisagreement is one contradiction the composition under all resolved.
type checkDisagreement struct {
	Stands  string `json:"stands"`
	Demoted string `json:"demoted"`
	// Claim and Strength are what the demoted engine answered before it was demoted.
	Claim    string `json:"claim"`
	Strength string `json:"strength"`
	Reason   string `json:"reason"`
}

// checkResultOf is what one engine answered, as the JSON report spells it.
type checkResultOf struct {
	Engine   string       `json:"engine"`
	Claim    string       `json:"claim"`
	Strength string       `json:"strength"`
	Bounds   []checkBound `json:"bounds"`
	// Witness is the execution the interpreter replays to exhibit the claim; `null` without one.
	Witness *checkWitness `json:"witness"`
	// Contrast is the second execution of a sensitivity, ending the feature at the
	// other value; absent from every other claim.
	Contrast *checkWitness `json:"contrast,omitempty"`
	// Reason is why nothing is claimed, or what bounds a bounded negative answer
	// to a Sensitive question; empty for every other covered result.
	Reason string `json:"reason,omitempty"`
	// Scope is how far short of quiescence the claim was observed; it holds there.
	Scope    []string `json:"scope,omitempty"`
	Standing string   `json:"standing"`
	// Inputs are the features of the initial state the engine quantified over or
	// pinned, each with its domain, and Assumptions the constraints it assumed over
	// them; only a symbolic engine reports either.
	Inputs      []checkInput `json:"inputs,omitempty"`
	Assumptions []string     `json:"assumptions,omitempty"`
	// Check is the search the check engine made; only its results have one.
	Check *checkSearch `json:"check,omitempty"`
}

// checkInput is one feature of the initial state as an engine took it: free in
// its domain, or pinned at the value the model or the caller fixed.
type checkInput struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// Domain is the set of values the engine let the feature range over, empty
	// when the declared type alone bounds it.
	Domain string `json:"domain,omitempty"`
	Free   bool   `json:"free"`
	// Optional marks a free feature whose multiplicity admits no value, so the
	// engine ranged over its absence too; a witness spells that `null`.
	Optional bool `json:"optional,omitempty"`
	// Value is the value the feature is pinned at, empty for a free one.
	Value string `json:"value,omitempty"`
}

// checkInputs converts the inputs an engine reported into the reported form.
func checkInputs(inputs []analysis.Input) []checkInput {
	if len(inputs) == 0 {
		return nil
	}
	out := make([]checkInput, 0, len(inputs))
	for _, in := range inputs {
		out = append(out, checkInput{Name: in.Name, Type: in.Type, Domain: in.Domain, Free: in.Free, Optional: in.Optional, Value: in.Value})
	}
	return out
}

// checkSearch is how the check engine's search ended in the JSON report: its
// verdict, what it searched, the bounds it hit, and what it found.
type checkSearch struct {
	Verdict string `json:"verdict"`
	States  int    `json:"states"`
	Moves   int    `json:"moves"`
	Depth   int    `json:"depth"`
	// BoundsHit names the bounds the search hit, `[]` when it was exhaustive.
	BoundsHit  []string         `json:"boundsHit"`
	Violations []checkViolation `json:"violations"`
	Divergent  []checkDivergent `json:"divergent"`
	// Outcomes are the distinct final outcomes complete schedules reached.
	Outcomes []string `json:"outcomes"`
	// MassLowerBound reports the violations' masses are lower bounds.
	MassLowerBound bool `json:"massLowerBound"`
	// Coverage is every state entered and transition taken over all the
	// searched schedules, not only the witnesses, counted per schedule.
	Coverage checkCoverage `json:"coverage"`
}

// checkCoverage is what every run or schedule entered and took, not only the
// witness of each outcome.
type checkCoverage struct {
	States      []checkCoverageEntry `json:"states"`
	Transitions []checkCoverageEntry `json:"transitions"`
}

// checkCoverageEntry is one state entered or transition taken: Path qualifies
// it by the instance running the machine (`Cov::Sys#1.m.run: s0 -> viaB`),
// Declaration by its declaration (`Cov::M::run::s0 -> viaB`), and Runs counts
// the runs (schedules, under the check engine) that did so.
type checkCoverageEntry struct {
	Path        string `json:"path"`
	Declaration string `json:"declaration"`
	Runs        int    `json:"runs"`
}

func checkCoverageOf(c runtime.Coverage) checkCoverage {
	return checkCoverage{States: checkCoverageEntries(c.States), Transitions: checkCoverageEntries(c.Transitions)}
}

func checkCoverageEntries(entries []runtime.CoverageEntry) []checkCoverageEntry {
	out := make([]checkCoverageEntry, 0, len(entries))
	for _, e := range entries {
		out = append(out, checkCoverageEntry{Path: e.Path, Declaration: e.Declaration, Runs: e.Runs})
	}
	return out
}

// checkViolation is one violation the search found, with the schedule reaching it.
type checkViolation struct {
	Kind string `json:"kind"`
	// Name is the property violated, empty for a deadlock or a failure.
	Name string `json:"name,omitempty"`
	// Error is the deadlock or failure as reported, empty for a property.
	Error string `json:"error,omitempty"`
	Depth int    `json:"depth"`
	// Mass is the probability of the schedules reaching this violation, a lower
	// bound while the report's massLowerBound holds.
	Mass float64 `json:"mass"`
	// Witness is the choices that fix the schedule, Draws the random values it drew,
	// and Path where the witness file was written, empty without a directory.
	Witness []string `json:"witness"`
	Draws   []string `json:"draws,omitempty"`
	Path    string   `json:"path,omitempty"`
}

// checkDivergent is one feature the schedule decides the final value of.
type checkDivergent struct {
	Feature string                `json:"feature"`
	Values  []checkDivergentValue `json:"values"`
}

// checkDivergentValue is one final value of a divergent feature and a schedule reaching it.
type checkDivergentValue struct {
	Value   string   `json:"value"`
	Witness []string `json:"witness"`
	Draws   []string `json:"draws,omitempty"`
	Path    string   `json:"path,omitempty"`
}

// checkBound is one limit an engine took, and whether it reached it.
type checkBound struct {
	Name    string `json:"name"`
	Limit   int64  `json:"limit"`
	Reached bool   `json:"reached"`
}

// checkWitness is a replayable execution: the policy it ran under, the input
// values it starts from and its choices.
type checkWitness struct {
	Schedule string `json:"schedule"`
	// Inputs are the values the witness fixes for the free inputs before its first
	// move, as the notation spells them; absent when it fixes none.
	Inputs []checkWitnessInput `json:"inputs,omitempty"`
	// Draws are the random values the execution drew, as the witness file's
	// `draw <what> = <value>` lines spell them; absent when it drew none.
	Draws   []string `json:"draws,omitempty"`
	Choices []string `json:"choices"`
	// Path is the witness file written under -check-witness, empty without one.
	Path string `json:"path,omitempty"`
}

// checkWitnessInput is one feature a witness fixes and the value it fixes it at,
// keyed as the witness file's `input <feature> = <value>` line is.
type checkWitnessInput struct {
	Feature string `json:"feature"`
	Value   string `json:"value"`
}

// checkBounds converts the bounds an engine took into the reported form; a
// result's bounds are always present, `[]` for an engine that took none.
func checkBounds(bounds analysis.Bounds) []checkBound {
	out := make([]checkBound, 0, len(bounds))
	for _, b := range bounds {
		out = append(out, checkBound{Name: b.Name, Limit: b.Limit, Reached: b.Reached})
	}
	return out
}

// checkWitnessOf converts a result's witness into the reported form.
func checkWitnessOf(w *analysis.Witness) *checkWitness {
	if w == nil {
		return nil
	}
	out := &checkWitness{Schedule: w.Schedule.String(), Draws: drawStrings(w.Draws), Choices: choiceStrings(w.Choices), Path: w.Written}
	for _, in := range w.Inputs {
		out.Inputs = append(out.Inputs, checkWitnessInput{Feature: in.Feature, Value: in.Written})
	}
	return out
}

// checkPlanOf converts the plan that answered a check into the reported form.
func checkPlanOf(plan *analysis.Plan) *checkPlan {
	if plan == nil {
		return nil
	}
	out := &checkPlan{
		Engine:   plan.Selection.String(),
		Standing: plan.Standing(),
		Steps:    make([]checkStep, 0, len(plan.Steps)),
		Workers:  plan.Workers,
		Warming:  float64(plan.Warming.Nanoseconds()) / 1e6,
	}
	for _, step := range plan.Steps {
		s := checkStep{Engine: step.Engine}
		switch {
		case step.Refusal != nil:
			s.Status, s.Detail = "refused", step.Refusal.Error()
		case step.Cancelled:
			s.Status = "cancelled"
			if len(step.Bounds) > 0 {
				s.Bounds = checkBounds(step.Bounds)
			}
		case step.Err != nil:
			s.Status, s.Detail = "failed", step.Err.Error()
		default:
			s.Status = "answered"
		}
		out.Steps = append(out.Steps, s)
	}
	for _, d := range plan.Disagreements {
		out.Disagreements = append(out.Disagreements, checkDisagreement{
			Stands:   d.Stands,
			Demoted:  d.Demoted,
			Claim:    d.Claimed.Claim.String(),
			Strength: d.Claimed.Strength.String(),
			Reason:   d.Reason,
		})
	}
	return out
}

// checkResultsOf converts what each engine of a plan answered into the reported form.
func checkResultsOf(plan *analysis.Plan) []checkResultOf {
	if plan == nil {
		return nil
	}
	results := plan.Results()
	out := make([]checkResultOf, 0, len(results))
	for _, r := range results {
		out = append(out, checkResultOf{
			Engine:      r.Engine,
			Claim:       r.Claim.String(),
			Strength:    r.Strength.String(),
			Bounds:      checkBounds(r.Bounds),
			Witness:     checkWitnessOf(r.Witness),
			Contrast:    checkWitnessOf(r.Contrast),
			Reason:      r.Reason,
			Scope:       scopeOf(r.Scope),
			Standing:    r.Standing(),
			Inputs:      checkInputs(r.Inputs),
			Assumptions: r.Assumptions,
			Check:       checkSearchOf(r.Check()),
		})
	}
	return out
}

// checkSearchOf converts a check engine's search into the reported form.
func checkSearchOf(checked *analysis.Checked) *checkSearch {
	if checked == nil || checked.Report == nil {
		return nil
	}
	report := checked.Report
	out := &checkSearch{
		Verdict:        report.Verdict.String(),
		States:         report.States,
		Moves:          report.Moves,
		Depth:          report.MaxDepth,
		BoundsHit:      append([]string{}, report.BoundsHit...),
		MassLowerBound: report.MassBounded,
		Coverage:       checkCoverageOf(report.Coverage),
		Violations:     make([]checkViolation, 0, len(report.Violations)),
		Divergent:      make([]checkDivergent, 0, len(report.Divergent)),
		Outcomes:       make([]string, 0, len(report.Finals)),
	}
	for i, v := range report.Violations {
		violation := checkViolation{Kind: v.Kind.String(), Name: v.Name, Depth: v.Depth, Mass: v.Mass, Witness: choiceStrings(v.Witness.Choices), Draws: drawStrings(v.Witness.Draws), Path: pathAt(checked.Violations, i)}
		if v.Err != nil {
			violation.Error = v.Err.Error()
		}
		out.Violations = append(out.Violations, violation)
	}
	for i, d := range report.Divergent {
		var paths []string
		if i < len(checked.Divergent) {
			paths = checked.Divergent[i]
		}
		divergent := checkDivergent{Feature: d.Feature, Values: make([]checkDivergentValue, 0, len(d.Values))}
		for j, value := range d.Values {
			divergent.Values = append(divergent.Values, checkDivergentValue{Value: value.Value, Witness: choiceStrings(value.Witness.Choices), Draws: drawStrings(value.Witness.Draws), Path: pathAt(paths, j)})
		}
		out.Divergent = append(out.Divergent, divergent)
	}
	for _, final := range report.Finals {
		out.Outcomes = append(out.Outcomes, final.Outcome)
	}
	return out
}

// choiceStrings spells a schedule's choices, `[]` for a run facing none.
func choiceStrings(choices []runtime.ChoiceTaken) []string {
	out := make([]string, 0, len(choices))
	for _, c := range choices {
		out = append(out, c.String())
	}
	return out
}

// drawStrings spells each draw as the witness file does; nil for none.
func drawStrings(draws []runtime.DrawTaken) []string {
	if len(draws) == 0 {
		return nil
	}
	out := make([]string, 0, len(draws))
	for _, d := range draws {
		out = append(out, d.String())
	}
	return out
}

// pathAt is the i'th witness path, "" when none was written.
func pathAt(paths []string, i int) string {
	if i < len(paths) {
		return paths[i]
	}
	return ""
}

// checkOutcome is one distinct outcome of an exploration in the JSON report.
type checkOutcome struct {
	Values []namedValue `json:"values"`
	// Error is what stopped the runs reaching this outcome, empty for one they completed.
	Error            string                 `json:"error,omitempty"`
	Linearizations   int                    `json:"linearizations"`
	Probability      *float64               `json:"probability,omitempty"`
	ProbabilityRange *checkProbabilityRange `json:"probabilityRange,omitempty"`
	// Witness is one run's choice sequence, a choice per entry in run order.
	Witness []string `json:"witness"`
}

type checkProbabilityRange struct {
	Min float64 `json:"min"`
	Max float64 `json:"max"`
}

// checkExploration is how an exploration ended in the JSON report.
type checkExploration struct {
	Complete bool `json:"complete"`
	Runs     int  `json:"runs"`
	// BudgetsHit names the budgets hit, `runs` before `depth`; empty when complete.
	BudgetsHit           []string `json:"budgetsHit"`
	FailedLinearizations int      `json:"failedLinearizations,omitempty"`
	// ProbabilitiesLowerBound reports the outcomes' probabilities are lower bounds.
	ProbabilitiesLowerBound bool `json:"probabilitiesLowerBound"`
	// Coverage is every state entered and transition taken over all the runs,
	// not only the witnesses, counted per run.
	Coverage checkCoverage `json:"coverage"`
}

// checkOutcomes converts the outcomes of an exploration into the reported form.
func checkOutcomes(outcomes []repl.VerdictOutcome) []checkOutcome {
	if len(outcomes) == 0 {
		return nil
	}
	out := make([]checkOutcome, 0, len(outcomes))
	for _, o := range outcomes {
		co := checkOutcome{
			Values:         namedValues(o.Values),
			Error:          o.Error,
			Linearizations: o.Linearizations,
			Witness:        append([]string{}, o.Witness...),
		}
		if o.Probability != nil {
			co.ProbabilityRange = &checkProbabilityRange{Min: o.Probability.Min, Max: o.Probability.Max}
			if o.Probability.Exact() {
				probability := o.Probability.Min
				co.Probability = &probability
			}
		}
		out = append(out, co)
	}
	return out
}

// checkExplorationOf converts how an exploration ended into the reported form.
func checkExplorationOf(x *repl.VerdictExploration) *checkExploration {
	if x == nil {
		return nil
	}
	return &checkExploration{
		Complete:                x.Complete,
		Runs:                    x.Runs,
		BudgetsHit:              append([]string{}, x.BudgetsHit...),
		FailedLinearizations:    x.FailedLinearizations,
		ProbabilitiesLowerBound: x.ProbabilitiesBounded,
		Coverage:                checkCoverageOf(x.Coverage),
	}
}

// caseEvaluation is one application an analysis run made of a calc as a value.
type caseEvaluation struct {
	Function  string   `json:"function"`
	Arguments []string `json:"arguments"`
	// Result is the value computed; absent when the evaluation failed.
	Result string `json:"result,omitempty"`
	// Error is what stopped the evaluation, empty for one that completed.
	Error string `json:"error,omitempty"`
	// Selected marks the evaluation of the alternative the run selected; Tied one
	// whose result equals the selected one's without being selected.
	Selected bool `json:"selected,omitempty"`
	Tied     bool `json:"tied,omitempty"`
}

// caseEvaluations reports the evaluations of a check as JSON data.
func caseEvaluations(evaluations []repl.Evaluation) []caseEvaluation {
	if len(evaluations) == 0 {
		return nil
	}
	out := make([]caseEvaluation, 0, len(evaluations))
	for _, e := range evaluations {
		arguments := e.Arguments
		if arguments == nil {
			arguments = []string{}
		}
		out = append(out, caseEvaluation{
			Function:  e.Function,
			Arguments: arguments,
			Result:    e.Result,
			Error:     e.Error,
			Selected:  e.Selected,
			Tied:      e.Tied,
		})
	}
	return out
}

// verificationVerdict is one verdict a verification case body produced.
type verificationVerdict struct {
	Case string `json:"case"`
	Kind string `json:"kind"`
	// Detail is why an error or inconclusive verdict decided nothing.
	Detail string `json:"detail,omitempty"`
	// Subcase marks a case another case performed as a step of its body.
	Subcase bool `json:"subcase,omitempty"`
	// Object names the object the case ran as a feature of; empty for a package-level case.
	Object string `json:"object,omitempty"`
}

// checkRow is one run of a sweep in the JSON report.
type checkRow struct {
	// Inputs are the parameters the row bound, in the order the ranges were given.
	Inputs   []namedValue `json:"inputs"`
	Outputs  []namedValue `json:"outputs"`
	Verdicts []namedValue `json:"verdicts"`
	// Evaluations are the applications that run made of the case's calcs as values.
	Evaluations []caseEvaluation `json:"evaluations,omitempty"`
	// Milliseconds is the wall time of that run.
	Milliseconds float64 `json:"milliseconds"`
	// Error is what stopped the run, empty for one that completed.
	Error string `json:"error"`
}

// checkTable is a document query's row set in the JSON report.
type checkTable struct {
	// Columns are the projected properties, in order; Rows one entry per returned row.
	Columns []string        `json:"columns"`
	Rows    []checkTableRow `json:"rows"`
}

// checkTableRow is one row: its element, and per column the values the cell holds
// as the prompt prints them — empty for an empty cell, several for a collection.
type checkTableRow struct {
	Element string     `json:"element"`
	Cells   [][]string `json:"cells"`
}

// checkTableOf converts a query's table into the reported form; nil for no table.
func checkTableOf(table *repl.VerdictTable) *checkTable {
	if table == nil {
		return nil
	}
	out := &checkTable{Columns: append([]string{}, table.Columns...), Rows: make([]checkTableRow, 0, len(table.Rows))}
	for _, row := range table.Rows {
		cells := make([][]string, len(row.Cells))
		for i, cell := range row.Cells {
			cells[i] = append([]string{}, cell...)
		}
		out.Rows = append(out.Rows, checkTableRow{Element: row.Element, Cells: cells})
	}
	return out
}

// checkRows converts the runs of a sweep into the reported form.
func checkRows(rows []repl.VerdictRow) []checkRow {
	if len(rows) == 0 {
		return nil
	}
	out := make([]checkRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, checkRow{
			Inputs:       namedValues(row.Inputs),
			Outputs:      namedValues(row.Outputs),
			Verdicts:     namedValues(row.Verdicts),
			Evaluations:  caseEvaluations(row.Evaluations),
			Milliseconds: row.Millis,
			Error:        row.Error,
		})
	}
	return out
}

func newReporter(format, output string) *reporter {
	root, err := os.Getwd()
	if err != nil {
		root = "."
	}
	return &reporter{out: os.Stdout, err: os.Stderr, format: format, machine: format != formatText, output: output, root: root}
}

// info reports what the run did, which is not a verdict about the model.
func (r *reporter) info(lines []string) {
	if len(lines) == 0 {
		return
	}
	if r.machine {
		r.report.Output = append(r.report.Output, lines...)
		return
	}
	writeLines(r.out, lines)
}

// problem reports lines about something that stopped the run, which are kept off
// stdout so that redirecting a verdict report cannot hide them.
func (r *reporter) problem(lines []string) {
	if len(lines) == 0 {
		return
	}
	if r.machine {
		r.report.Output = append(r.report.Output, lines...)
		return
	}
	writeLines(r.err, lines)
}

// failed records what stopped a check from being made, which makes the run
// unresolved however the checks themselves came out.
func (r *reporter) failed(message string) {
	r.report.Errors = append(r.report.Errors, message)
	// A SARIF or JUnit document has no place for what stopped the run, so it is
	// printed as in the line form; the JSON document carries it in errors.
	if r.format != formatJSON {
		fmt.Fprintln(r.err, commandPrefix+message)
	}
}

// finding records a diagnostic the run itself produced — a feature value whose value
// could not be materialized — and reports it like one analysis found. It is a
// model error rather than a verdict, so it leaves the run undecided.
func (r *reporter) finding(message string) {
	r.findings++
	r.report.Diagnostics = append(r.report.Diagnostics, diagnostic{
		Severity: "error",
		Message:  message,
		Pass:     "runtime",
		Code:     "runtime.materialize",
	})
	if !r.machine {
		fmt.Fprintln(r.err, promptPrefix+message)
	}
}

// warn records something about the run that is no model error and decides no
// check — a check that was bounded rather than completed.
func (r *reporter) warn(message string) {
	r.report.Diagnostics = append(r.report.Diagnostics, diagnostic{
		Severity: "warning",
		Message:  message,
		Pass:     "runtime",
		Code:     "runtime.materialize.bounded",
	})
	if !r.machine {
		fmt.Fprintln(r.err, "warning: "+message)
	}
}

// loadWarnings records what the load itself fell short of as warnings located at
// their file, printed unless quiet or the load summary already did.
func (r *reporter) loadWarnings(diags []repl.Diagnostic, printed bool) {
	r.diags(diags)
	if r.machine || printed {
		return
	}
	for _, d := range diags {
		fmt.Fprintf(r.err, "warning: %s: %s\n", d.File, d.Message)
	}
}

// clean reports whether the run has found nothing wrong with the model so far.
func (r *reporter) clean() bool {
	return r.findings == 0 && len(r.report.Errors) == 0
}

// diags records what analysis found. In JSON it is reported as data; the lines
// the load already produced carry it in the printed form.
func (r *reporter) diags(diags []repl.Diagnostic) {
	for _, d := range diags {
		r.report.Diagnostics = append(r.report.Diagnostics, diagnostic{
			Severity: d.Severity,
			Message:  d.Message,
			File:     d.File,
			Line:     d.Line,
			Column:   d.Column,
			Pass:     d.Pass,
			Code:     d.Code,
			Fixes:    fixesOf(d.Fixes),

			utf16Column: d.UTF16Column,
		})
	}
}

func fixesOf(fixes []repl.Fix) []fix {
	if len(fixes) == 0 {
		return nil
	}
	out := make([]fix, 0, len(fixes))
	for _, f := range fixes {
		converted := fix{Title: f.Title, Preferred: f.Preferred, Edits: []edit{}}
		for _, e := range f.Edits {
			converted.Edits = append(converted.Edits, edit{
				Line: e.Line, Column: e.Column, EndLine: e.EndLine, EndColumn: e.EndColumn, NewText: e.NewText,
				utf16Column: e.UTF16Column, utf16EndColumn: e.UTF16EndColumn,
			})
		}
		out = append(out, converted)
	}
	return out
}

// suppress records how many findings the baseline kept out of the report, and
// says so in the printed form.
func (r *reporter) suppress(count int, path string) {
	r.suppressed = count
	r.report.Suppressed = count
	if count > 0 && !r.machine {
		fmt.Fprintf(r.out, "%d known finding(s) suppressed by %s\n", count, path)
	}
}

// verdict records one decided check and, when printing, reports it: a verdict
// the model decided on stdout, and one that was never decided on stderr, where
// the other failures to run go.
func (r *reporter) verdict(v repl.Verdict) {
	r.verdicts = append(r.verdicts, v)
	r.statusVerdicts = append(r.statusVerdicts, v)
	r.reportVerdict(v)
}

func (r *reporter) selfCheck(verdicts []repl.Verdict) {
	for _, v := range verdicts {
		r.verdicts = append(r.verdicts, v)
		if v.Subject == "Self-model check" || selfCheckEvaluationError(v) {
			r.statusVerdicts = append(r.statusVerdicts, v)
		}
		r.reportVerdict(v)
	}
}

func selfCheckEvaluationError(v repl.Verdict) bool {
	if v.Status != repl.VerdictUnresolved {
		return false
	}
	for _, line := range v.Lines {
		if strings.Contains(line, "error: could not be evaluated:") {
			return true
		}
	}
	return false
}

func (r *reporter) reportVerdict(v repl.Verdict) {
	if r.machine {
		// The lines are reported with the check itself, not twice.
		return
	}
	if v.Status == repl.VerdictUnresolved {
		r.problem(asCommandProblem(v.Lines))
		return
	}
	r.info(v.Lines)
}

// finish reports the run's outcome and returns its exit status.
func (r *reporter) finish() int {
	// A warning the run reported, of the model or of a check, ends it under
	// -warnings-as-errors as an error would when nothing else has.
	if r.warningsAsErrors && len(r.report.Errors) == 0 && r.hasWarnings() {
		r.failed("a warning was reported, which -warnings-as-errors judges an error")
	}
	status, exit := r.status()
	if !r.machine {
		return exit
	}
	r.report.Status = status.String()
	r.report.Exit = exit
	for _, v := range r.verdicts {
		r.report.Checks = append(r.report.Checks, checkResult{
			Subject:       v.Subject,
			Status:        v.Status.String(),
			Values:        namedValues(v.Values),
			Lines:         v.Lines,
			Outcome:       v.Outcome,
			ResultView:    v.ResultView,
			Verifications: verificationVerdicts(v.Verifications),
			Evaluations:   caseEvaluations(v.Evaluations),
			Rows:          checkRows(v.Rows),
			Table:         checkTableOf(v.Table),
			Outcomes:      checkOutcomes(v.Outcomes),
			Exploration:   checkExplorationOf(v.Exploration),
			Plan:          checkPlanOf(v.Plan),
			Results:       checkResultsOf(v.Plan),
		})
	}
	var out []byte
	var err error
	switch r.format {
	case formatSARIF:
		out, err = sarif.Marshal(r.sarifReport())
	case formatJUnit:
		out, err = junit.Marshal(r.junitReport())
	default:
		out, err = json.MarshalIndent(r.report, "", "  ")
		out = append(out, '\n')
	}
	if err != nil {
		// Unreachable: every field of the report marshals.
		fmt.Fprintln(r.err, commandPrefix+err.Error())
		return exitUnevaluable
	}
	if r.output != "" {
		// #nosec G306 -- a report is not a secret; the service it is written for reads it.
		if err := os.WriteFile(r.output, out, 0o644); err != nil {
			fmt.Fprintln(r.err, commandPrefix+err.Error())
			return exitUnevaluable
		}
		return exit
	}
	if _, err := r.out.Write(out); err != nil {
		fmt.Fprintln(r.err, commandPrefix+err.Error())
		return exitUnevaluable
	}
	return exit
}

// status is the outcome of the whole run: a check that could not be made leaves
// it unresolved, and otherwise the worst verdict decided stands.
// hasWarnings reports whether a finding of severity warning was recorded.
func (r *reporter) hasWarnings() bool {
	for _, d := range r.report.Diagnostics {
		if d.Severity == "warning" {
			return true
		}
	}
	return false
}

func (r *reporter) status() (repl.VerdictStatus, int) {
	worst := repl.WorstStatus(r.statusVerdicts)
	if !r.clean() {
		worst = repl.VerdictUnresolved
	}
	switch worst {
	case repl.VerdictFails:
		return worst, exitFailed
	case repl.VerdictUnresolved:
		return worst, exitUnevaluable
	default:
		return worst, exitHolds
	}
}

func writeLines(w io.Writer, lines []string) {
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}

// verificationVerdicts reports the body verdicts of a check as JSON data.
func verificationVerdicts(verdicts []repl.VerificationVerdict) []verificationVerdict {
	if len(verdicts) == 0 {
		return nil
	}
	out := make([]verificationVerdict, 0, len(verdicts))
	for _, v := range verdicts {
		out = append(out, verificationVerdict{Case: v.Case, Kind: v.Kind, Detail: v.Detail, Subcase: v.Subcase, Object: v.Object})
	}
	return out
}

// scopeOf spells the reasons a claim was observed short of quiescence.
func scopeOf(reasons []runtime.ObservationReason) []string {
	var scope []string
	for _, reason := range reasons {
		scope = append(scope, string(reason))
	}
	return scope
}
