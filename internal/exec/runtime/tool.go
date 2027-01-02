package runtime

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The standard library's AnalysisTooling metadata a tool-computed action carries.
const (
	fqnToolExecution  = "AnalysisTooling::ToolExecution"
	fqnToolVariable   = "AnalysisTooling::ToolVariable"
	fqnSIPackage      = "SI"
	toolExecutionURI  = "uri"
	toolExecutionTool = "toolName"
	toolVariableName  = "name"
)

// ToolCall is one performance or calculation of an action or calc annotated
// ToolExecution, as the external tool sees it: the tool and URI the metadata names,
// the inputs read from the run keyed by their ToolVariable names, and the outputs
// the tool is to answer.
type ToolCall struct {
	// Action is the annotated action or calc the tool computes.
	Action   *symbols.Symbol
	ToolName string
	URI      string
	Inputs   []ToolInput
	Outputs  []ToolOutput

	ctx   *Context
	scope *symbols.Scope
}

// ToolInput is one `in` or `inout` parameter's value, under its ToolVariable name.
type ToolInput struct {
	Variable  string
	Parameter string
	Value     ToolValue
}

// ToolOutput is one `out` or `inout` parameter the tool answers, under its ToolVariable name.
type ToolOutput struct {
	Variable  string
	Parameter string
	// Declared is the parameter's declaration, whose unit the tool's answer is converted to.
	Declared *symbols.Symbol
}

// Context is the context the call's performance runs in, nil for a call built outside one.
func (c *ToolCall) Context() *Context {
	return c.ctx
}

// ToolValue is one value as the tool protocol carries it: a number or truth in Value, or a
// string in Text when Value is invalid, and for a quantity the unit expression it is measured in.
// A non-nil Items makes the value a sequence: each item is a scalar (its own Value/Text, Unit
// empty — the sequence's Unit is shared by every item); an empty sequence is a non-nil empty
// slice. Readers always allocate Items non-nil.
type ToolValue struct {
	Value    semantics.Value
	Text     string
	Unit     string
	Items    []ToolValue
	Enum     *ToolEnumLiteral // non-nil for an enumeration literal; Value, Text and Unit empty
	Instance *ToolInstance    // non-nil for an object; Value, Text and Unit empty
}

// ToolInstanceDepth bounds how deep an object sent to a tool carries the objects it holds:
// one held below this many levels is sent Truncated.
const ToolInstanceDepth = 8

// ToolInstance is an object as the protocol carries it into a tool: its identity within the
// call, its type's qualified name and the values of the features its model declares.
type ToolInstance struct {
	ID        int64
	TypeID    string
	Features  []ToolFeature // in name order
	Omitted   []string      // the features whose values the protocol does not carry
	Reference bool          // repeats an object the same input carried in full; no features
	Truncated bool          // lies past ToolInstanceDepth; no features
}

// ToolFeature is one feature value of a ToolInstance.
type ToolFeature struct {
	Name  string
	Value ToolValue
}

// ToolEnumLiteral is an enumeration literal as the protocol carries it: LiteralID, its
// qualified name, is its identity, beside its enumeration's and its own name.
type ToolEnumLiteral struct {
	LiteralID     string
	EnumerationID string
	Name          string
}

// ToolAnswer is what one invocation established: the values bound to the call's outputs by
// parameter name, and whether an earlier invocation with equal inputs answered differently.
type ToolAnswer struct {
	Outputs  map[string]Value
	Diverged bool
}

// ToolRunner runs the tool a ToolExecution names for one performance or calculation,
// binding the tool's outputs through ToolCall.Bind. A context with no runner attached
// refuses every tool-computed action or calc as not registered.
type ToolRunner interface {
	RunTool(call *ToolCall) (ToolAnswer, error)
}

// errToolNotRegistered is the typed error for a ToolExecution naming a tool no manifest entry registers.
var errToolNotRegistered = errors.New("tool is not registered")

// ErrToolDryRun is the error a dry run stops the performance with at its first
// tool call; it passes through unchanged.
var ErrToolDryRun = errors.New("tool dry run")

// ToolNotRegisteredError reports the tool a performance named and nothing answers to.
type ToolNotRegisteredError struct {
	Tool string
}

// Error is the refusal, naming the environment variable that registers tools.
func (e *ToolNotRegisteredError) Error() string {
	return fmt.Sprintf("tool '%s' is not registered; set OPENSYSML_TOOLS", e.Tool)
}

// Is matches errToolNotRegistered.
func (e *ToolNotRegisteredError) Is(target error) bool { return target == errToolNotRegistered }

// ErrTool is the typed error every failure of a tool invocation unwraps to.
var ErrTool = errors.New("tool failed")

// ToolErrorKind is what failed in one tool invocation.
type ToolErrorKind int

const (
	// ToolProcessFailed is a process that could not be started or exited non-zero.
	ToolProcessFailed ToolErrorKind = iota
	// ToolMalformed is a reply that is not one JSON object of the protocol, or a value in it
	// the receiving parameter cannot read.
	ToolMalformed
	// ToolMissingOutput is an `out` parameter the reply gave no value for.
	ToolMissingOutput
	// ToolUnknownOutput is a reply value no ToolVariable of the action receives.
	ToolUnknownOutput
	// ToolTimeout is a process that outlived OPENSYSML_TOOL_TIMEOUT.
	ToolTimeout
	// ToolRefused is a reply carrying the tool's own error message.
	ToolRefused
	// ToolUnsentInput is an input the protocol carries no value of.
	ToolUnsentInput
	// toolAmbiguousVariable is a ToolVariable name two parameters of the action carry.
	toolAmbiguousVariable
)

// String names the kind as the error spells it.
func (k ToolErrorKind) String() string {
	switch k {
	case ToolProcessFailed:
		return "process failed"
	case ToolMalformed:
		return "malformed output"
	case ToolMissingOutput:
		return "missing output"
	case ToolUnknownOutput:
		return "unknown output"
	case ToolTimeout:
		return "timeout"
	case ToolRefused:
		return "tool error"
	case ToolUnsentInput:
		return "input not carried"
	case toolAmbiguousVariable:
		return "ambiguous variable"
	}
	return "unknown failure"
}

// ToolError reports one tool invocation's failure: the tool, what failed, and the detail.
type ToolError struct {
	Tool   string
	Kind   ToolErrorKind
	Detail string
}

// Error names the tool, the kind and the detail.
func (e *ToolError) Error() string {
	return fmt.Sprintf("tool '%s': %s: %s", e.Tool, e.Kind, e.Detail)
}

// Is matches ErrTool.
func (e *ToolError) Is(target error) bool { return target == ErrTool }

// ToolDivergenceCode is the diagnostic code of a ToolDivergence note.
const ToolDivergenceCode = "tool-divergence"

// ToolDivergence is a tool answering two performances or calculations with equal inputs
// differently: the outcome table over it is not reproducible, and the run says so without changing.
type ToolDivergence struct {
	Tool   string
	Action string
	File   string
	Span   source.Span
}

// Describe renders the divergence for a diagnostic.
func (d ToolDivergence) Describe() string {
	return fmt.Sprintf("tool '%s' answered differently for equal inputs at %s", d.Tool, d.Action)
}

// String is the trace line the divergence is recorded as.
func (d ToolDivergence) String() string {
	return "tool divergence: " + d.Describe()
}

// Location is the annotated action's or calc's declaration.
func (d ToolDivergence) Location() (string, source.Span) {
	return d.File, d.Span
}

// Diagnostic is the divergence as a finding about the run, a warning since the
// results resting on the tool are not reproducible.
func (d ToolDivergence) Diagnostic() diag.Diagnostic {
	return diag.Diagnostic{
		Severity: diag.SeverityWarning,
		Span:     d.Span,
		Message:  d.Describe(),
		Code:     ToolDivergenceCode,
		Source:   "runtime",
	}
}

// SetToolRunner attaches the runner tool-computed actions and calcs of this
// context's runs invoke.
func (ctx *Context) SetToolRunner(runner ToolRunner) {
	ctx.tools = runner
}

// ToolRunner is the runner attached, nil when none is.
func (ctx *Context) ToolRunner() ToolRunner {
	return ctx.tools
}

// toolExecution is the ToolExecution an action or calc carries, as its performances
// read it: the tool and URI its bindings state, and the element or supertype annotated.
type toolExecution struct {
	tool, uri string
	on        *symbols.Symbol
}

// toolExecutionOf reads the ToolExecution annotating an action or calc, or the
// definition it is typed by. Nil for one carrying none; an annotation is one
// whatever its toolName.
func (ctx *Context) toolExecutionOf(action *symbols.Symbol) (*toolExecution, error) {
	if ctx.model == nil || action == nil {
		return nil, nil
	}
	if held, ok := ctx.model.toolExecutions[action]; ok {
		return held, nil
	}
	inst, typ, on, err := ctx.annotationObject(action, fqnToolExecution)
	if err != nil {
		return nil, err
	}
	var held *toolExecution
	if inst != nil {
		held = &toolExecution{on: on}
		if held.tool, err = ctx.metadataString(inst, typ, toolExecutionTool); err != nil {
			return nil, err
		}
		if held.uri, err = ctx.metadataString(inst, typ, toolExecutionURI); err != nil {
			return nil, err
		}
	}
	ctx.model.toolExecutions[action] = held
	return held, nil
}

// toolVariableOf reads the ToolVariable annotating a parameter, or one it redefines: the
// name the tool calls it. False for a parameter carrying none.
func (ctx *Context) toolVariableOf(param *symbols.Symbol) (string, bool, error) {
	inst, typ, _, err := ctx.annotationObject(param, fqnToolVariable)
	if err != nil || inst == nil {
		return "", false, err
	}
	name, err := ctx.metadataString(inst, typ, toolVariableName)
	if err != nil {
		return "", false, err
	}
	return name, true, nil
}

// annotationObject is the object of the first annotation of the library metadata type fqn
// on an element, else on its supertypes nearest first, with the annotation's type and the
// element carrying it; nil when none does.
func (ctx *Context) annotationObject(element *symbols.Symbol, fqn string) (*Instance, *symbols.Symbol, *symbols.Symbol, error) {
	elements := append([]*symbols.Symbol{element}, ctx.model.semantics.AllSupertypes(element)...)
	for _, sym := range elements {
		for i, annotation := range ctx.model.semantics.ElementMetadataOf(sym) {
			if !ctx.metadataIs(annotation.Type, fqn) {
				continue
			}
			inst, err := ctx.metadataObject(sym, i, annotation)
			if err != nil {
				return nil, nil, nil, err
			}
			return inst, annotation.Type, sym, nil
		}
	}
	return nil, nil, nil, nil
}

// metadataIs reports whether a metadata type is, or specializes, the library type named.
func (ctx *Context) metadataIs(typ *symbols.Symbol, fqn string) bool {
	if typ == nil {
		return false
	}
	if symbols.FQNOf(typ) == fqn {
		return true
	}
	for _, super := range ctx.model.semantics.AllSupertypes(typ) {
		if symbols.FQNOf(super) == fqn {
			return true
		}
	}
	return false
}

// metadataObject is the object one annotation of an element denotes, as `.metadata` reads it.
func (ctx *Context) metadataObject(element *symbols.Symbol, index int, annotation semantics.ElementMetadata) (*Instance, error) {
	val, err := NewEvalContextIn(ctx, element.OwnerScope, nil).metadataInstance(metadataAnnotation{element: element, index: index}, annotation)
	if err != nil {
		return nil, err
	}
	id, ok := val.Object()
	if !ok {
		return nil, fmt.Errorf("%w: metadata %s denotes no object", ErrTypeMismatch, ctx.QualifiedName(annotation.Type))
	}
	inst, live := ctx.instances[id]
	if !live || inst == nil {
		return nil, fmt.Errorf("%w: metadata %s denotes no object", ErrTypeMismatch, ctx.QualifiedName(annotation.Type))
	}
	return inst, nil
}

// metadataString reads the string a metadata object's feature holds; one holding no string
// is a type mismatch, since the tool protocol has nothing else to pass through.
func (ctx *Context) metadataString(inst *Instance, typ *symbols.Symbol, feature string) (string, error) {
	fv, err := inst.GetFeatureValue(ctx, feature)
	if err != nil {
		return "", fmt.Errorf("metadata %s: %s: %w", ctx.QualifiedName(typ), feature, err)
	}
	held := fv.Value
	if held.Kind != ValString {
		return "", fmt.Errorf("%w: metadata %s: %s holds %s, not a String",
			ErrTypeMismatch, ctx.QualifiedName(typ), feature, DescribeValue(held))
	}
	return held.Str(), nil
}

// performByTool performs an action a ToolExecution annotates: its inputs are bound as any
// performance's are, the tool the metadata names is invoked once with them, and its outputs
// stand as the action's; the action's own flow is never run.
func (e *ActionExecutor) performByTool(execution *toolExecution) error {
	defer e.ctx.beginExecutorRun(&e.driven)()
	tool := execution.tool
	// An annotation naming no tool names none registered; the body never stands in.
	if tool == "" {
		return &ToolNotRegisteredError{Tool: tool}
	}
	if err := e.checkResultParameters(); err != nil {
		return err
	}
	e.ctx.beginPerformanceLife(e.occurrence, e.ctx.newActivation())
	defer e.ctx.endPerformanceLife(e.occurrence)
	if err := e.bindInputs(); err != nil {
		return err
	}
	call, err := e.toolCall(execution)
	if err != nil {
		return err
	}
	if e.ctx.tools == nil {
		return &ToolNotRegisteredError{Tool: tool}
	}
	answer, err := e.ctx.tools.RunTool(call)
	if err != nil {
		return err
	}
	if err := e.setFrameFeatures(e.root, answer.Outputs); err != nil {
		return err
	}
	if answer.Diverged {
		e.ctx.note(ToolDivergence{
			Tool:   tool,
			Action: e.ctx.QualifiedName(execution.on),
			File:   execution.on.DocName,
			Span:   execution.on.DeclSpan,
		})
	}
	e.state = StateCompleted
	e.ctx.unregisterActionExecutor(e)
	return e.ctx.endedWhole(&e.driven)
}

// toolCall is the performance as the tool sees it: of the action performed, every `in`/`inout`
// parameter carrying a ToolVariable is an input, every `out`/`inout` one an output. An unbound
// input is errUnboundParameter unless optional, which the call omits; a ToolVariable name two
// parameters carry is a ToolError, since the protocol keys by it. The declaration the tool
// binds (e.action) names and types each parameter, and the performance holds it under that name.
func (e *ActionExecutor) toolCall(execution *toolExecution) (*ToolCall, error) {
	tool := execution.tool
	call := &ToolCall{Action: execution.on, ToolName: tool, URI: execution.uri, ctx: e.ctx, scope: e.root.scope}
	namedBy := make(map[string]string)
	for _, param := range e.ctx.model.semantics.BehaviorParametersOf(e.action) {
		if param.Symbol == nil || !param.Symbol.Named() {
			continue
		}
		variable, named, err := e.ctx.toolVariableOf(param.Symbol)
		if err != nil {
			return nil, err
		}
		if !named {
			continue
		}
		if other, taken := namedBy[variable]; taken {
			return nil, &ToolError{Tool: tool, Kind: toolAmbiguousVariable,
				Detail: fmt.Sprintf("%s names both %s and %s of %s", variable, other, param.Symbol.Name, SymbolText(e.performed))}
		}
		namedBy[variable] = param.Symbol.Name
		name := param.Symbol.Name
		direction := lower.DirectionOf(param.Direction)
		reads := direction == program.DirIn || direction == program.DirInOut
		writes := direction == program.DirOut || direction == program.DirInOut
		if reads {
			held, bound, err := e.ctx.readBodyValue(e.root.cells, e.root.data, e.root.key(name))
			if err != nil {
				return nil, err
			}
			if !bound && !e.ctx.model.semantics.OptionalParameter(param.Symbol) {
				return nil, fmt.Errorf("%w: action %s: input parameter %s is bound by no argument",
					errUnboundParameter, SymbolText(e.performed), name)
			}
			if bound {
				sent, err := e.ctx.toolInput(tool, param.Symbol, held)
				if err != nil {
					return nil, err
				}
				call.Inputs = append(call.Inputs, ToolInput{Variable: variable, Parameter: name, Value: sent})
			}
		}
		if writes {
			call.Outputs = append(call.Outputs, ToolOutput{Variable: variable, Parameter: name, Declared: param.Symbol})
		}
	}
	sort.Slice(call.Inputs, func(i, j int) bool { return call.Inputs[i].Variable < call.Inputs[j].Variable })
	sort.Slice(call.Outputs, func(i, j int) bool { return call.Outputs[i].Variable < call.Outputs[j].Variable })
	return call, nil
}

// toolPerformance is the declaration a tool binds for a performance of performed, of callee:
// performed where it or a supertype carries the ToolExecution, else callee where it does; nil without one.
func (ctx *Context) toolPerformance(performed, callee *symbols.Symbol) (*symbols.Symbol, *toolExecution, error) {
	tool, err := ctx.toolExecutionOf(performed)
	if err != nil {
		return nil, nil, err
	}
	if tool != nil {
		return performed, tool, nil
	}
	if performed != callee {
		if tool, err = ctx.toolExecutionOf(callee); err != nil {
			return nil, nil, err
		}
		if tool != nil {
			return callee, tool, nil
		}
	}
	return nil, nil, nil
}

// performanceBody is the selected lowered flow for a performance, or a tool's action interface.
func (ctx *Context) performanceBody(performed, callee *symbols.Symbol) (*symbols.Symbol, *toolExecution, *lower.ActionGraph, error) {
	held, tool, err := ctx.toolPerformance(performed, callee)
	if err != nil {
		return nil, nil, nil, err
	}
	if tool != nil {
		graph, err := ctx.model.actionInterface(held)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("lower action interface: %w", err)
		}
		return held, tool, graph, nil
	}
	body, graph, err := ctx.actionBodyGraph(callee)
	if err != nil {
		return nil, nil, nil, err
	}
	return body, nil, graph, nil
}

// performanceInterface is the declaration whose parameters a performance of performed, of
// callee, takes and binds arguments by: the tool's under a tool, else callee.
func (ctx *Context) performanceInterface(performed, callee *symbols.Symbol) (*symbols.Symbol, error) {
	held, tool, err := ctx.toolPerformance(performed, callee)
	if err != nil {
		return nil, err
	}
	if tool != nil {
		return held, nil
	}
	return callee, nil
}

// performanceParameters are the parameters of performanceInterface(performed, callee).
func (ctx *Context) performanceParameters(performed, callee *symbols.Symbol) ([]actionParameter, error) {
	held, err := ctx.performanceInterface(performed, callee)
	if err != nil {
		return nil, err
	}
	return ctx.actionParametersOf(held), nil
}

// toolInput is one parameter's value as the protocol carries it (see ToolValue); a
// one-element collection is sent as its element, several as Items.
func (ctx *Context) toolInput(tool string, param *symbols.Symbol, held Value) (ToolValue, error) {
	held = soleElement(held)
	snapshot := &toolSnapshot{ctx: ctx, sent: map[int64]bool{}}
	v, ok, err := toolValueOf(held, snapshot)
	if err != nil {
		return ToolValue{}, &ToolError{Tool: tool, Kind: ToolUnsentInput, Detail: fmt.Sprintf("%s: %v", param.Name, err)}
	}
	if ok {
		return v, nil
	}
	return ToolValue{}, &ToolError{Tool: tool, Kind: ToolUnsentInput,
		Detail: fmt.Sprintf("%s holds %s, which the protocol does not carry", param.Name, DescribeValue(held))}
}

// toolSnapshot carries the objects of one input: which it has sent in full already, and
// how deep below the input's own value the object being read lies.
type toolSnapshot struct {
	ctx   *Context
	sent  map[int64]bool
	depth int
	// probing reads no object: it answers whether a value is carried before any is sent.
	probing bool
}

// carries reports whether a feature's value is carried, reading none of the objects it
// holds: one is marked sent only under a feature that is sent.
func (s *toolSnapshot) carries(held Value) (bool, error) {
	_, carried, err := toolValueOf(held, &toolSnapshot{ctx: s.ctx, depth: s.depth, probing: true})
	return carried, err
}

// spelled reports whether an object's feature can hold v: only JSON carries an object,
// and a JSON number is a finite decimal.
func (s *toolSnapshot) spelled(v semantics.Value) bool {
	if s == nil || s.depth == 0 {
		return true
	}
	switch v.Kind {
	case semantics.ValRational:
		return !strings.Contains(v.FormatRational(), "/")
	case semantics.ValReal:
		return !math.IsInf(v.Real, 0) && !math.IsNaN(v.Real)
	}
	return true
}

// instance is the object id as the protocol carries it: in full the first time, by
// reference after, and without its features past ToolInstanceDepth.
func (s *toolSnapshot) instance(id int64) (ToolValue, error) {
	if s.probing {
		return ToolValue{Instance: &ToolInstance{ID: id}}, nil
	}
	if s.sent[id] {
		return ToolValue{Instance: &ToolInstance{ID: id, Reference: true}}, nil
	}
	inst, ok := s.ctx.getInstance(id)
	if !ok {
		return ToolValue{}, fmt.Errorf("object %d is no longer held by the run", id)
	}
	out := &ToolInstance{ID: id, TypeID: symbols.FQNOf(inst.Type)}
	if s.depth >= ToolInstanceDepth {
		out.Truncated = true
		return ToolValue{Instance: out}, nil
	}
	// The element budget bounds the objects of one input too, nested collections together.
	if int64(len(s.sent)) >= s.ctx.maxElements {
		return ToolValue{}, fmt.Errorf("sending more than %d objects: %w (raise %s to allow more)",
			s.ctx.maxElements, ErrElementLimitExceeded, MaxElementsEnvVar)
	}
	s.sent[id] = true
	s.depth++
	defer func() { s.depth-- }()
	// Name order, since reading a feature materializes the object it holds and so decides its id.
	for _, name := range slices.Sorted(maps.Keys(inst.FeatureValues)) {
		if fv := inst.FeatureValues[name]; fv.Feature == nil || s.ctx.libraryDeclared(fv.Feature.Symbol) {
			continue
		}
		fv, err := inst.GetFeatureValue(s.ctx, name)
		if err != nil {
			return ToolValue{}, fmt.Errorf("reading %s of %s: %w", name, out.TypeID, err)
		}
		held := fv.Value
		if !fv.Feature.Scalar() {
			held = fv.Values
		}
		if !fv.Materialized || held.Kind == ValInvalid || held.Kind == ValNull {
			continue
		}
		if s.unvalued(held, fv) {
			continue
		}
		carried, err := s.carries(held)
		if err != nil {
			return ToolValue{}, err
		}
		if !carried {
			out.Omitted = append(out.Omitted, name)
			continue
		}
		value, _, err := toolValueOf(held, s)
		if err != nil {
			return ToolValue{}, err
		}
		out.Features = append(out.Features, ToolFeature{Name: name, Value: value})
	}
	return ToolValue{Instance: out}, nil
}

// unvalued reports a feature nothing gave a value: the object of a library type that
// stands for it by multiplicity alone.
func (s *toolSnapshot) unvalued(held Value, fv *FeatureValue) bool {
	id, ok := held.Object()
	if !ok || !fv.Assumed && fv.Written {
		return false
	}
	inst, ok := s.ctx.getInstance(id)
	return ok && s.ctx.libraryDeclared(inst.Type)
}

// ToolValueOf is a value as the tool protocol carries it; false for one it does not carry,
// which here includes an object: only a tool's input reads one.
func ToolValueOf(held Value) (ToolValue, bool) {
	v, ok, _ := toolValueOf(held, nil)
	return v, ok
}

// toolValueOf is ToolValueOf reading an object through snapshot, when there is one.
func toolValueOf(held Value, snapshot *toolSnapshot) (ToolValue, bool, error) {
	switch held.Kind {
	case ValInstance:
		if snapshot == nil {
			break
		}
		v, err := snapshot.instance(held.Instance)
		return v, err == nil, err
	case ValConst:
		if held.Const.Kind == semantics.ValInvalid || held.Const.Kind == semantics.ValInfinity || !snapshot.spelled(held.Const) {
			break
		}
		return ToolValue{Value: held.Const}, true, nil
	case ValString:
		return ToolValue{Text: held.Str()}, true, nil
	case ValEnumLiteral:
		lit := held.Literal()
		if lit == nil {
			break
		}
		enum := &ToolEnumLiteral{LiteralID: symbols.FQNOf(lit), Name: lit.Name}
		if owner := semantics.EnumerationOwning(lit); owner != nil {
			enum.EnumerationID = symbols.FQNOf(owner)
		}
		return ToolValue{Enum: enum}, true, nil
	case ValQuantity:
		q := held.Quantity()
		if !snapshot.spelled(q.Num) {
			break
		}
		return ToolValue{Value: q.Num, Unit: q.Unit.Product.ShortSpelling().String()}, true, nil
	case ValSequence:
		// Read through the element budget: a lazily held collection is refused before it is listed.
		var ctx *Context
		if snapshot != nil {
			ctx = snapshot.ctx
		}
		elements, err := ctx.HeldElements(held)
		if err != nil {
			return ToolValue{}, false, err
		}
		items := make([]ToolValue, 0, len(elements))
		shared, sharedSet := "", false
		for _, element := range elements {
			item, ok, err := toolValueOf(element, snapshot)
			if !ok {
				return ToolValue{}, false, err
			}
			if !sharedSet {
				shared, sharedSet = item.Unit, true
			} else if item.Unit != shared {
				shared = ""
			}
			items = append(items, item)
		}
		if shared != "" {
			for i := range items {
				items[i].Unit = ""
			}
		}
		return ToolValue{Unit: shared, Items: items}, true, nil
	}
	return ToolValue{}, false, nil
}

// Bind reads the tool's outputs, keyed by ToolVariable name, as the values of the call's
// output parameters: each quantity converted to its parameter's declared unit. An output
// missing, unknown, or not readable as its parameter's value is a ToolError.
func (c *ToolCall) Bind(outputs map[string]ToolValue) (map[string]Value, error) {
	byVariable := make(map[string]ToolOutput, len(c.Outputs))
	for _, out := range c.Outputs {
		byVariable[out.Variable] = out
	}
	var unknown []string
	for variable := range outputs {
		if _, ok := byVariable[variable]; !ok {
			unknown = append(unknown, variable)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, &ToolError{Tool: c.ToolName, Kind: ToolUnknownOutput,
			Detail: fmt.Sprintf("%s: no ToolVariable of %s receives it", strings.Join(unknown, ", "), SymbolText(c.Action))}
	}
	bound := make(map[string]Value, len(c.Outputs))
	for _, out := range c.Outputs {
		answered, ok := outputs[out.Variable]
		if !ok {
			return nil, &ToolError{Tool: c.ToolName, Kind: ToolMissingOutput,
				Detail: fmt.Sprintf("%s (%s of %s) was not answered", out.Variable, out.Parameter, SymbolText(c.Action))}
		}
		value, err := c.ctx.toolOutput(c.scope, c.ToolName, out, answered)
		if err != nil {
			return nil, err
		}
		bound[out.Parameter] = value
	}
	return bound, nil
}

// ConvertInput expresses an input's number in the unit spelled: from is the unit
// the value was sent in, to the unit the tool answers in. The units must share a
// dimension, and the call must run under a context to read unit expressions.
func (c *ToolCall) ConvertInput(in ToolInput, unit string) (semantics.Value, error) {
	fault := func(err error) error {
		return &ToolError{Tool: c.ToolName, Kind: ToolUnsentInput,
			Detail: fmt.Sprintf("%s (%s): %v", in.Variable, in.Parameter, err)}
	}
	if c.ctx == nil {
		return semantics.Value{}, fault(errors.New("the call has no context to read units in"))
	}
	if !in.Value.Value.IsNumeric() {
		return semantics.Value{}, fault(fmt.Errorf("%s is not a number", DescribeValue(Value{Kind: ValConst, Const: in.Value.Value})))
	}
	from, err := c.ctx.UnitOf(c.scope, in.Value.Unit)
	if err != nil {
		return semantics.Value{}, fault(err)
	}
	to, err := c.ctx.UnitOf(c.scope, unit)
	if err != nil {
		return semantics.Value{}, fault(err)
	}
	converted, err := semantics.ConvertQuantity(Quantity{Num: in.Value.Value, Unit: from}, to)
	if err != nil {
		return semantics.Value{}, fault(fmt.Errorf("%s does not measure %s: %v", in.Value.Unit, unit, err))
	}
	return converted.Num, nil
}

// toolOutput reads one answered value as the parameter's, the unit spellings read in
// scope: a string or bare number as is,
// a quantity converted to the coherent unit of the parameter's declared quantity kind,
// spelt as the declared type prefers; a sequence answer binds each item likewise under the
// shared unit. A unit is refused unless the parameter is a quantity, a sequence answered to
// a single-valued parameter or a scalar to a multi-valued one is malformed, and a value the
// parameter's declaration cannot hold — count included — is malformed.
func (ctx *Context) toolOutput(scope *symbols.Scope, tool string, out ToolOutput, answered ToolValue) (Value, error) {
	malformed := func(format string, args ...any) error {
		return &ToolError{Tool: tool, Kind: ToolMalformed,
			Detail: out.Variable + ": " + fmt.Sprintf(format, args...)}
	}
	target := ctx.writeTargetOf(out.Declared, out.Parameter)
	mult := target.mult
	var value Value
	if answered.Items != nil {
		if mult.AtMostOne() {
			return Value{}, malformed("%d values answered but %s holds at most one value (multiplicity %s)", len(answered.Items), out.Parameter, mult.Text())
		}
		if len(answered.Items) == 0 && answered.Unit != "" {
			// An empty sequence has no element to carry the unit: it is
			// measured in the parameter's coherent unit itself.
			from, to, err := ctx.toolMeasuredUnits(scope, malformed, out, answered.Unit)
			if err != nil {
				return Value{}, err
			}
			// The unit is the only thing to check: a zero magnitude meets the
			// same commensurability refusal an answered element would.
			if _, err := semantics.ConvertQuantity(Quantity{Num: semantics.Value{Kind: semantics.ValReal}, Unit: from}, to); err != nil {
				return Value{}, malformed("%s does not measure %s: %v", answered.Unit, out.Parameter, err)
			}
			value = newEmptySequenceOf(to)
		} else {
			elements := make([]Value, 0, len(answered.Items))
			for i, item := range answered.Items {
				item.Unit = answered.Unit
				// Items are named by their zero-based index, as JSON pointer indices are.
				itemErr := func(format string, args ...any) error {
					return malformed("element %d: "+format, append([]any{i}, args...)...)
				}
				element, err := ctx.toolOutputValue(scope, itemErr, out, item)
				if err != nil {
					return Value{}, err
				}
				elements = append(elements, element)
			}
			var err error
			value, err = ctx.newSequence(elements)
			if err != nil {
				return Value{}, err
			}
		}
	} else {
		if !mult.AtMostOne() {
			return Value{}, malformed("one value answered but %s holds a sequence (multiplicity %s)", out.Parameter, mult.Text())
		}
		var err error
		value, err = ctx.toolOutputValue(scope, malformed, out, answered)
		if err != nil {
			return Value{}, err
		}
	}
	if err := ctx.checkWrite(ctx.protocolScope(scope), out.Parameter, target, &value); err != nil {
		return Value{}, malformed("%v", err)
	}
	return value, nil
}

// protocolScope is the scope a tool's literals are typed in: the scalar library's, since a
// JSON number, boolean or string is its Integer, Real, Boolean or String whatever the model imports.
func (ctx *Context) protocolScope(fallback *symbols.Scope) *symbols.Scope {
	if pkg := ctx.librarySymbol(scalarValuesPackageFQN); pkg != nil && pkg.Scope != nil {
		return pkg.Scope
	}
	return fallback
}

// toolOutputValue converts one answered value to the run's, by its unit and the
// parameter's declared quantity kind; malformed builds the refusal of one that cannot be.
func (ctx *Context) toolOutputValue(scope *symbols.Scope, malformed func(string, ...any) error, out ToolOutput, answered ToolValue) (Value, error) {
	if answered.Enum != nil {
		if answered.Unit != "" {
			return Value{}, malformed("enumeration literal %s is measured in %s", answered.Enum.LiteralID, answered.Unit)
		}
		val, err := ctx.ToolLiteralValue(answered.Enum)
		if err != nil {
			return Value{}, malformed("%v", err)
		}
		return val, nil
	}
	if answered.Value.Kind == semantics.ValInvalid {
		if answered.Unit != "" {
			return Value{}, malformed("text %q is measured in %s", answered.Text, answered.Unit)
		}
		if lit := ctx.toolLiteralNamed(out.Declared, answered.Text); lit != nil {
			val, _, err := ctx.EnumerationLiteralValue(lit)
			return val, err
		}
		return NewStringValue(answered.Text), nil
	}
	if answered.Unit == "" {
		return Value{Kind: ValConst, Const: answered.Value}, nil
	}
	if !answered.Value.IsNumeric() {
		return Value{}, malformed("a truth is measured in %s", answered.Unit)
	}
	from, to, err := ctx.toolMeasuredUnits(scope, malformed, out, answered.Unit)
	if err != nil {
		return Value{}, err
	}
	converted, err := semantics.ConvertQuantity(Quantity{Num: answered.Value, Unit: from}, to)
	if err != nil {
		return Value{}, malformed("%s does not measure %s: %v", answered.Unit, out.Parameter, err)
	}
	return quantityResult(converted, nil)
}

// ToolLiteralValue resolves a carried enumeration literal by its identity: the model's own
// declaration of that qualified name, which the carried enumeration must agree with.
func (ctx *Context) ToolLiteralValue(carried *ToolEnumLiteral) (Value, error) {
	if carried.LiteralID == "" {
		return Value{}, errors.New("an enumeration literal names no literalId")
	}
	for _, sym := range ctx.model.resolver.Index().LookupReported(carried.LiteralID) {
		owner := semantics.EnumerationOwning(sym)
		if owner == nil {
			continue
		}
		if fqn := symbols.FQNOf(owner); carried.EnumerationID != "" && carried.EnumerationID != fqn {
			return Value{}, fmt.Errorf("%s is a literal of %s, not of %s", carried.LiteralID, fqn, carried.EnumerationID)
		}
		val, _, err := ctx.EnumerationLiteralValue(sym)
		return val, err
	}
	return Value{}, fmt.Errorf("%s is not an enumeration literal of this model", carried.LiteralID)
}

// toolLiteralNamed is the one literal of that name the enumerations typing an output
// declare, nil when there is none or more than one.
func (ctx *Context) toolLiteralNamed(declared *symbols.Symbol, name string) *symbols.Symbol {
	var found *symbols.Symbol
	for _, typ := range ctx.model.semantics.FeatureTypes(declared) {
		for _, lit := range ctx.model.semantics.LiteralsOf(typ) {
			if lit == found {
				continue
			}
			// A string that is a literal's own value is that value, as it was before names were read.
			if val, _, err := ctx.EnumerationLiteralValue(lit); err == nil && val.Kind == ValString && val.Str() == name {
				return nil
			}
			if lit.Name != name {
				continue
			}
			if found != nil {
				return nil
			}
			found = lit
		}
	}
	return found
}

// toolMeasuredUnits reads a unit the answer spells and resolves the unit its
// parameter measures in: from is the unit as spelled, to the coherent unit of
// the declared parameter's dimension, or the unit as spelled when the parameter
// declares none but a quantity anyway.
func (ctx *Context) toolMeasuredUnits(scope *symbols.Scope, malformed func(string, ...any) error, out ToolOutput, text string) (from semantics.Unit, to semantics.Unit, err error) {
	unit, err := ctx.UnitOf(scope, text)
	switch {
	case errors.Is(err, errNoExpressionParser):
		return semantics.Unit{}, semantics.Unit{}, err
	case err != nil:
		return semantics.Unit{}, semantics.Unit{}, malformed("%v", err)
	}
	dim, ok := ctx.model.semantics.DimensionOfFeature(out.Declared)
	if !ok {
		if !ctx.quantityTyped(out.Declared) {
			return semantics.Unit{}, semantics.Unit{}, malformed("%s is not a quantity to be measured in %s", out.Parameter, text)
		}
		return unit, unit, nil
	}
	if coherent, ok := ctx.model.semantics.CoherentUnitFor(dim, out.Declared); ok {
		return unit, coherent, nil
	}
	return unit, unit, nil
}

// quantityTyped reports a feature one of whose types is a scalar quantity value type, so it
// holds a measured number; ScalarQuantityValue itself counts, fixing no dimension.
func (ctx *Context) quantityTyped(feature *symbols.Symbol) bool {
	scalar := ctx.librarySymbol(scalarQuantityTypeFQN)
	if scalar == nil {
		return false
	}
	for _, typ := range ctx.model.semantics.FeatureTypes(feature) {
		if ctx.modelConforms(typ, scalar) {
			return true
		}
	}
	return false
}

// toolUnitKey names a unit spelling read in one scope.
type toolUnitKey struct {
	scope *symbols.Scope
	text  string
}

// UnitOf reads a unit spelled as expression text in scope, else in the library's SI
// package, which a nil scope reads alone; the reading is memoized per scope.
func (ctx *Context) UnitOf(scope *symbols.Scope, text string) (semantics.Unit, error) {
	key := toolUnitKey{scope: scope, text: text}
	if unit, ok := ctx.model.toolUnits[key]; ok {
		return unit, nil
	}
	expr, err := ctx.model.readExpression("<tool>", text, scope)
	if err != nil {
		return semantics.Unit{}, err
	}
	if expr == nil {
		return semantics.Unit{}, fmt.Errorf("%q is not a unit expression", text)
	}
	var unit semantics.Unit
	err = fmt.Errorf("%w: no scope reads %s", semantics.ErrNotAUnit, text)
	if scope != nil {
		unit, err = expr.entry.Unit(ctx.model.semantics, scope)
	}
	if errors.Is(err, semantics.ErrNotAUnit) {
		if si := ctx.librarySymbol(fqnSIPackage); si != nil && si.Scope != nil {
			if inSI, _ := ctx.model.readExpression("<tool>", text, si.Scope); inSI != nil {
				if siUnit, siErr := inSI.entry.Unit(ctx.model.semantics, si.Scope); siErr == nil {
					unit, err = siUnit, nil
				}
			}
		}
	}
	if err != nil {
		return semantics.Unit{}, fmt.Errorf("%q is not a unit: %w", text, err)
	}
	ctx.model.toolUnits[key] = unit
	return unit, nil
}
