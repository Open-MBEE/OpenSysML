package selfcheck_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/selfcheck"
)

const rules = `package Acme {
	package Rules {
		constraint def partDefsAreNeverValid { in d : SysML::PartDefinition; false }
		constraint def untyped { true }
		constraint def offMetamodel { in d : M::Wheel; true }
	}
	package Empty { part def NoRule; }
	package Bundled { constraint def partDefsAreValid { in d : SysML::PartDefinition; true } }
}
`

// input is the Input over a workspace of the model text and the rules, checked
// with the named rule packages after the constraints of the package bundled names.
func input(t *testing.T, modelText, bundled string, rulePackages ...string) selfcheck.Input {
	t.Helper()
	ws := model.NewWorkspace()
	ws.Open("model.sysml", []byte(modelText), 1)
	ws.Open("rules.sysml", []byte(rules), 1)
	var in selfcheck.Input
	err := ws.Read(func(r *model.Reading) error {
		idx := r.Index()
		resolver := resolve.New(idx)
		sem := passes.NewTypedModel(resolver)
		sem.SetSourceText(r.SourceText())
		groups, err := selfcheck.ResolvePackages(idx, rulePackages)
		if err != nil {
			return err
		}
		in = selfcheck.Input{Index: idx, Model: sem, Sources: selfcheck.Sources(r.Documents()), Package: bundled,
			IncludeWorkspacePackages: true, RulePackages: groups,
			Runtime: func() (*runtime.Context, error) {
				m := runtime.NewModel(sem, resolver)
				m.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, m.Resolver()))
				return runtime.NewContext(m, 100000), nil
			}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return in
}

const wheels = "package M { part def Wheel; part def Axle; part w : Wheel; }\n"

func lines(findings []selfcheck.Finding) string {
	out := make([]string, len(findings))
	for i, f := range findings {
		out[i] = f.Line()
	}
	return strings.Join(out, "\n")
}

// A rule constraint is applied to every element of its metaclass, a failure
// located at the element; one without a metaclass-typed input warns and is skipped.
func TestRunAppliesARulePackage(t *testing.T) {
	report := selfcheck.Run(input(t, wheels, "Acme::Bundled", "Acme::Rules"))
	want := strings.Join([]string{
		"rules.sysml:4:3: warning: Acme::Rules::untyped is skipped: it has no typed in parameter",
		"rules.sysml:5:3: warning: Acme::Rules::offMetamodel is skipped: its first in parameter is not typed by a SysML or KerML metaclass",
		"model.sysml:1:13: error[self-check-rule]: Acme::Rules::partDefsAreNeverValid fails for M::Wheel",
		"model.sysml:1:29: error[self-check-rule]: Acme::Rules::partDefsAreNeverValid fails for M::Axle",
		"rules.sysml:7:18: error[self-check-rule]: Acme::Rules::partDefsAreNeverValid fails for Acme::Empty::NoRule",
	}, "\n")
	if got := lines(report.Findings); got != want {
		t.Errorf("findings:\n%s\nwant:\n%s", got, want)
	}
	c := report.Counts
	if c.Checks != 6 || c.Violations != 3 || c.Unevaluated != 0 || c.EvaluationErrors != 0 ||
		c.Applications["Acme::Rules::partDefsAreNeverValid"] != 3 || c.Applications["Acme::Bundled::partDefsAreValid"] != 3 {
		t.Errorf("counts %+v, want both constraints applied to the three part definitions, the rule failing each", c)
	}
	if c.Elements < 3 {
		t.Errorf("counted %d elements, want at least the model's three", c.Elements)
	}
	for _, f := range report.Findings {
		if f.Status == selfcheck.Fails && (f.Constraint == "" || f.Element == "" || f.Subject != f.Constraint+" for "+f.Element) {
			t.Errorf("a failure names its constraint and element, got %+v", f)
		}
	}
}

// A rule package with no applicable constraint definition warns by name.
func TestRunWarnsOfARulePackageWithoutConstraints(t *testing.T) {
	report := selfcheck.Run(input(t, wheels, "Acme::Bundled", "Acme::Empty"))
	const want = "warning: self-check package Acme::Empty has no applicable constraint definitions"
	if !strings.Contains(lines(report.Findings), want) {
		t.Errorf("findings:\n%s\nwant one reading %q", lines(report.Findings), want)
	}
}

// A validation package that cannot be collected, and a runtime that cannot be
// made, are each one evaluation error, and no constraint is applied.
func TestRunReportsWhatItCouldNotEvaluate(t *testing.T) {
	t.Run("no validation package", func(t *testing.T) {
		in := input(t, wheels, "NoSuchValidation", "Acme::Rules")
		in.Runtime = func() (*runtime.Context, error) {
			t.Error("the runtime was asked for though nothing can be evaluated")
			return nil, errors.New("unused")
		}
		report := selfcheck.Run(in)
		if c := report.Counts; c.EvaluationErrors != 1 || c.Checks != 0 {
			t.Errorf("counts %+v, want one evaluation error and no check", c)
		}
		const want = "error: could not be evaluated: validation package NoSuchValidation was not found"
		if got := report.Findings[0].Line(); got != want {
			t.Errorf("first finding %q, want %q", got, want)
		}
	})
	t.Run("no runtime", func(t *testing.T) {
		in := input(t, wheels, "Acme::Bundled")
		in.Runtime = func() (*runtime.Context, error) { return nil, errors.New("no runtime here") }
		report := selfcheck.Run(in)
		if c := report.Counts; c.EvaluationErrors != 1 || c.Checks != 0 || c.Violations != 0 {
			t.Errorf("counts %+v, want one evaluation error and no check", c)
		}
		last := report.Findings[len(report.Findings)-1]
		if last.Status != selfcheck.Error || !strings.Contains(last.Line(), "no runtime here") {
			t.Errorf("last finding %+v, want the runtime's error", last)
		}
	})
}

func TestRunWithoutAModel(t *testing.T) {
	report := selfcheck.Run(selfcheck.Input{Package: "SysMLValidation"})
	if len(report.Findings) != 0 || report.Counts.Elements != 0 || report.Counts.Applications == nil {
		t.Errorf("Run over no index = %+v, want an empty report with its tally made", report)
	}
}

// Names resolve once each in argument order, a quoted spelling being the name
// it reads as; a name that is no package is reported as ErrPackageNotFound.
func TestResolvePackages(t *testing.T) {
	in := input(t, wheels, "Acme::Bundled")
	groups, err := selfcheck.ResolvePackages(in.Index, []string{"Acme::Rules", "M", "Acme::'Rules'"})
	if err != nil || len(groups) != 2 {
		t.Fatalf("ResolvePackages = %d groups, %v; want Acme::Rules and M once each", len(groups), err)
	}
	for _, tc := range []struct {
		name string
		pkgs []string
		want string
	}{
		{"absent", []string{"M", "Nowhere", "Acme::Gone"}, "-self-check-package Nowhere, Acme::Gone names no package"},
		{"not a package", []string{"M::Wheel"}, "M::Wheel"},
		{"unreadable", []string{"M::"}, "M::"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			groups, err := selfcheck.ResolvePackages(in.Index, tc.pkgs)
			if !errors.Is(err, selfcheck.ErrPackageNotFound) || !strings.Contains(err.Error(), tc.want) || groups != nil {
				t.Fatalf("ResolvePackages = %v, %v; want ErrPackageNotFound holding %q", groups, err, tc.want)
			}
		})
	}
	if _, err := selfcheck.ResolvePackages(nil, []string{"M"}); !errors.Is(err, selfcheck.ErrPackageNotFound) {
		t.Errorf("ResolvePackages over no index = %v, want ErrPackageNotFound", err)
	}
	if groups, err := selfcheck.ResolvePackages(nil, nil); err != nil || groups != nil {
		t.Errorf("ResolvePackages of no names = %v, %v; want nothing", groups, err)
	}
}

func TestFindingLine(t *testing.T) {
	boom := errors.New("boom")
	for _, tc := range []struct {
		f    selfcheck.Finding
		want string
	}{
		{selfcheck.Finding{Status: selfcheck.Fails, Location: "m.sysml:1:2", Constraint: "V::c", Element: "M::e"}, "m.sysml:1:2: error[self-check-rule]: V::c fails for M::e"},
		{selfcheck.Finding{Status: selfcheck.Unevaluated, Location: "m.sysml:1:2", Subject: "V::c for M::e"}, "? m.sysml:1:2: V::c for M::e could not be evaluated"},
		{selfcheck.Finding{Status: selfcheck.Error, Location: "m.sysml:1:2", Err: boom}, "m.sysml:1:2: error: could not be evaluated: boom"},
		{selfcheck.Finding{Status: selfcheck.Error, Err: boom}, "error: could not be evaluated: boom"},
		{selfcheck.Finding{Status: selfcheck.Warning, Location: "m.sysml:1:2", Message: "skipped"}, "m.sysml:1:2: warning: skipped"},
		{selfcheck.Finding{Status: selfcheck.Warning, Message: "skipped"}, "warning: skipped"},
	} {
		if got := tc.f.Line(); got != tc.want {
			t.Errorf("Line() = %q, want %q", got, tc.want)
		}
	}
}

func TestStatusAndSummarySpellings(t *testing.T) {
	for status, want := range map[selfcheck.Status]string{
		selfcheck.Fails: "fails", selfcheck.Unevaluated: "unevaluated", selfcheck.Error: "error", selfcheck.Warning: "warning",
	} {
		if got := status.String(); got != want {
			t.Errorf("Status(%d) = %q, want %q", status, got, want)
		}
	}
	c := selfcheck.Counts{Elements: 7, Checks: 5, Violations: 2, Unevaluated: 1, EvaluationErrors: 3}
	if got, want := c.Summary(), "Self-model check: 7 elements, 5 checks, 2 violations, 1 unevaluated"; got != want {
		t.Errorf("Summary() = %q, want %q", got, want)
	}
}
