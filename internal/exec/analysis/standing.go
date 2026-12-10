package analysis

import (
	"fmt"
	"strings"
)

// Standing is the line a report prints after a verdict: the claim, the strength it earned,
// and what earned it — `holds (observed: 1 run under reverse)`, `not covered (<reason>)`.
func (r Result) Standing() string {
	if !r.Covered() {
		var parts []string
		if r.Reason != "" {
			parts = append(parts, r.Reason)
		}
		for _, b := range r.Bounds {
			if b.Reached {
				parts = append(parts, b.String())
			}
		}
		if len(parts) == 0 {
			return NotCovered.String()
		}
		return fmt.Sprintf("%s (%s)", NotCovered, strings.Join(parts, "; "))
	}
	strength := r.Strength.String()
	if r.Claim.Universal() && r.Strength >= Bounded && r.Question.Free != FreeNothing {
		strength += " over " + over(r.Question.Free)
	}
	evidence := r.evidence()
	if r.Reason != "" && r.Strength == Observed {
		evidence += "; " + r.Reason
	}
	for _, scope := range r.Scope {
		evidence += "; " + string(scope)
	}
	return fmt.Sprintf("%s (%s: %s)", r.ClaimText(), strength, evidence)
}

// NoPropertyClaim is what a holds claim about a behavior covers when the question
// named no condition and the behavior asserts none: that no run deadlocks or fails.
const NoPropertyClaim = "no deadlock or failure"

// ClaimText spells the claim as a report prints it: NoPropertyClaim for a holds
// claim over no condition, the claim's own name otherwise.
func (r Result) ClaimText() string {
	if ask := r.Question.Holds; r.Claim == ClaimHolds && r.Question.Kind == Holds && len(r.Asserted) == 0 &&
		ask != nil && ask.Behavior != nil && len(ask.Conditions) == 0 &&
		(r.Question.Check == nil || len(r.Question.Check.Properties) == 0) {
		return NoPropertyClaim
	}
	return r.Claim.String()
}

// evidence is what earned the strength: the executions made, the witness, and every bound reached.
func (r Result) evidence() string {
	var parts []string
	switch r.Question.Kind {
	case Evaluate:
		parts = append(parts, "1 run under "+r.Question.Schedule.String())
	case Outcomes:
		if x := r.Exploration(); x != nil {
			evidence := fmt.Sprintf("%s, inputs as written", plural(x.Runs, "linearization"))
			if failed := x.FailedLinearizations(); failed > 0 {
				evidence = fmt.Sprintf("%s, %d failing, inputs as written", plural(x.Runs, "linearization"), failed)
			}
			parts = append(parts, evidence)
		}
	case Sweep:
		parts = append(parts, plural(len(r.Values), "row"))
	case Satisfiable:
		parts = append(parts, fmt.Sprintf("%s by %s", plural(len(r.Values), "query"), r.Engine))
	}
	if c := r.Check(); c != nil {
		parts = append(parts, fmt.Sprintf("%s, %s searched", plural(c.Report.States, "state"), plural(c.Report.Moves, "move")))
	}
	if w := r.Witness; w != nil && (len(w.Choices) > 0 || len(w.Draws) > 0 || len(w.Inputs) > 0) {
		parts = append(parts, "witness of "+witnessSize(w)+" replayed")
	}
	if len(r.Inputs) > 0 {
		parts = append(parts, r.inputsEvidence())
	}
	if len(r.Assumptions) > 0 {
		parts = append(parts, "assumed "+strings.Join(r.Assumptions, ", "))
	}
	if len(r.Asserted) > 0 {
		parts = append(parts, "checking "+strings.Join(r.Asserted, ", "))
	}
	for _, b := range r.Bounds {
		if b.Reached {
			parts = append(parts, b.String())
		}
	}
	if len(parts) == 0 {
		parts = append(parts, "by "+r.Engine)
	}
	return strings.Join(parts, ", ")
}

// witnessSize counts what a witness fixes: `2 inputs, 1 draw and 1 choice`, `1 choice`.
func witnessSize(w *Witness) string {
	var parts []string
	if len(w.Inputs) > 0 {
		parts = append(parts, plural(len(w.Inputs), "input"))
	}
	if len(w.Draws) > 0 {
		parts = append(parts, plural(len(w.Draws), "draw"))
	}
	if len(w.Choices) > 0 {
		parts = append(parts, plural(len(w.Choices), "choice"))
	}
	if len(parts) > 1 {
		parts = append(parts[:len(parts)-2], parts[len(parts)-2]+" and "+parts[len(parts)-1])
	}
	return strings.Join(parts, ", ")
}

// inputsEvidence spells what the result says of the initial state's inputs: the
// free ones with their domains, the values a witness chose from them, or that
// every one was taken as written.
func (r Result) inputsEvidence() string {
	var free []string
	chosen := false
	for _, in := range r.Inputs {
		if in.Free {
			free = append(free, in.String())
			chosen = chosen || in.Value != ""
		}
	}
	switch {
	case len(free) == 0:
		return "inputs as written"
	case chosen:
		return "inputs chosen from their domains: " + strings.Join(free, ", ")
	}
	return "inputs free in their domains: " + strings.Join(free, ", ")
}

// Standing is the plan's result's standing, followed by the plan when it consulted more than
// one engine or was made under all: `; all: run holds (observed), solve refused (…)`.
func (p Plan) Standing() string {
	standing := p.Result.Standing()
	if len(p.Steps) == 0 || (p.Selection.Mode != SelectAll && len(p.Steps) == 1) {
		return standing
	}
	parts := make([]string, len(p.Steps))
	for i, step := range p.Steps {
		parts[i] = step.Standing()
	}
	return fmt.Sprintf("%s; %s: %s", standing, p.Selection, strings.Join(parts, ", "))
}

// Standing is one step as the plan's standing lists it: what the engine answered, refused
// with, faulted on, or was cancelled at.
func (s Step) Standing() string {
	switch {
	case s.Refusal != nil:
		return fmt.Sprintf("%s refused (%s)", s.Engine, s.Refusal)
	case s.Cancelled:
		if len(s.Bounds) == 0 {
			return s.Engine + " cancelled"
		}
		return fmt.Sprintf("%s cancelled at %s", s.Engine, s.Bounds)
	case s.Err != nil:
		return fmt.Sprintf("%s failed (%s)", s.Engine, s.Err)
	case s.Result == nil:
		return s.Engine
	case !s.Result.Covered():
		return fmt.Sprintf("%s %s", s.Engine, s.Result.Standing())
	}
	return fmt.Sprintf("%s %s (%s)", s.Engine, s.Result.ClaimText(), s.Result.Strength)
}

// over spells what a universal claim ranges over.
func over(free Freedom) string {
	var parts []string
	if free.Has(FreeSchedule) {
		parts = append(parts, "schedules")
	}
	if free.Has(FreeInputs) {
		parts = append(parts, "inputs")
	}
	return strings.Join(parts, " and ")
}

// plural counts a noun: `1 run`, `6 runs`, `2 queries`.
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	if strings.HasSuffix(noun, "y") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(noun, "y"))
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
