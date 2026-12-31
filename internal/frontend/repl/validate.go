package repl

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ValidateObject checks every assertion about an object (a name, #<id> or a path) and the
// objects it holds, then sums up. A usage no object is held under is instantiated first.
func (s *Session) ValidateObject(ref string) []Verdict {
	defer s.enter()()
	return s.validateObject(ref)
}

// validateObject is ValidateObject for a caller already holding the session.
func (s *Session) validateObject(ref string) []Verdict {
	verdicts := s.validateVerdicts(ref)
	if len(verdicts) > 0 {
		verdicts[0] = s.withTrace(verdicts[0])
	}
	return verdicts
}

func (s *Session) validateVerdicts(ref string) []Verdict {
	if ref == "" {
		return []Verdict{unresolvedVerdict(ref, "usage: %validate <object>")}
	}
	inst, label, err := s.resolveObject(ref)
	var made *runtime.Instance
	var none *NotInstantiatedError
	if errors.As(err, &none) {
		// A declared usage names the object it is about, so one is made as %satisfy makes its subject.
		if made, err = s.materializeUsage(none); made != nil {
			inst, label, err = s.resolveObject(ref)
		}
	}
	if err != nil {
		return []Verdict{unresolvedVerdict(ref, err.Error())}
	}
	verdicts, _ := s.instanceVerdicts(ref, inst, label, made)
	return verdicts
}

// instanceVerdicts validates inst (made, when the validation created it) as a whole;
// unasserted when every object was reached and nothing is asserted about any.
func (s *Session) instanceVerdicts(ref string, inst *runtime.Instance, label string, made *runtime.Instance) (verdicts []Verdict, unasserted bool) {
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return []Verdict{unresolvedVerdict(ref, err.Error())}, false
	}
	// One question to the engines: the object as a whole, whose standing the
	// summary verdict carries.
	report, plan, err := evaluate(s.dispatched(), label, ctx, func(ctx *runtime.Context) (runtime.ValidationReport, error) {
		return ctx.ValidateObject(inst, s.docScopes())
	}, analysis.ValidationAnswer)
	if err != nil {
		return []Verdict{unresolvedVerdict(ref, err.Error())}, false
	}
	verdicts = make([]Verdict, 0, len(report.Verdicts)+1)
	for _, v := range report.Verdicts {
		verdicts = append(verdicts, s.withVerifications(objectVerdict(v, label), ctx, v.Requirement, v.Subject))
	}
	summary := validationSummary(report, label)
	if made != nil {
		summary.Lines = append(summary.Lines, startFailureLines(ctx, made, "  ")...)
	}
	return append(verdicts, standing(summary, plan)), len(report.Verdicts) == 0 && report.Complete()
}

// materializeUsage holds the object of the usage a reference found none under: the one the
// usage already denotes, else one made as %instantiate does. A definition or data value names no one object: the refusal stands.
func (s *Session) materializeUsage(refused *NotInstantiatedError) (*runtime.Instance, error) {
	sym := refused.sym
	if sym == nil {
		return nil, refused
	}
	if _, isUsage := sym.Decl.(*ast.Usage); !isUsage || runtime.RequireObject(sym) != nil {
		return nil, refused
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return nil, err
	}
	inst, err := ctx.SubjectObject(sym)
	if err != nil {
		return nil, fmt.Errorf("instantiation of %s failed: %w", refused.Name, err)
	}
	s.instances[refused.fqn] = inst
	s.lost = instanceLoss{}
	return inst, nil
}

// objectVerdict renders one assertion's verdict about one object, named by the
// path it was reached along from the validated object.
func objectVerdict(v runtime.ObjectVerdict, label string) Verdict {
	owner := objectPath(label, v.Path)
	subject := v.Text + " on " + owner
	condition := "Required condition"
	switch v.Kind {
	case runtime.AssertionConstraint:
		condition = "Assertion"
	case runtime.AssertionBinding:
		condition = "Binding"
	}
	switch v.Status {
	case runtime.ValidationHolds:
		return Verdict{Subject: subject, Status: VerdictHolds, Lines: []string{
			fmt.Sprintf("✓ %s holds%s", v.Text, onInstance(v.Subject, owner)),
		}}
	case runtime.ValidationViolated:
		return Verdict{Subject: subject, Status: VerdictFails, Lines: []string{
			fmt.Sprintf("✗ %s fails%s", v.Text, onInstance(v.Subject, owner)),
			"  " + verdictDetail(condition, v.Err),
		}}
	default:
		return unevaluableVerdict(subject, v.Text, v.Err, v.Subject, owner)
	}
}

// validationSummary is the verdict about the object as a whole: valid only when
// every assertion holds and every nested object was reached.
func validationSummary(report runtime.ValidationReport, label string) Verdict {
	total := len(report.Verdicts)
	fails, undecided := report.Count(runtime.ValidationViolated), report.Count(runtime.ValidationUndecided)
	assertions := fmt.Sprintf("%d %s", total, plural(total, "assertion", "assertions"))
	incomplete := !report.Complete()
	var lines []string
	status := VerdictHolds
	switch {
	case total == 0:
		lines = append(lines, fmt.Sprintf("? %s states no assertion to validate", label))
		status = VerdictUnresolved
	case fails > 0:
		line := fmt.Sprintf("✗ %s is not valid: %d of %s %s", label, fails, assertions, plural(fails, "fails", "fail"))
		if undecided > 0 {
			line += fmt.Sprintf(", %d undecided", undecided)
		}
		lines = append(lines, line)
		status = VerdictFails
	case undecided > 0:
		lines = append(lines, fmt.Sprintf("? %s is not shown valid: %d of %s undecided", label, undecided, assertions))
		status = VerdictUnresolved
	case incomplete:
		lines = append(lines, fmt.Sprintf("? %s is not shown valid: %s %s, but not every object it holds was reached", label, assertions, plural(total, "holds", "hold")))
		status = VerdictUnresolved
	default:
		lines = append(lines, fmt.Sprintf("✓ %s is valid: %s %s %s", label, plural(total, "its", "all"), assertions, plural(total, "holds", "hold")))
	}
	if report.Bounded {
		lines = append(lines, "  Objects nested beyond the depth the validation descends were not validated")
	}
	for _, err := range report.Unread {
		lines = append(lines, fmt.Sprintf("  Not validated: %v", err))
	}
	return Verdict{Subject: label, Status: status, Lines: lines}
}
