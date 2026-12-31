//go:build !sysml_re && !sysml_novalidateall

package repl

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// ValidateModel validates, as ValidateObject does, each usage a namespace declares
// that an assertion is about, or of those the one name is or declares.
func (s *Session) ValidateModel(name string) []Verdict {
	defer s.enter()()
	return s.validateModel(name)
}

// validateModel is ValidateModel with the session already held.
func (s *Session) validateModel(name string) []Verdict {
	verdicts := s.validateModelVerdicts(name)
	if len(verdicts) > 0 {
		verdicts[0] = s.withTrace(verdicts[0])
	}
	return verdicts
}

func (s *Session) validateModelVerdicts(name string) []Verdict {
	docScopes := s.docScopes()
	if len(docScopes) == 0 {
		return []Verdict{unresolvedVerdict(name, "no declarations loaded")}
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return []Verdict{unresolvedVerdict(name, err.Error())}
	}
	var usages []*symbols.Symbol
	collect := func(sym *symbols.Symbol) {
		if ctx.DeclaredObjectUsage(sym) {
			usages = append(usages, sym)
		}
	}
	if name == "" {
		for _, scope := range docScopes {
			scope.WalkDeclarations(collect)
		}
	} else {
		sym, _, lerr := s.lookupSymbol(name)
		if lerr != nil {
			return []Verdict{unresolvedVerdict(name, lerr.Error())}
		}
		if root, _ := ctx.ModelRootNamed(sym); ctx.DeclaredObjectUsage(root) {
			usages = append(usages, root)
		} else if sym.Scope != nil {
			sym.Scope.WalkDeclarations(collect)
		}
	}
	var verdicts []Verdict
	for _, usage := range usages {
		verdicts = append(verdicts, s.usageVerdicts(ctx, usage)...)
	}
	if len(verdicts) > 0 {
		return verdicts
	}
	if name != "" {
		return []Verdict{unresolvedVerdict(name, fmt.Sprintf("%s states no assertion about a declared usage", name))}
	}
	return []Verdict{{Subject: "model assertions", Lines: []string{"✓ The model states no assertion about a declared usage"}}}
}

// usageVerdicts validates the object held under a declared usage, made first when
// none is: nothing for a usage no assertion is about.
func (s *Session) usageVerdicts(ctx *runtime.Context, usage *symbols.Symbol) []Verdict {
	fqn := heldName(usage, ctx.QualifiedName(usage))
	label := s.declaredName(fqn)
	inst, made := s.instances[fqn], (*runtime.Instance)(nil)
	if inst == nil || !usage.Named() {
		// What the usage binds, or the several objects it holds, are the objects it
		// is about: one made in their place would be validated instead of them.
		objs, open, bound, err := ctx.BoundObjects(usage)
		switch {
		case err != nil:
			return []Verdict{unresolvedVerdict(label, err.Error())}
		case bound:
			var verdicts []Verdict
			for _, obj := range objs {
				if of, unasserted := s.instanceVerdicts(label, obj, label, nil); !unasserted {
					verdicts = append(verdicts, of...)
				}
			}
			if open != "" {
				verdicts = append(verdicts, unresolvedVerdict(label, fmt.Sprintf("%s denotes %s: what the model leaves open was not validated", label, open)))
			}
			return verdicts
		}
	}
	switch {
	case !usage.Named():
		// No name holds an unnamed usage's object, so the validation asks the runtime for it.
		var err error
		if made, err = ctx.SubjectObject(usage); err != nil {
			return []Verdict{unresolvedVerdict(label, fmt.Sprintf("instantiation of %s failed: %v", label, err))}
		}
		inst = made
	case inst == nil:
		var err error
		if made, err = s.materializeUsage(&NotInstantiatedError{Name: label, sym: usage, fqn: fqn}); err != nil {
			return []Verdict{unresolvedVerdict(label, err.Error())}
		}
		inst = made
	}
	// An object nothing is asserted about has nothing to validate, which is no
	// finding about the model.
	verdicts, unasserted := s.instanceVerdicts(label, inst, label, made)
	if unasserted {
		return nil
	}
	return verdicts
}

func validateAllLinked() bool { return true }

func (s *Session) doValidateAll(args []string) ([]string, bool, error) {
	var name string
	if len(args) > 0 {
		name = args[0]
	}
	var out []string
	for _, v := range s.validateModel(name) {
		out = append(out, v.Lines...)
	}
	return out, false, nil
}
