package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ClassifierBehaviorKind is how a type binds a behavior to its objects.
type ClassifierBehaviorKind int

const (
	// ExhibitedState is a state machine the type exhibits: `exhibit state m { … }`,
	// `exhibit state m : M;`, `exhibit m;` (SysML v2 §7.16.6, Part::exhibitedStates).
	ExhibitedState ClassifierBehaviorKind = iota
	// PerformedAction is an action the type performs: `perform action a { … }`,
	// `perform action a : A;`, `perform a;` (Part::performedActions).
	PerformedAction
)

// String names the kind in diagnostics.
func (k ClassifierBehaviorKind) String() string {
	switch k {
	case ExhibitedState:
		return "exhibited state machine"
	case PerformedAction:
		return "performed action"
	default:
		return "classifier behavior"
	}
}

// ClassifierBehavior is a behavior every object of a type runs because the type
// exhibits or performs it: the declaration that binds it, whether that
// declaration states a body of its own or names an element holding one, and the
// values it binds to the behavior's parameters.
type ClassifierBehavior struct {
	Kind ClassifierBehaviorKind
	// Name is the name the behavior answers to on the object, which is the
	// effective name of the declaration binding it.
	Name string
	// Decl is the `exhibit`/`perform` declaration itself.
	Decl *ast.Usage
	// StatesBody reports whether Decl states the behavior's body. A declaration
	// that states none names the element that holds one instead.
	StatesBody bool
	// NamesBehavior reports whether Decl names the element holding the body: the
	// reference form (`perform a;`, `exhibit m;`), a `references`/`::>` clause
	// or a typing. A declaration naming none is the body itself
	// (SysML v2 §8.3.16, eventOccurrence; §8.3.17, performedAction/exhibitedState).
	NamesBehavior bool
	// Arguments are the values the declaration binds to the behavior's
	// parameters (`exhibit m { in controller = vehicleController; }`), in
	// declaration order.
	Arguments []Attribute
}

// ClassifierBehaviorOf reports the behavior a type's member binds to every
// object of that type, and false for a member that binds none: a state or action
// a type merely owns is not one its objects run.
func ClassifierBehaviorOf(member ast.Node) (ClassifierBehavior, bool) {
	usage, ok := unwrapMembership(member).(*ast.Usage)
	if !ok {
		return ClassifierBehavior{}, false
	}
	kind, ok := classifierBehaviorKind(usage)
	if !ok {
		return ClassifierBehavior{}, false
	}
	name, _ := ast.EffectiveName(usage)
	return ClassifierBehavior{
		Kind:          kind,
		Name:          name,
		Decl:          usage,
		StatesBody:    StatesBehaviorBody(usage.Members),
		NamesBehavior: namesBehavior(usage),
		Arguments:     behaviorArguments(usage.Members),
	}, true
}

// IsPerformedActionUsage reports whether usage binds a classifier-level
// performed action.
func IsPerformedActionUsage(usage *ast.Usage) bool {
	behavior, ok := ClassifierBehaviorOf(usage)
	return ok && behavior.Kind == PerformedAction
}

// ClassifierBehaviorsOf reports the behaviors the given members bind, in
// declaration order.
func ClassifierBehaviorsOf(members []ast.Node) []ClassifierBehavior {
	var out []ClassifierBehavior
	for _, member := range members {
		if behavior, ok := ClassifierBehaviorOf(member); ok {
			out = append(out, behavior)
		}
	}
	return out
}

// StartableBehaviorOf reports the behavior a type's member holds for its objects
// to start: one the type exhibits or performs, or an action or state usage it
// merely declares (`action beh : Beh;`), which an object runs once a
// `perform obj.beh.start` starts it and not before.
func StartableBehaviorOf(member ast.Node) (ClassifierBehavior, bool) {
	if behavior, ok := ClassifierBehaviorOf(member); ok {
		return behavior, true
	}
	usage, ok := unwrapMembership(member).(*ast.Usage)
	if !ok || usage.Direction != ast.DirNone || usage.IsResult || usage.IsBodyParameter ||
		usage.IsTerminate || usage.IsAccept || usage.IsStateAction() {
		return ClassifierBehavior{}, false
	}
	var kind ClassifierBehaviorKind
	switch usage.Kind {
	case ast.UsageAction:
		kind = PerformedAction
	case ast.UsageState:
		kind = ExhibitedState
	default:
		return ClassifierBehavior{}, false
	}
	name, _ := ast.EffectiveName(usage)
	return ClassifierBehavior{
		Kind:          kind,
		Name:          name,
		Decl:          usage,
		StatesBody:    StatesBehaviorBody(usage.Members),
		NamesBehavior: namesBehavior(usage),
		Arguments:     behaviorArguments(usage.Members),
	}, true
}

// DeclaresUnstartedBehavior reports whether sym declares an action or state its owner's objects
// run only when asked to, valued by no expression and no reference.
func DeclaresUnstartedBehavior(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok || usage.Value != nil || usage.IsReference {
		return false
	}
	_, startable := StartableBehaviorOf(usage)
	_, started := ClassifierBehaviorOf(usage)
	return startable && !started
}

// StatesValue reports whether sym declares a usage that states a value, bound or initial.
func StatesValue(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.Value != nil
}

// classifierBehaviorKind reports which behavior an `exhibit` or `perform`
// declaration binds, by the keyword it was written with.
func classifierBehaviorKind(usage *ast.Usage) (ClassifierBehaviorKind, bool) {
	switch {
	case usage.Kind == ast.UsageState && (usage.Keyword == "exhibit" || usage.Keyword == "exhibit state"):
		return ExhibitedState, true
	case usage.IsPerformedAction():
		return PerformedAction, true
	default:
		return 0, false
	}
}

// namesBehavior reports whether the declaration names the element holding its
// behavior's body rather than being that body itself: the reference form
// (`perform a;`, `exhibit m;`), a `references`/`::>` clause, or a typing.
func namesBehavior(usage *ast.Usage) bool {
	if usage.Keyword == "perform" || usage.Keyword == "exhibit" {
		return true
	}
	for _, rel := range usage.Relationships {
		if rel.Kind == ast.RelTyping || rel.Kind.ReferenceSubsets() {
			return true
		}
	}
	return false
}

// BehaviorMembers are the members of a behavior declaration, and an error for a
// node that declares no behavior.
func BehaviorMembers(decl ast.Node) ([]ast.Node, error) {
	return machineMembers(decl)
}

// StatesBehaviorBody reports whether members state a behavior body rather than
// only annotating the declaration or binding the behavior's parameters
// (`exhibit m { in x = y; }`, `exhibit m : M { doc /* … */ }`).
func StatesBehaviorBody(members []ast.Node) bool {
	for _, member := range members {
		if statesBehaviorBodyMember(unwrapMembership(member)) {
			return true
		}
	}
	return false
}

// statesBehaviorBodyMember reports whether one member of an `exhibit`/`perform`
// declaration is body syntax: annotations describe the declaration and
// directional usages bind the behavior's parameters, so neither is.
func statesBehaviorBodyMember(member ast.Node) bool {
	switch member := member.(type) {
	case *ast.Comment, *ast.Documentation, *ast.TextualRepresentation:
		return false
	case *ast.Usage:
		if member.Direction != ast.DirNone || member.Kind == ast.UsageMetadata {
			return false
		}
		if member.Kind == ast.UsageAttribute {
			redefinitions, _ := ast.SplitRedefinitions(member.Relationships)
			return len(redefinitions) == 0
		}
		return true
	case *ast.Definition:
		return member.Kind != ast.DefMetadata
	default:
		return true
	}
}

// behaviorArguments are the values a binding member supplies to the behavior's
// parameters, keyed by the parameter name they bind.
func behaviorArguments(members []ast.Node) []Attribute {
	var args []Attribute
	for _, member := range members {
		usage, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || !isBehaviorArgument(usage) || usage.Value == nil {
			continue
		}
		name, _ := ast.EffectiveName(usage)
		if name == "" {
			continue
		}
		args = append(args, Attribute{Name: name, Direction: usage.Direction, IsResult: usage.IsResult, Type: TypeText(usage), value: usage.Value, Node: usage})
	}
	return args
}

// isBehaviorArgument reports whether a member of an `exhibit`/`perform`
// declaration supplies a value the behavior reads. An `out` member declares
// what it answers: no argument, though no body either.
func isBehaviorArgument(usage *ast.Usage) bool {
	return usage.Direction == ast.DirIn || usage.Direction == ast.DirInOut
}
