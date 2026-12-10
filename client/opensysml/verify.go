package opensysml

import (
	"context"
	"fmt"
	"maps"
	"slices"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// Reason says what kind of failure an undecided verdict or a failed calculation
// reports, so a caller acts on the kind rather than on the message text.
type Reason int32

// The failure kinds a verification or calculation reports.
const (
	// ReasonUnspecified is no failure, or one the service did not classify.
	ReasonUnspecified Reason = Reason(pb.FailureReason_FAILURE_REASON_UNSPECIFIED)
	// ReasonEvaluation is a condition or calculation that could not be evaluated.
	ReasonEvaluation Reason = Reason(pb.FailureReason_FAILURE_REASON_EVALUATION)
	// ReasonWrongKind is a symbol that declares something else than was asked about.
	ReasonWrongKind Reason = Reason(pb.FailureReason_FAILURE_REASON_WRONG_KIND)
	// ReasonAmbiguousSubject is several objects carrying the element: name one.
	ReasonAmbiguousSubject Reason = Reason(pb.FailureReason_FAILURE_REASON_AMBIGUOUS_SUBJECT)
	// ReasonUndecided is an engine that was asked but decided nothing.
	ReasonUndecided Reason = Reason(pb.FailureReason_FAILURE_REASON_UNDECIDED)
)

// String names the reason as the wire enum spells it.
func (r Reason) String() string {
	return pb.FailureReason(r).String()
}

// Verdict is one verification's answer: whether the condition held, and, when
// it did not, what the model answered false about.
type Verdict struct {
	// Kind is what was verified: "constraint", "requirement" or "satisfy".
	Kind string
	// ElementID is the FQN verified, empty for an anonymous satisfy assertion.
	ElementID string
	// Element is the element as a reader names it, or the assertion as written.
	Element string
	// Holds is the model's answer. False with an empty Error is a verdict of
	// false; false with an Error is no verdict at all — see Undecided.
	Holds bool
	// Condition is the condition that evaluated to false, as written, when the
	// runtime names one.
	Condition string
	// InstanceID is the object the verdict is about, 0 when it is about declared
	// values alone. Verification.Instances carries its feature values.
	InstanceID int64
	// InstanceTypeID is the FQN of that object's type.
	InstanceTypeID string
	// Error is set when evaluation failed rather than the model answering false.
	Error string
	// Reason says what kind of failure Error reports.
	Reason Reason
	// RequirementID is the FQN of the requirement a satisfaction verdict
	// asserts satisfied, empty when the assertion names none.
	RequirementID string
	// InstancePath names the object the verdict is about by the features held
	// from the validated object, "engine.pump" or "wheels[2]"; empty for the
	// validated object itself and for verdicts a Validation did not produce.
	InstancePath string
	// Verifications are the body verdicts of that requirement's verification
	// cases, reported beside this verdict rather than instead of it.
	Verifications []VerificationVerdict
	// Question is the question the verdict answers: "evaluate" for an
	// evaluation, reported by a service advertising
	// CapabilityVerificationQuestions and empty from one predating it.
	Question string
	// Status is the answer's status: holds | violated | undecided |
	// satisfiable | unsatisfiable, as the service spells it.
	Status string
	// Witness is the assignment witnessing the answer: the free features' values
	// for a violated holds question or a satisfiable satisfiable question.
	Witness []WitnessAssignment
	// Notes is what the answer rests on — the features read as one value or
	// object while only the default multiplicity governs them, and the
	// object-holding features whose own assertions the question does not
	// state — in report order; empty from a service without verdict_notes.
	Notes []VerdictNote
	// Standing is how strongly the verdict stands: the engine that answered, the
	// strength of its evidence and the bounds it ran under.
	Standing Standing
}

// VerdictKind is the verdict a run of a verification case's body produced, one
// literal of the library's VerdictKind enumeration.
type VerdictKind string

// The verdicts a verification case's body produces.
const (
	// VerdictPass is a body whose verdict value is VerdictKind::pass.
	VerdictPass VerdictKind = "pass"
	// VerdictFail is a body whose verdict value is VerdictKind::fail.
	VerdictFail VerdictKind = "fail"
	// VerdictInconclusive is a body that ran and produced no verdict value.
	VerdictInconclusive VerdictKind = "inconclusive"
	// VerdictError is a body whose run could not be carried out.
	VerdictError VerdictKind = "error"
)

// VerificationVerdict is what the body of a verification case answered when it
// ran, which is a separate answer from whether a requirement is satisfied.
// Reported by a service advertising CapabilityVerificationVerdicts.
type VerificationVerdict struct {
	// CaseID is the FQN of the verification case that ran.
	CaseID string
	// Kind is the VerdictKind the body produced.
	Kind VerdictKind
	// Detail is the text of an error verdict, or why an inconclusive one
	// decided nothing; empty for a pass and a fail.
	Detail string
	// Subcase marks the verdict of a case another performed, which the library
	// states no roll-up for and which is therefore reported on its own.
	Subcase bool
	// RequirementID is the FQN of the requirement this verdict was reported
	// for, empty when the case ran for itself rather than for a requirement.
	RequirementID string
	// InstanceID is the ID of the object the case ran on as its owner, 0 when
	// it ran on none; its feature values are in the response's Instances.
	InstanceID int64
	// InstanceTypeID is the FQN of that object's type.
	InstanceTypeID string
}

// Question names the question a verify call asks: the evaluation of the
// declared or held values, the claim holding for every assignment the free
// features can take, or one assignment satisfying it. Questions other than
// QuestionEvaluate ask the service's solvers, which answer decided or leave
// the verdict undecided.
const (
	// QuestionEvaluate evaluates the constraint as verification always has.
	QuestionEvaluate = "evaluate"
	// QuestionHolds asks whether the claim holds for every free assignment.
	QuestionHolds = "holds"
	// QuestionSatisfiable asks whether any free assignment satisfies the claim.
	QuestionSatisfiable = "satisfiable"
)

// WitnessAssignment is one feature's value in the assignment witnessing a
// violated holds question or a satisfiable satisfiable question: the value the
// evaluator replayed, in the base units reported, and the solver's exact
// spelling of it.
type WitnessAssignment struct {
	// Feature is the qualified feature name, chain steps appended with '.'.
	Feature string
	// Value is the value the evaluator replayed for the feature.
	Value Value
	// Unit names the base units the magnitude is expressed in, empty for a
	// value that has none.
	Unit string
	// Exact is the solver's exact value as text.
	Exact string
}

// Undecided reports a verdict that is no answer about the model: evaluation
// failed instead of the condition holding or not.
func (v *Verdict) Undecided() bool { return v != nil && v.Error != "" }

// Verification is one constraint's or requirement's verdict, with the objects
// it is about.
type Verification struct {
	// Verdict is the answer.
	Verdict *Verdict
	// Verifications are the body verdicts of the verification cases verifying
	// this requirement, empty for a constraint and for a service reporting none.
	Verifications []VerificationVerdict
	// Instances are the objects reachable from the verdict's subject, including
	// it, so its feature values need no follow-up call.
	Instances []*Instance
	// Diagnostics the verification reported.
	Diagnostics []Diagnostic
}

// Satisfaction is the verdict of each satisfaction assertion evaluated, in
// declaration order. A model stating none answers with no verdicts.
type Satisfaction struct {
	// Verdicts is one verdict per assertion evaluated, each carrying the body
	// verdicts of its own requirement.
	Verdicts []Verdict
	// Verifications are the body verdicts of every requirement the response
	// covers, each naming the requirement it was reported for.
	Verifications []VerificationVerdict
	// Instances are the objects the verdicts are about, each reported once.
	Instances []*Instance
	// Diagnostics the verification reported.
	Diagnostics []Diagnostic
}

// Holds reports whether every assertion was decided and held. A model stating
// no assertion holds trivially.
func (s *Satisfaction) Holds() bool {
	for i := range s.Verdicts {
		if s.Verdicts[i].Undecided() || !s.Verdicts[i].Holds {
			return false
		}
	}
	return true
}

// Validation is every assertion's verdict about one object and the objects it
// holds: its asserted constraints and invariants, the requirements it carries,
// and the satisfaction assertions whose subjects are inside it.
type Validation struct {
	// Verdicts is one verdict per assertion per object, in the order the objects
	// were reached from the validated one, each naming its object by InstancePath.
	Verdicts []Verdict
	// Summary is the verdict about the object as a whole, of Kind "object": it
	// holds when every verdict holds and every held object was reached, and is
	// Undecided, with the reason as its Error, when an assertion is.
	Summary *Verdict
	// Verifications are the body verdicts of every requirement the verdicts are
	// about, each naming the requirement it was reported for.
	Verifications []VerificationVerdict
	// Instances are the objects reachable from the validated one, including it.
	Instances []*Instance
	// Bounded reports a walk cut short by an object graph that goes on without
	// end, so objects past the cut carry assertions no verdict covers.
	Bounded bool
	// Diagnostics the validation reported.
	Diagnostics []Diagnostic
}

// Valid reports whether the object stands: at least one assertion, every one held
// and every held object reached. An undecided assertion, a bounded walk or an
// object no assertion is about is not valid.
func (v *Validation) Valid() bool {
	return v.Summary != nil && v.Summary.Holds && !v.Summary.Undecided()
}

// Violated reports whether an assertion answered false, whatever else went
// undecided.
func (v *Validation) Violated() bool {
	for i := range v.Verdicts {
		if !v.Verdicts[i].Holds && !v.Verdicts[i].Undecided() {
			return true
		}
	}
	return false
}

// Calculation is what one calculation computed: the value an invocation
// returned, or the output features a calc usage evaluated from its own members.
type Calculation struct {
	// Result is what an invocation returned, nil when Outputs carries the answer.
	Result Value
	// Outputs are a calc usage's output features in declaration order, empty for
	// an invocation with arguments.
	Outputs []CalcOutput
	// Standing is how strongly the calculation stands: the engine that answered,
	// the strength of its evidence and the bounds it ran under.
	Standing Standing
	// Diagnostics the calculation reported.
	Diagnostics []Diagnostic
}

// CalcOutput is one output feature a calc usage computed.
type CalcOutput struct {
	Name  string
	Value Value
}

// VerifyOption configures VerifyConstraint and VerifyRequirement.
type VerifyOption func(*verifyOptions)

type verifyOptions struct {
	subjectSymbolID string
	engine          string
	question        string
	positional      []Value
	named           []namedArgument
}

// VerifyArguments bind the constraint's or requirement's `in` parameters in
// declaration order, as Arguments binds a case's. Binding any requires the
// verification_arguments capability, checked before anything is sent; a proof
// question takes none.
func VerifyArguments(values ...Value) VerifyOption {
	return func(o *verifyOptions) { o.positional = append(o.positional, values...) }
}

// VerifyArgument binds the `in` parameter named, as Argument binds a case's.
func VerifyArgument(name string, value Value) VerifyOption {
	return func(o *verifyOptions) { o.named = append(o.named, namedArgument{name, value}) }
}

func (o *verifyOptions) hasArguments() bool {
	return len(o.positional) > 0 || len(o.named) > 0
}

// Against names a part or usage to instantiate and verify against, so the
// verdict is about that object's values rather than declared defaults. It is
// what WithSubject is to Evaluate.
func Against(symbolID string) VerifyOption {
	return func(o *verifyOptions) { o.subjectSymbolID = symbolID }
}

// Asking names the question a verification answers: QuestionEvaluate (the
// default), QuestionHolds or QuestionSatisfiable. A question other than
// evaluate requires the verification_questions capability, checked before
// anything is sent.
func Asking(question string) VerifyOption {
	return func(o *verifyOptions) { o.question = question }
}

func (c *client) VerifyConstraint(
	ctx context.Context,
	model *Model,
	symbolID string,
	opts ...VerifyOption,
) (*Verification, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	options, err := c.verifyOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	arguments, named, err := c.verifyArguments(ctx, &options)
	if err != nil {
		return nil, err
	}
	if err := c.requireCapabilities(ctx, CapabilityVerification); err != nil {
		return nil, err
	}
	resp, err := c.caller.verifyConstraint(ctx, &pb.VerifyConstraintRequest{
		ModelHash:       hash,
		SymbolId:        symbolID,
		SubjectSymbolId: options.subjectSymbolID,
		Engine:          engineField(options.engine),
		Question:        questionField(options.question),
		Arguments:       arguments,
		NamedArguments:  named,
	})
	if err != nil {
		return nil, err
	}
	return verification("VerifyConstraint", resp.Verdict, resp.Instances, resp.Error,
		ReasonUnspecified, resp.Diagnostics)
}

func (c *client) VerifyRequirement(
	ctx context.Context,
	model *Model,
	symbolID string,
	opts ...VerifyOption,
) (*Verification, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	options, err := c.verifyOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	arguments, named, err := c.verifyArguments(ctx, &options)
	if err != nil {
		return nil, err
	}
	if err := c.requireCapabilities(ctx, CapabilityVerification); err != nil {
		return nil, err
	}
	resp, err := c.caller.verifyRequirement(ctx, &pb.VerifyRequirementRequest{
		ModelHash:       hash,
		SymbolId:        symbolID,
		SubjectSymbolId: options.subjectSymbolID,
		Engine:          engineField(options.engine),
		Question:        questionField(options.question),
		Arguments:       arguments,
		NamedArguments:  named,
	})
	if err != nil {
		return nil, err
	}
	out, err := verification("VerifyRequirement", resp.Verdict, resp.Instances, resp.Error,
		ReasonUnspecified, resp.Diagnostics)
	if err != nil {
		return nil, err
	}
	out.Verifications = verificationVerdictsFromProto(resp.VerificationVerdicts)
	return out, nil
}

func (c *client) VerifySatisfaction(
	ctx context.Context, model *Model, symbolID string, opts ...VerifyOption,
) (*Satisfaction, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	options, err := c.verifyOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	if options.subjectSymbolID != "" {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "VerifySatisfaction takes no subject: the assertions name their own",
		}
	}
	if options.hasArguments() {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "VerifySatisfaction takes no arguments: nothing it checks declares parameters",
		}
	}
	if err := c.requireCapabilities(ctx, CapabilityVerification); err != nil {
		return nil, err
	}
	resp, err := c.caller.verifySatisfaction(ctx, &pb.VerifySatisfactionRequest{
		ModelHash: hash,
		SymbolId:  symbolID,
		Engine:    engineField(options.engine),
		Question:  questionField(options.question),
	})
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &VerifyError{
			FailureError: FailureError{Op: "VerifySatisfaction", Message: resp.Error, Diagnostics: diagnostics},
			Reason:       Reason(resp.FailureReason),
		}
	}
	out := &Satisfaction{
		Instances:     instancesFromProto(resp.Instances),
		Diagnostics:   diagnostics,
		Verifications: verificationVerdictsFromProto(resp.VerificationVerdicts),
	}
	for _, verdict := range resp.Verdicts {
		if converted := verdictFromProto(verdict); converted != nil {
			converted.Verifications = verificationsOf(out.Verifications, converted.RequirementID)
			out.Verdicts = append(out.Verdicts, *converted)
		}
	}
	return out, nil
}

func (c *client) ValidateInstance(
	ctx context.Context, model *Model, symbolID string, opts ...VerifyOption,
) (*Validation, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	options, err := c.verifyOptions(ctx, opts)
	if err != nil {
		return nil, err
	}
	if options.subjectSymbolID != "" {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "ValidateInstance takes no subject: the symbol named is the object validated",
		}
	}
	if options.hasArguments() {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "ValidateInstance takes no arguments: nothing it checks declares parameters",
		}
	}
	if err := c.requireCapabilities(ctx, CapabilityVerification); err != nil {
		return nil, err
	}
	resp, err := c.caller.validateInstance(ctx, &pb.ValidateInstanceRequest{
		ModelHash: hash,
		SymbolId:  symbolID,
		Engine:    engineField(options.engine),
	})
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &VerifyError{
			FailureError: FailureError{Op: "ValidateInstance", Message: resp.Error, Diagnostics: diagnostics},
			Reason:       Reason(resp.FailureReason),
		}
	}
	out := &Validation{
		Summary:       verdictFromProto(resp.Summary),
		Instances:     instancesFromProto(resp.Instances),
		Bounded:       resp.Bounded,
		Diagnostics:   diagnostics,
		Verifications: verificationVerdictsFromProto(resp.VerificationVerdicts),
	}
	for _, verdict := range resp.Verdicts {
		if converted := verdictFromProto(verdict); converted != nil {
			converted.Verifications = verificationsOf(out.Verifications, converted.RequirementID)
			out.Verdicts = append(out.Verdicts, *converted)
		}
	}
	return out, nil
}

func (c *client) EvaluateCalc(
	ctx context.Context,
	model *Model,
	symbolID string,
	arguments ...Value,
) (*Calculation, error) {
	return c.calculate(ctx, "EvaluateCalc", model, symbolID, calcOptions{arguments: arguments})
}

// CalcOption configures Calculate.
type CalcOption func(*calcOptions)

type calcOptions struct {
	arguments  []Value
	engine     string
	unitSystem string
}

// CalcUnitSystem reports what the calculation computes in one unit system, as
// WithUnitSystem does for Evaluate. Needs CapabilityUnitSystem.
func CalcUnitSystem(system string) CalcOption {
	return func(o *calcOptions) { o.unitSystem = system }
}

// CalcArguments bind the calculation's inputs in declaration order, after any
// given earlier; none evaluates a calc usage from its own members.
func CalcArguments(values ...Value) CalcOption {
	return func(o *calcOptions) { o.arguments = append(o.arguments, values...) }
}

// CalcEngine names the engine that answers the calculation, as `sysml -engine`
// spells it: an engine's name, EngineAuto or EngineAll. Requires the engines
// capability, checked before anything is sent.
func CalcEngine(engine string) CalcOption {
	return func(o *calcOptions) { o.engine = engine }
}

func (c *client) Calculate(
	ctx context.Context,
	model *Model,
	symbolID string,
	opts ...CalcOption,
) (*Calculation, error) {
	var options calcOptions
	for _, opt := range opts {
		opt(&options)
	}
	return c.calculate(ctx, "Calculate", model, symbolID, options)
}

// calculate evaluates the calculation for the method named op, whose name a
// failure carries.
func (c *client) calculate(
	ctx context.Context,
	op string,
	model *Model,
	symbolID string,
	options calcOptions,
) (*Calculation, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	if err := c.requireValueCapabilities(ctx, options.arguments...); err != nil {
		return nil, err
	}
	if err := c.requireEngine(ctx, options.engine); err != nil {
		return nil, err
	}
	if err := c.requireUnitSystem(ctx, options.unitSystem); err != nil {
		return nil, err
	}
	req := &pb.EvaluateCalcRequest{ModelHash: hash, SymbolId: symbolID, Engine: engineField(options.engine), UnitSystem: options.unitSystem}
	for _, argument := range options.arguments {
		sent, err := valueToProto(argument)
		if err != nil {
			return nil, err
		}
		req.Arguments = append(req.Arguments, sent)
	}
	if err := c.fitRationals(ctx, req.Arguments...); err != nil {
		return nil, err
	}
	if err := c.requireCapabilities(ctx, CapabilityVerification); err != nil {
		return nil, err
	}
	resp, err := c.caller.evaluateCalc(ctx, req)
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &VerifyError{
			FailureError: FailureError{Op: op, Message: resp.Error, Diagnostics: diagnostics},
			Reason:       Reason(resp.FailureReason),
		}
	}
	out := &Calculation{
		Result:      valueFromProto(resp.Result),
		Standing:    standingFromProto(resp.Engine, resp.Strength, resp.Bounds),
		Diagnostics: diagnostics,
	}
	for _, output := range resp.Outputs {
		out.Outputs = append(out.Outputs, CalcOutput{Name: output.Name, Value: valueFromProto(output.Value)})
	}
	return out, nil
}

// verifyOptions reads the options and checks the engine they name against the
// capability it needs.
func (c *client) verifyOptions(ctx context.Context, opts []VerifyOption) (verifyOptions, error) {
	var options verifyOptions
	for _, opt := range opts {
		opt(&options)
	}
	if err := c.requireEngine(ctx, options.engine); err != nil {
		return verifyOptions{}, err
	}
	if err := c.requireQuestion(ctx, options.question); err != nil {
		return verifyOptions{}, err
	}
	if options.hasArguments() {
		if err := c.requireArguments(ctx); err != nil {
			return verifyOptions{}, err
		}
		values := append([]Value(nil), options.positional...)
		for _, arg := range options.named {
			values = append(values, arg.value)
		}
		if err := c.requireValueCapabilities(ctx, values...); err != nil {
			return verifyOptions{}, err
		}
	}
	return options, nil
}

// verifyArguments is the request's argument bindings as sent, rationals fitted
// to the service as a case's are.
func (c *client) verifyArguments(ctx context.Context, options *verifyOptions) ([]*pb.Value, map[string]*pb.Value, error) {
	var positional []*pb.Value
	for _, argument := range options.positional {
		sent, err := valueToProto(argument)
		if err != nil {
			return nil, nil, err
		}
		positional = append(positional, sent)
	}
	var named map[string]*pb.Value
	if len(options.named) > 0 {
		named = make(map[string]*pb.Value, len(options.named))
		for _, argument := range options.named {
			sent, err := valueToProto(argument.value)
			if err != nil {
				return nil, nil, err
			}
			named[argument.name] = sent
		}
	}
	if err := c.fitRationals(ctx, append(slices.Clone(positional), slices.Collect(maps.Values(named))...)...); err != nil {
		return nil, nil, err
	}
	return positional, named, nil
}

// questionField is the question as sent: empty for evaluate, which every
// service reads as such.
func questionField(question string) string {
	if question == QuestionEvaluate {
		return ""
	}
	return question
}

// requireQuestion refuses to send a question other than evaluate to a service
// without the verification_questions capability, which would answer an
// evaluation rather than refuse it.
func (c *client) requireQuestion(ctx context.Context, question string) error {
	if questionField(question) == "" {
		return nil
	}
	info, err := c.serverInfo(ctx)
	if err != nil {
		return err
	}
	if !info.Has(CapabilityVerificationQuestions) {
		return &StatusError{
			Code:    CodeUnimplemented,
			Message: fmt.Sprintf("capability %q is unavailable", CapabilityVerificationQuestions),
		}
	}
	return nil
}

// requireArguments refuses to send argument bindings to a service without the
// verification_arguments capability, which would check the unbound parameters
// rather than refuse.
func (c *client) requireArguments(ctx context.Context) error {
	info, err := c.serverInfo(ctx)
	if err != nil {
		return err
	}
	if !info.Has(CapabilityVerificationArguments) {
		return &StatusError{
			Code:    CodeUnimplemented,
			Message: fmt.Sprintf("capability %q is unavailable", CapabilityVerificationArguments),
		}
	}
	return nil
}

// verification builds the answer a constraint or requirement verification gives.
// A request that could not be answered at all is a failure, while a condition
// that could not be evaluated is an undecided verdict.
func verification(
	op string,
	verdict *pb.Verdict,
	instances []*pb.Instance,
	failure string,
	reason Reason,
	diags []*pb.Diagnostic,
) (*Verification, error) {
	diagnostics := diagnosticsFromProto(diags)
	if failure != "" {
		return nil, &VerifyError{
			FailureError: FailureError{Op: op, Message: failure, Diagnostics: diagnostics},
			Reason:       reason,
		}
	}
	return &Verification{
		Verdict:     verdictFromProto(verdict),
		Instances:   instancesFromProto(instances),
		Diagnostics: diagnostics,
	}, nil
}

func verdictFromProto(verdict *pb.Verdict) *Verdict {
	if verdict == nil {
		return nil
	}
	return &Verdict{
		Kind:           verdict.Kind,
		ElementID:      verdict.ElementId,
		Element:        verdict.Element,
		Holds:          verdict.Holds,
		Condition:      verdict.Condition,
		InstanceID:     verdict.InstanceId,
		InstanceTypeID: verdict.InstanceTypeId,
		Error:          verdict.Error,
		Reason:         Reason(verdict.FailureReason),
		RequirementID:  verdict.RequirementId,
		InstancePath:   verdict.InstancePath,
		Question:       verdict.Question,
		Status:         verdict.Status,
		Witness:        witnessFromProto(verdict.Witness),
		Notes:          notesFromProto(verdict.Notes),
		Standing:       standingFromProto(verdict.Engine, verdict.Strength, verdict.Bounds),
	}
}

// VerdictNote is one assumption or omission behind a Verdict, worded as every
// surface reports it.
type VerdictNote struct {
	// Kind is NoteAssumedOne or NoteUncovered.
	Kind string
	// Subject names the feature the note is about, as the report quotes it.
	Subject string
	// Text is the note as a sentence.
	Text string
}

// Note kinds, as the service spells them.
const (
	// NoteAssumedOne marks a feature read as holding one value or object while
	// only the default `0..*` multiplicity governs it.
	NoteAssumedOne = "assumed_one"
	// NoteUncovered marks an object-holding feature whose own assertions the
	// question does not state.
	NoteUncovered = "uncovered"
)

func notesFromProto(notes []*pb.VerdictNote) []VerdictNote {
	if len(notes) == 0 {
		return nil
	}
	out := make([]VerdictNote, 0, len(notes))
	for _, n := range notes {
		out = append(out, VerdictNote{Kind: n.Kind, Subject: n.Subject, Text: n.Text})
	}
	return out
}

func witnessFromProto(witness []*pb.WitnessAssignment) []WitnessAssignment {
	if len(witness) == 0 {
		return nil
	}
	out := make([]WitnessAssignment, 0, len(witness))
	for _, assignment := range witness {
		if assignment == nil {
			continue
		}
		out = append(out, WitnessAssignment{
			Feature: assignment.Feature,
			Value:   valueFromProto(assignment.Value),
			Unit:    assignment.Unit,
			Exact:   assignment.Exact,
		})
	}
	return out
}

func verificationVerdictsFromProto(verdicts []*pb.VerificationVerdict) []VerificationVerdict {
	if len(verdicts) == 0 {
		return nil
	}
	out := make([]VerificationVerdict, 0, len(verdicts))
	for _, verdict := range verdicts {
		if verdict == nil {
			continue
		}
		out = append(out, VerificationVerdict{
			CaseID:         verdict.CaseId,
			Kind:           VerdictKind(verdict.Kind),
			Detail:         verdict.Detail,
			Subcase:        verdict.Subcase,
			RequirementID:  verdict.RequirementId,
			InstanceID:     verdict.InstanceId,
			InstanceTypeID: verdict.InstanceTypeId,
		})
	}
	return out
}

// verificationsOf is the body verdicts of one requirement. A response answering
// several assertions carries the cases of every requirement it covers, so a
// verdict takes only its own; naming no requirement takes none rather than all.
func verificationsOf(verdicts []VerificationVerdict, requirementID string) []VerificationVerdict {
	if requirementID == "" {
		return nil
	}
	var out []VerificationVerdict
	for _, verdict := range verdicts {
		if verdict.RequirementID == requirementID {
			out = append(out, verdict)
		}
	}
	return out
}
