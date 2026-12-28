package runtime

import (
	"errors"
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

var (
	// errNoWayThrough marks a compound route with no statically enabled path.
	errNoWayThrough = errors.New("no way through")

	// ErrStepLimitExceeded is returned when the evaluation step counter exceeds maxSteps.
	ErrStepLimitExceeded = errors.New("evaluation step limit exceeded")

	// ErrInterrupted is returned when a run is stopped from outside, through the
	// flag Context.SetInterrupt installs, before it ended on its own.
	ErrInterrupted = errors.New("interrupted")
	// ErrStartInterrupted is the failure recorded on a behavior whose held
	// start was stopped midway by an interruption: the start is not taken
	// again, and the failure is the behavior's from then on rather than an
	// interruption of whichever run next asks for it.
	ErrStartInterrupted = errors.New("its start was interrupted and is not taken again")

	// ErrElementLimitExceeded is returned when the collection elements one run
	// materializes exceed maxElements. It is a bound on memory rather than on
	// work, so it is its own error and its own budget.
	ErrElementLimitExceeded = errors.New("collection element limit exceeded")

	// ErrIntegerSizeLimit is returned when an Integer result would need more
	// bits than the run's Integer size budget allows. Integers are unbounded;
	// the budget bounds the memory and time one result may take.
	ErrIntegerSizeLimit = semantics.ErrIntegerSizeLimit

	// ErrInstanceLimitExceeded is returned when materializing one more object
	// would take the context past the bound SetMaxInstances set.
	ErrInstanceLimitExceeded = errors.New("object limit exceeded")

	// ErrUnresolvedReference is returned when a feature reference cannot be resolved.
	ErrUnresolvedReference = errors.New("unresolved reference")

	// errAmbiguousReference is returned when a qualified name names several elements.
	errAmbiguousReference = errors.New("ambiguous reference")

	// errActionStepMultiplicity reports an action step the executor cannot perform
	// with the declared multiplicity or its surrounding flow.
	errActionStepMultiplicity = errors.New("unsupported action step multiplicity")

	// ErrTypeMismatch is returned when an operation receives a value of unexpected type.
	ErrTypeMismatch = errors.New("type mismatch")
	// errOneValueNotBuilt is returned when features sharing one value hold objects already made apart, as by
	// a write: nothing in the model keeps them from being one, and the runtime merges no two objects.
	errOneValueNotBuilt = errors.New("not supported")

	// ErrDivisionByZero is returned when a division or remainder has a zero
	// divisor. It is the answer to the expression, not a missing declaration.
	ErrDivisionByZero = semantics.ErrDivisionByZero

	// ErrMultiplicityViolation is returned when a feature value access/assignment violates multiplicity bounds.
	ErrMultiplicityViolation = errors.New("multiplicity violation")

	// ErrSubsettingViolation is returned when a feature states a value that the feature it subsets, stating
	// another, does not hold: its values are values of that feature (KerML 1.1 §7.3.4.4).
	ErrSubsettingViolation = errors.New("subsetting violation")

	// errInfiniteLowerBound is returned when a collection is filled to a lower bound of *,
	// which requires no finite number of values; it is a multiplicity violation.
	errInfiniteLowerBound = fmt.Errorf("%w: infinite lower bound", ErrMultiplicityViolation)

	// ErrUniquenessViolation is returned when a value written to a unique feature repeats one of its values.
	ErrUniquenessViolation = errors.New("uniqueness violation")

	// errUninitializedFeatureValue is returned when accessing a feature value that has no value and no default.
	errUninitializedFeatureValue = errors.New("uninitialized feature value")

	// errBindingConflict is returned when two binding ends hold unequal values.
	errBindingConflict = errors.New("binding conflict")

	// errBindingCycle is returned when a binding component has no value.
	errBindingCycle = errors.New("binding cycle")

	// errBindingEnd is returned when a binding endpoint cannot be resolved to a feature.
	errBindingEnd = errors.New("binding end cannot be resolved")

	// ErrNotACalc is returned when a calc invocation targets a symbol that is
	// not a calc definition or usage.
	ErrNotACalc = errors.New("not a calc")

	// errNotAFunction is returned when a value that is no function is called,
	// or is bound where a calc-typed feature needs one.
	errNotAFunction = errors.New("not a function")

	// ErrNotAConstraint is returned when a symbol asked to be evaluated as a
	// constraint declares something else. It is a usage error about the request,
	// not a verdict about the model, so callers can tell the two apart.
	ErrNotAConstraint = errors.New("not a constraint")

	// ErrNotARequirement is returned when a symbol asked to be evaluated as a
	// requirement declares something else. Like ErrNotAConstraint it reports the
	// request, not the model.
	ErrNotARequirement = errors.New("not a requirement")

	// ErrNotAnObject is returned when a symbol asked to be validated as an object
	// has no objects: a package, an attribute, a comment. It reports the request.
	ErrNotAnObject = errors.New("not an object")

	// ErrNotAnAnalysis is returned when a symbol asked for its objectives or
	// asked to be run is not a case whose body runs. Like ErrNotAConstraint it
	// reports the request, not the model.
	ErrNotAnAnalysis = errors.New("not an analysis case")

	// errNotAVerification is returned when a symbol asked for a verification
	// verdict is not a verification case definition or usage.
	errNotAVerification = errors.New("not a verification case")

	// errCalcArity is returned when a calc invocation passes more arguments than
	// the calc declares input parameters.
	errCalcArity = errors.New("calc argument count mismatch")

	// errUnboundParameter is returned when a calc input parameter receives
	// neither an argument nor a declared default.
	errUnboundParameter = errors.New("unbound parameter")

	// errPerformerNotObject is returned when the operand of a `part.callee` performance
	// denotes no single object for the callee to run as.
	errPerformerNotObject = errors.New("performer is not an object")

	// errUnknownParameter is returned when a named argument does not name any
	// input parameter of the invoked calc.
	errUnknownParameter = errors.New("unknown parameter")

	// errUnknownActionInput is returned when a supplied input names no parameter
	// or attribute of the action performed.
	errUnknownActionInput = errors.New("unknown action input")

	// errOutputActionInput is returned when a supplied input names a parameter
	// the action only writes back (`out`), which a caller does not seed.
	errOutputActionInput = errors.New("output action parameter given as input")

	// errConflictingResultExpressions is returned when a calc or constraint owns or
	// inherits more than one result expression (KerML 8.3.4.8); no body is chosen.
	errConflictingResultExpressions = errors.New("more than one result expression, owned or inherited")

	// errUnsupportedOperator is returned when an operator has no runtime
	// evaluation, so an expression naming it fails rather than yielding nothing.
	errUnsupportedOperator = errors.New("unsupported operator")

	// errUnresolvedType is returned when a type classification operand names no
	// resolvable type.
	errUnresolvedType = errors.New("unresolved type")

	// errUnboundedExtent is returned when `all T` names a type whose instances no
	// run enumerates: a data type that is not an enumeration (`all Integer`, `all Point`).
	errUnboundedExtent = errors.New("unbounded extent")

	// errExtentUnavailable is returned when `all T` would have to count objects the run cannot
	// denote (a namespace-level usage of several occurrences) or cannot make without recursing.
	errExtentUnavailable = errors.New("extent unavailable")

	// errUndeterminedValueType is returned when a value classification has no
	// direct runtime type to compare.
	errUndeterminedValueType = errors.New("value type cannot be determined")

	// errUndecidedClassification is returned when a cast reaches a value whose
	// classification by a type narrower than the value's own the value does not
	// settle, so the cast fails rather than dropping a value that may be one.
	errUndecidedClassification = errors.New("classification of a value cannot be decided")

	// errStatementNotExecutable is returned when a body reaches a member the
	// lowering marked as not executable in that kind of body (lower.Unsupported).
	errStatementNotExecutable = errors.New("statement not executable")

	// errCalcUsageRecursion is returned when a calc or analysis usage's body reads
	// the usage itself: bound once, it would run itself without end.
	errCalcUsageRecursion = errors.New("a calc usage runs itself")

	// errCaseReadWaits is returned when an analysis or verification case whose
	// outputs an expression reads waits on the clock or for a message: the read
	// takes the case whole, and only a case performed as a step pauses the body.
	errCaseReadWaits = errors.New("a case read as a feature waits")

	// errReturnOutsideCalc is returned when a `return` is executed by a host that
	// has no result to return, an action node's body.
	errReturnOutsideCalc = errors.New("'return' outside a calculation body")

	// ErrAcceptDeadlock is returned when an action can no longer progress
	// because every token it has left is parked at an accept, so no token can
	// post the message any of them waits for. An accept suspends the action
	// rather than failing, so this is how a suspension that can never end is
	// reported instead of hanging.
	ErrAcceptDeadlock = errors.New("accept deadlock")

	// ErrActionDeadlock is returned when action tokens cannot make progress.
	ErrActionDeadlock = errors.New("action deadlock")

	// errTerminateTarget is returned when a `terminate` names no ongoing performance
	// of an action node in a flow enclosing it, and no occurrence either.
	errTerminateTarget = errors.New("terminate names nothing to end")

	// errPerformanceEnded is returned when a `terminate` names a performance that
	// has already ended, by completing or by an earlier terminate.
	errPerformanceEnded = errors.New("performance already ended")

	// errTerminateOccurrence is returned when a `terminate` names a value that is no
	// occurrence, or an occurrence that is not ongoing; it wraps the lifetime error.
	errTerminateOccurrence = errors.New("occurrence cannot be terminated")

	// ErrExecutorReleased is returned when a released executor is stepped.
	ErrExecutorReleased = errors.New("executor released")

	// errInvalidActionFlow is returned for a structurally invalid action graph.
	errInvalidActionFlow = errors.New("invalid action flow")

	// errNoEnabledSuccession is returned when a decision can select no branch.
	errNoEnabledSuccession = errors.New("no enabled succession")

	// ErrNegativeDuration is returned when a delay — an `accept after`, a time
	// transition's or an advance of the clock — is negative, infinite, no number
	// at all, or leads past the last instant the clock can hold: the clock never
	// runs backwards and always reads a finite instant.
	ErrNegativeDuration = errors.New("negative duration")

	// ErrNothingDue is returned when one step is asked of an executor whose only
	// remaining work waits on the clock for an instant it has not reached.
	ErrNothingDue = errors.New("nothing due at the current instant")

	// errTimeTriggerType is returned when a time trigger's argument is declared as
	// no value of the type the trigger takes — the judgement validation makes of it.
	errTimeTriggerType = errors.New("time trigger argument of the wrong type")

	// errActionResultParameter is returned when a return parameter's owner is no
	// function or expression; an inherited function result is an output.
	errActionResultParameter = errors.New("action declares a return parameter")

	// ErrCalcRecursionLimit is returned when calc invocation nests deeper than
	// the run's calc depth budget, which an unbounded recursion would otherwise
	// do until the process ran out of stack.
	ErrCalcRecursionLimit = errors.New("calc recursion limit exceeded")

	// ErrActionStepLimitExceeded is returned when an action executor exceeds
	// its token-flow step budget.
	ErrActionStepLimitExceeded = errors.New("action step limit exceeded")

	// ErrStateEventLimitExceeded is returned when state processing exceeds its
	// event budget.
	ErrStateEventLimitExceeded = errors.New("state event limit exceeded")

	// errNoInitialState is returned when a state machine declaring substates
	// initializes with no entry into them: it states no `entry; then <state>;`.
	errNoInitialState = errors.New("no initial state found")

	// errNoEntryTransitionHolds is returned when a body's guarded entry transitions
	// (`entry; if c then s;`) all have false guards, so it has no state to start in.
	errNoEntryTransitionHolds = errors.New("no entry transition holds")

	// errHistoryWithoutEntry is returned when a transition reaches a history
	// pseudostate that has nothing to restore and nothing to enter instead: its
	// owner was never left, the history has no default transition, and the owner
	// declares no entry transition of its own.
	errHistoryWithoutEntry = errors.New("history has no configuration to restore and no entry to fall back on")

	// errChoiceWithoutBranch is returned when a compound transition reaches a
	// choice pseudostate none of whose outgoing guards holds against the data as
	// the segments into it left it.
	errChoiceWithoutBranch = errors.New("choice has no enabled outgoing transition")

	// errStatePerformanceOccurrence is returned when an exhibited machine cannot
	// read or write the occurrence of its state usage.
	errStatePerformanceOccurrence = errors.New("state performance occurrence unavailable")

	// errActionPerformanceOccurrence is returned when a performed action cannot
	// read or write the occurrence of its action usage.
	errActionPerformanceOccurrence = errors.New("action performance occurrence unavailable")

	// ErrDoStepLimitExceeded is returned when a state do behavior exceeds its
	// action-step budget.
	ErrDoStepLimitExceeded = errors.New("state do-step limit exceeded")

	// errStateBehaviorWaits is returned when an entry or exit behavior, or a
	// transition effect, waits for the clock: those are performed whole at the
	// instant they are triggered, and only a do behavior pauses on the clock.
	errStateBehaviorWaits = errors.New("state behavior waits for the clock")

	// errActionArity is returned when an action invocation passes more
	// positional arguments than the action declares input parameters.
	errActionArity = errors.New("action argument count mismatch")

	// errDuplicateArgument is returned when an action invocation binds one input
	// parameter twice: by two named arguments, or by a positional and a named one.
	errDuplicateArgument = errors.New("argument bound more than once")

	// errOperationArity is returned when an operation invocation passes more
	// positional arguments than the operation declares input parameters.
	errOperationArity = errors.New("operation argument count mismatch")

	// ErrMixedArguments is returned when an operation invocation gives positional and
	// named arguments together: an argument list is one form or the other (KerML 8.2.5.8.3).
	ErrMixedArguments = errors.New("positional and named arguments mixed")

	// errNodeNotPerformed is returned when a pin of an action node is read before
	// any performance of the node has started.
	errNodeNotPerformed = errors.New("action node read before it is performed")

	// errNodePin is returned when a pin read, flow, or binding names a feature the
	// action node does not declare, or the node's result where it has none.
	errNodePin = errors.New("action node pin not declared")

	// errAmbiguousMergeInput is returned when a token that no flow brought reaches a
	// merge holding values plain flows left at more than one of its inputs.
	errAmbiguousMergeInput = errors.New("merge input is ambiguous")

	// errFlowSource is returned when a flow's source completes with its pin holding
	// no value to carry (a source that never wrote). It is a kind of ErrNoValue.
	errFlowSource = fmt.Errorf("%w: flow source produced no value", ErrNoValue)

	// errStreamUnreceived is returned when a streaming flow carried a value after its
	// target's last performance ended, so no performance of the target ever received it.
	errStreamUnreceived = errors.New("streamed value reached no performance of its target")

	// ErrStreamCycle is returned when streaming flows lead a value written to a pin back
	// to that pin while the write is still being carried on.
	ErrStreamCycle = errors.New("streaming flows form a cycle")

	// ErrViolated is returned when an asserted constraint or a required
	// condition evaluates to false. It is a verdict about the model, not a
	// failure to evaluate, so callers can tell the two apart.
	ErrViolated = errors.New("evaluated to false")

	// ErrNoValue is returned when a feature carries no value: no feature value or
	// default, an output never assigned, or a calc or constraint result nothing bound.
	ErrNoValue = errors.New("no value")

	// errConstraintExternalAssignment is returned when a constraint body's
	// assignment targets a name the constraint's own performance holds no
	// feature for — the implicit target is the performance (SysML v2 §7.17.9),
	// and the name is a feature of the constrained object, not of it.
	errConstraintExternalAssignment = errors.New("assignment outside the constraint performance")

	// errConstraintEffect is returned when a constraint body states an effect
	// outside its own performance — a chained or qualified write, a send, a
	// performed action, a terminate — which a verdict does not perform.
	errConstraintEffect = errors.New("effect outside the constraint performance")

	// errOrderDependentPreview is returned when a guard's verdict varies by
	// statement order inside a preview, where a scheduler choice cannot be made.
	errOrderDependentPreview = errors.New("order-dependent guard in a preview")

	// errOrderDependentGuardEffect is returned when a swept guard constraint may
	// write a feature outside its own performance.
	errOrderDependentGuardEffect = errors.New("order-dependent guard may write outside its constraint performance")

	// errUnboundSubject is returned when a condition reads a subject nothing
	// supplied: the check is about no object, so it reaches no verdict.
	errUnboundSubject = errors.New("subject is unbound")

	// ErrCyclicFeatureValue is returned when a feature value's default value depends, directly or
	// through other feature values, on the one being computed.
	ErrCyclicFeatureValue = errors.New("cyclic feature value dependency")

	// errConnectorEnd is returned when a connector cannot be attached to the
	// features its ends name: an end naming nothing reachable from the object
	// owning the connector, or one carrying no value. A connector whose ends
	// cannot be attached relates nothing, so it is an error rather than an object
	// with defaults at its ends.
	errConnectorEnd = errors.New("connector end cannot be attached")

	// errNotAQuantity is returned when `x [y]` is not a quantity expression:
	// y names no measurement unit, or x is no magnitude.
	errNotAQuantity = errors.New("not a quantity expression")

	// ErrIncommensurableUnits is returned when an operation combines quantities
	// whose units measure different things; see semantics.ErrIncommensurableUnits.
	ErrIncommensurableUnits = semantics.ErrIncommensurableUnits

	// errUnitRoot is returned when the root of a quantity is taken whose unit
	// has none: `sqrt(9 [m])`, since no unit squares to a metre.
	errUnitRoot = errors.New("unit has no root")

	// errScalePoint is returned when an operation is asked of a point on a
	// measurement scale that has no meaning for a point (its multiple, the sum of two).
	errScalePoint = errors.New("operation is not defined on a point of a measurement scale")

	// ErrNotASatisfaction is returned when a satisfaction assertion is asked of
	// an element that states none.
	ErrNotASatisfaction = errors.New("not a satisfaction assertion")

	// ErrNoRequirement is returned when a satisfaction assertion states no
	// requirement to evaluate: it references none, or references one that
	// resolves to nothing.
	ErrNoRequirement = errors.New("no requirement to satisfy")

	// errUnresolvedClassifierBehavior is returned when a type exhibits or
	// performs a behavior that names an element no element states a body for,
	// so the objects of that type have nothing to run. An exhibit or perform
	// declaration naming nothing is its own body and never fails here.
	errUnresolvedClassifierBehavior = errors.New("classifier behavior names no body")

	// errUnsupportedClassifierBehavior is returned when a type binds a behavior
	// the runtime does not execute on an object.
	errUnsupportedClassifierBehavior = errors.New("unsupported classifier behavior")

	// errNoSuchBehavior is returned when a behavior asked of an object is none
	// the object's type owns, exhibits or performs.
	errNoSuchBehavior = errors.New("object has no such behavior")

	// errNotABehavior is returned when a name invoked on an object resolves to an
	// element that states no behavior to run.
	errNotABehavior = errors.New("not a behavior")

	// errNotASignal is returned when a message injected from outside the model
	// names an element that is no definition, so no accept could be typed by it.
	errNotASignal = errors.New("not a signal definition")

	// errSignalArgument is returned when a message injected from outside the
	// model carries an argument its signal definition has no feature for.
	errSignalArgument = errors.New("signal argument")

	// errBehaviorBudget is returned when the behaviors of materialized objects
	// never reach quiescence within the event budget.
	errBehaviorBudget = errors.New("object behaviors exceeded their budget")

	// errNotACalcUsage is returned when an output feature is read from a symbol
	// that is not a calc usage: only a usage carries an evaluation whose outputs
	// are features.
	errNotACalcUsage = errors.New("not a calc usage")

	// errUnknownOutput is returned when a name read from a calc usage is not one
	// of the output features its calc declares.
	errUnknownOutput = errors.New("unknown output")

	// errOutputNotAssigned is returned when a declared output carries no value
	// because the activation never assigned it. It is a kind of ErrNoValue.
	errOutputNotAssigned = fmt.Errorf("%w: output never assigned", ErrNoValue)

	// errConflictingOutput is returned when one activation would bind an output
	// twice: by its declaration and by an assignment, or by two assignments.
	errConflictingOutput = errors.New("output bound more than once")

	// errCyclicOutput is returned when an output feature's binding depends,
	// directly or through other outputs, on the output being computed.
	errCyclicOutput = errors.New("cyclic output dependency")

	// errAmbiguousResult is returned when a calc declaring several output
	// features is invoked as an expression. A function invocation has exactly
	// one result (KerML 7.4.9), so a calc that designates none has no value to
	// hand back and is read through a calc usage's output features instead.
	errAmbiguousResult = errors.New("calculation has no single result")

	// ErrIndexOutOfRange is returned when an index names no position of the
	// sequence or string it indexes; indices are 1-based, so 0 is out of range
	// as much as size+1 is, and each operation names what it indexed.
	ErrIndexOutOfRange = errors.New("index out of range")

	// errIntegerUnaddressable is returned when an Integer serves as a position,
	// count or bound of something held, and is beyond the 64-bit range any of
	// those can take: Integers are unbounded, what they address is not.
	errIntegerUnaddressable = semantics.ErrIntegerUnaddressable

	// ErrBodyArity is returned when the body expression a collection operation
	// is given declares a number of parameters the operation cannot call it
	// with: `select` calls its selector with one element, so a selector
	// declaring two parameters has no second argument to receive.
	ErrBodyArity = errors.New("body parameter count mismatch")

	// errUnsupportedBodyDeclaration is returned when a body expression declares
	// features of its own: the evaluator binds its parameters, not its
	// declarations, so applying it would read them as unresolved.
	errUnsupportedBodyDeclaration = errors.New("unsupported declaration in a body expression")

	// errReceiverWithNamedArgs is returned when a receiver is written before a
	// call whose arguments are named, `x->f(a = 1)`. The receiver binds by
	// position and the arguments by name, so which parameter the receiver binds
	// to is unstated; it is reported rather than dropped.
	errReceiverWithNamedArgs = errors.New("receiver combined with named arguments")

	// ErrVariationUnselected is returned when a variation is read without having
	// been bound to one of its variants: it classifies its variants abstractly,
	// so it stands for no one value until a variant is selected.
	ErrVariationUnselected = errors.New("variation has no variant selected")

	// errNotAVariant is returned when a variation is bound to something that is
	// not one of the variants it offers.
	errNotAVariant = errors.New("not a variant of the variation")

	// errMultipleVariants is returned when a variation is bound to more than one
	// variant, which selects no single configuration.
	errMultipleVariants = errors.New("more than one variant selected")

	// errNotALiteral is returned when a name qualified by an enumeration
	// definition names something the enumeration does not declare as a literal.
	errNotALiteral = errors.New("not a literal of the enumeration")

	// errConflictingRedefinition is returned when one declaration values the
	// same feature under two of its names: a redefinition renames one feature,
	// so which of the two values it holds would be a silent pick.
	errConflictingRedefinition = errors.New("one feature valued under two names")

	// errValuedFeatureRestated is returned when a feature is both bound to a
	// value and given a body restating features of it: the bound value supplies
	// those features, so the restatement could only be silently dropped.
	errValuedFeatureRestated = errors.New("feature both valued and restated in a body")

	// ErrFeatureValueMaterialization marks an error as a feature value that could not be
	// materialized, whatever kept it from materializing. Reading a feature value is what
	// finds such a failure, so a surface reporting one answered nothing about
	// that feature value rather than deciding anything about the model.
	ErrFeatureValueMaterialization = errors.New("feature value could not be materialized")

	// ErrNoSuchFeature is returned when a member read, a write, or a chained
	// assignment reaches an object whose type declares no feature of that name:
	// the object has nothing to answer with and nowhere to hold the value.
	ErrNoSuchFeature = errors.New("object has no such feature")

	// errClockNotAssignable is returned when an assignment targets a Clock's
	// currentTime: the run advances it, so no statement writes it.
	errClockNotAssignable = errors.New("a clock's currentTime advances with the run and is not assigned")

	// errReadOnlyFeature is returned when a behavior writes a feature declared
	// `constant` or `derived`, or redefining or subsetting one that is, once its
	// featuring occurrence is initialized: a constant feature keeps its value over
	// that occurrence's lifetime and a derived one has the values the model
	// determines, so neither is written. The feature keeps the value it held.
	errReadOnlyFeature = errors.New("feature is read-only")

	// errNoSubject is returned when the feature a satisfaction assertion names
	// with `by` cannot supply a subject: it resolves to nothing, or no object of
	// it can be created.
	errNoSubject = errors.New("no subject to satisfy the requirement")

	// ErrNeedsObject is returned when a case a definition owns is run with no
	// object of the definition to run on: the case is a feature of such an
	// object, so with none instantiated its body has nothing to read.
	ErrNeedsObject = errors.New("needs an object")

	// errPerformerFeatureNotInScope is returned when a behavior body names a
	// feature only the object performing it declares: the performing object is
	// not a namespace the body's names resolve in, so the name has no referent.
	errPerformerFeatureNotInScope = errors.New("name is not in scope of the behavior body")

	// errThisNotAnObject is returned when `this` is read where no object owns
	// what is being evaluated: the context occurrence is the performance itself,
	// whose features a name written in its body does not reach.
	errThisNotAnObject = errors.New("this names no object here")
)

type budgetExceededError struct {
	message string
	errs    []error
}

// unassignedOutputError names the declared output a run could not read
// because the activation never assigned it, and the calc that declares it.
type unassignedOutputError struct {
	Output string
	Calc   string
}

// Error keeps the diagnostic text an errOutputNotAssigned carried.
func (e *unassignedOutputError) Error() string {
	return fmt.Sprintf("%s: output %s of %s", errOutputNotAssigned, e.Output, e.Calc)
}

// Unwrap reports the failure as an errOutputNotAssigned.
func (e *unassignedOutputError) Unwrap() error { return errOutputNotAssigned }

func (e *budgetExceededError) Error() string { return e.message }

func (e *budgetExceededError) Unwrap() []error { return e.errs }

func budgetExceeded(sentinel error, message string, causes ...error) error {
	errs := make([]error, 0, len(causes)+1)
	errs = append(errs, sentinel)
	errs = append(errs, causes...)
	return &budgetExceededError{message: message, errs: errs}
}

// IsUninitializedFeatureValue reports whether err is a read of a required
// feature that holds no value and has no default, which a caller shows as
// unset rather than as a failure.
func IsUninitializedFeatureValue(err error) bool {
	return errors.Is(err, errUninitializedFeatureValue)
}

// NoValueError reports a feature a condition names that carries no value,
// naming the feature so a caller can tell which one is uninitialized.
type NoValueError struct {
	Feature string
	// Symbol is the feature declaration the read reached, when it is known.
	Symbol *symbols.Symbol
}

func (e *NoValueError) Error() string {
	return fmt.Sprintf("%v for feature %s", ErrNoValue, e.Feature)
}

func (e *NoValueError) Unwrap() error { return ErrNoValue }

// cyclicBindingError reports a namespace-level usage whose value reaches back to the usage
// itself while it is being bound, naming that usage.
type cyclicBindingError struct {
	Usage  *symbols.Symbol
	Stated string
}

func (e *cyclicBindingError) Error() string {
	return fmt.Sprintf("%v: %s", ErrCyclicFeatureValue, e.Stated)
}

func (e *cyclicBindingError) Unwrap() error { return ErrCyclicFeatureValue }

// subsetterFirstError is the cycle of a value's derivation reading a subsetter that draws from that
// value: the derivation gives way to a read of the subsetter (see materializeDerived).
type subsetterFirstError struct {
	subsetted     *FeatureValue
	subsettedIn   *Instance
	subsettedName string
	holder        *Instance // of the subsetter
	subsetter     string
}

func (e *subsetterFirstError) Error() string {
	return fmt.Sprintf("subsetted feature %s of %s: %v: %s.%s", e.subsettedName, e.subsetter, ErrCyclicFeatureValue, e.subsettedIn.Type.Name, e.subsettedName)
}

func (e *subsetterFirstError) Unwrap() error { return ErrCyclicFeatureValue }

// derivingCycleError is the cycle of a feature's value reading the feature back while it is derived.
type derivingCycleError struct {
	in      *Instance
	feature string
}

func (e *derivingCycleError) Error() string {
	return fmt.Sprintf("%v: %s.%s", ErrCyclicFeatureValue, e.in.Type.Name, e.feature)
}

func (e *derivingCycleError) Unwrap() error { return ErrCyclicFeatureValue }

// subjectUnboundError reports a check whose subject nothing supplied, naming
// the subject and how a caller supplies one.
type subjectUnboundError struct {
	Kind    string // "constraint", "requirement", "analysis", "verification" or "objective"
	Element string // name of the element declaring the subject
	Subject string // name of the subject parameter
}

func (e *subjectUnboundError) Error() string {
	switch e.Kind {
	case "analysis", "verification":
		return fmt.Sprintf("%s %s: %s %v: bind it (`subject %s = <element>`) or run it on an object",
			e.Kind, e.Element, e.Subject, errUnboundSubject, e.Subject)
	case "objective":
		return fmt.Sprintf("%s %s: %s %v: bind it (`subject %s = <element>`) or return a result from the case for it to default to",
			e.Kind, e.Element, e.Subject, errUnboundSubject, e.Subject)
	}
	return fmt.Sprintf("%s %s: %s %v: bind it (`subject %s = <element>`), check it on an object, or assert `satisfy %s by <element>`",
		e.Kind, e.Element, e.Subject, errUnboundSubject, e.Subject, e.Element)
}

func (e *subjectUnboundError) Unwrap() error { return errUnboundSubject }

// ViolationError reports a condition that evaluated to false, naming the
// condition so a verdict says which one failed. It unwraps to ErrViolated,
// since it is a verdict about the model rather than a failure to evaluate.
type ViolationError struct {
	Kind      string // "constraint" or "requirement"
	Element   string // name of the element stating the condition
	What      string // "assertion" or "require condition"
	Condition string // the condition, rendered
}

func (e *ViolationError) Error() string {
	return fmt.Sprintf("%s %s: %s %v: %s", e.Kind, e.Element, e.What, ErrViolated, e.Condition)
}

func (e *ViolationError) Unwrap() error { return ErrViolated }

// FeatureValueError marks a feature value that could not be materialized. It reads as the error
// that kept the feature value from materializing and unwraps to it as well as to
// ErrFeatureValueMaterialization, so a caller tests either.
type FeatureValueError struct {
	Err error
	// Instance holds the feature value that did not materialize, as the feature named Feature.
	Instance *Instance
	Feature  string
}

func (e *FeatureValueError) Error() string { return e.Err.Error() }

func (e *FeatureValueError) Unwrap() []error { return []error{ErrFeatureValueMaterialization, e.Err} }

// OperandTypeError reports an operator applied to operand types it is not
// defined for, naming the operator and both operands and carrying the span of
// the expression so a surface holding the source can point at it.
type OperandTypeError struct {
	Op      string      // the operator, as written
	Left    string      // description of the left operand's type
	Right   string      // description of the right operand's type
	Library string      // the library function that would have to declare it, if any
	Span    source.Span // span of the operator expression
}

func (e *OperandTypeError) Error() string {
	msg := fmt.Sprintf("%v: operator '%s' is not defined for %s and %s", ErrTypeMismatch, e.Op, e.Left, e.Right)
	if e.Library != "" {
		msg += "; " + e.Library
	}
	return msg
}

func (e *OperandTypeError) Unwrap() error { return ErrTypeMismatch }

// calcFrameError reports an error raised inside a calc invocation, counting the
// calc frames it propagated through so a recursion reports a depth rather than
// one wrapped line per frame.
type calcFrameError struct {
	Kind   string // the notation keyword of the calc: `calc` or `analysis`
	Calc   string // the calc the error surfaced from
	Frames int    // calc frames the error propagated through
	Err    error

	// calcs names every calc the chain already passed through, so a cycle is
	// counted rather than wrapped again.
	calcs map[string]bool
}

func (e *calcFrameError) Error() string {
	if e.Frames > 1 {
		return fmt.Sprintf("%s %s: … %d frames: %v", e.Kind, e.Calc, e.Frames, e.Err)
	}
	return fmt.Sprintf("%s %s: %v", e.Kind, e.Calc, e.Err)
}

func (e *calcFrameError) Unwrap() error { return e.Err }

// calcFrame adds one calc frame to err. A calc the chain already passed through
// is counted rather than wrapped again, so a recursion reports a depth instead
// of one line per frame, while a calc calling another still names both.
func calcFrame(kind, calc string, err error) error {
	var framed *calcFrameError
	if errors.As(err, &framed) {
		if framed.calcs[calc] {
			return &calcFrameError{
				Kind:   kind,
				Calc:   calc,
				Frames: framed.Frames + 1,
				Err:    framed.Err,
				calcs:  framed.calcs,
			}
		}
		calcs := make(map[string]bool, len(framed.calcs)+1)
		for name := range framed.calcs {
			calcs[name] = true
		}
		calcs[calc] = true
		return &calcFrameError{Kind: kind, Calc: calc, Frames: 1, Err: err, calcs: calcs}
	}
	return &calcFrameError{Kind: kind, Calc: calc, Frames: 1, Err: err, calcs: map[string]bool{calc: true}}
}

// calcDefaultError reports err raised evaluating calc's default for param as one
// frame of calc, so a default re-invoking its own calc collapses into a count.
func calcDefaultError(kind, calc, param string, err error) error {
	return calcFrame(kind, calc, fmt.Errorf("default for parameter %q: %w", param, err))
}

// UnresolvedActionError reports a perform, include or action reference naming
// no behavior the runtime can find. It is a kind of ErrUnresolvedReference.
type UnresolvedActionError struct {
	Name   string // the name as written
	Detail string // why the name resolves to nothing, when there is more to say
}

func (e *UnresolvedActionError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("unresolved action reference: %s (%s)", e.Name, e.Detail)
	}
	return "unresolved action reference: " + e.Name
}

func (e *UnresolvedActionError) Unwrap() error { return ErrUnresolvedReference }
