package analysis

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// ToolEnginePrefix starts the name of every tool engine: `tool:ModelCenter`.
const ToolEnginePrefix = "tool:"

// ToolEngineName is the name of the engine answering for the tool named.
func ToolEngineName(tool string) string { return ToolEnginePrefix + tool }

// ComputeAsk is the invocation a Compute question asks for: one performance of an action
// annotated ToolExecution, as the runtime hands it to the tool.
type ComputeAsk struct {
	Call *runtime.ToolCall
	// used, when set, is told of every tool call an engine ran for the ask, answered or
	// failed, so a run the plan drops still reaches the provenance.
	used func(ToolUse)
}

// Ran reports a tool call's use to the asker, when one listens.
func (a *ComputeAsk) Ran(use ToolUse) {
	if a.used != nil {
		a.used(use)
	}
}

// toolEngine answers Compute questions for one manifest entry by running its executable
// once per invocation, with the protocol below over its standard input and output.
type toolEngine struct {
	entry   ToolEntry
	fault   error
	look    func(ToolEntry) (string, error)
	timeout func() time.Duration
	limit   func() int
}

// NewTool returns the `tool:<name>` engine of a manifest entry. It registers whether or not
// the executable is found and refuses through Covers while it is not. An invocation or reply
// block not yet checked by a manifest load is checked here; a faulty one refuses every question.
func NewTool(entry ToolEntry) External {
	e := toolEngine{entry: entry, look: lookExecutable, timeout: ToolTimeoutFromEnv, limit: OutputLimitFromEnv}
	dir, at := "", e.Name()
	if entry.File != "" {
		dir, at = filepath.Dir(entry.File), entry.File
	}
	if inv := entry.Invocation; inv != nil && inv.compiled == nil {
		checked := *inv
		e.entry.Invocation = &checked
		if err := checkInvocation(&e.entry, dir); err != nil {
			e.fault = &ManifestError{Path: at, Detail: err.Error()}
		}
	}
	if r := entry.Reply; r != nil && r.compiled == nil && e.fault == nil {
		checked := *r
		e.entry.Reply = &checked
		if err := checkReply(&e.entry); err != nil {
			e.fault = &ManifestError{Path: at, Detail: err.Error()}
		}
	}
	return e
}

// Name is `tool:` and the tool's name.
func (e toolEngine) Name() string { return ToolEngineName(e.entry.ToolName) }

// Describe: one process per invocation, whose answer nothing in the build can check.
func (e toolEngine) Describe() Description {
	return Description{
		Questions: []Kind{Compute},
		Process:   fmt.Sprintf("the executable %s of tool '%s'", e.entry.Executable, e.entry.ToolName),
		Bounds:    []string{"tool"},
		Authority: Observed,
	}
}

// Origin is the tool's manifest entry.
func (e toolEngine) Origin() Origin {
	return Origin{Kind: KindTool, Version: e.entry.Version, File: e.entry.File, Command: e.entry.Executable, Exchange: e.entry.Protocol()}
}

// Process names the executable found, with the tool's version, or reports its absence or
// the entry's fault.
func (e toolEngine) Process() (string, error) {
	if e.fault != nil {
		return "", e.fault
	}
	path, err := e.look(e.entry)
	if err != nil {
		return "", &ProcessAbsentError{Engine: e.Name(), Process: e.Describe().Process, Err: err}
	}
	if e.entry.Version != "" {
		return fmt.Sprintf("%s %s at %s", e.entry.ToolName, e.entry.Version, path), nil
	}
	return e.entry.ToolName + " at " + path, nil
}

// Covers takes a Compute question whose call names this tool with variables it accepts,
// when the executable is found.
func (e toolEngine) Covers(_ *Model, q Question) Coverage {
	if q.Kind != Compute {
		return refused(&NotAskedError{Engine: e.Name(), Kind: q.Kind})
	}
	if q.Compute == nil || q.Compute.Call == nil {
		return refused(&MalformedQuestionError{Kind: q.Kind, Missing: "a Compute with a Call"})
	}
	call := q.Compute.Call
	if call.ToolName != e.entry.ToolName {
		return refused(&WrongToolError{Engine: e.Name(), Tool: call.ToolName})
	}
	if unknown := e.unaccepted(call); len(unknown) > 0 {
		return refused(&ToolVariableError{Tool: e.entry.ToolName, Variables: unknown})
	}
	if _, err := e.Process(); err != nil {
		return refused(err)
	}
	return covered
}

// unaccepted is every tool variable the call uses that the manifest entry does not accept.
func (e toolEngine) unaccepted(call *runtime.ToolCall) []string {
	var unknown []string
	seen := make(map[string]bool)
	for _, in := range call.Inputs {
		if !seen[in.Variable] && !e.entry.Accepts(in.Variable) {
			unknown, seen[in.Variable] = append(unknown, in.Variable), true
		}
	}
	for _, out := range call.Outputs {
		if !seen[out.Variable] && !e.entry.Accepts(out.Variable) {
			unknown, seen[out.Variable] = append(unknown, out.Variable), true
		}
	}
	sort.Strings(unknown)
	return unknown
}

// Run invokes the tool once: the call as one JSON object on its standard input, or as the
// entry's invocation block composes it, its one JSON object on standard output bound to the
// call's outputs. Every failure of the process or the protocol is a runtime.ToolError, which
// fails the performance that asked.
func (e toolEngine) Run(ctx context.Context, _ *Model, q Question, _ Budget) (Result, error) {
	if err := ctx.Err(); err != nil {
		return Result{}, err
	}
	if q.Compute == nil || q.Compute.Call == nil {
		return Result{}, &MalformedQuestionError{Kind: q.Kind, Missing: "a Compute with a Call"}
	}
	call := q.Compute.Call
	if e.fault != nil {
		return Result{}, e.fault
	}
	path, err := e.look(e.entry)
	if err != nil {
		return Result{}, &ProcessAbsentError{Engine: e.Name(), Process: e.Describe().Process, Err: err}
	}
	request, err := ToolRequestOf(call)
	if err != nil {
		return Result{}, err
	}
	process := &composed{stdin: request}
	if e.entry.Invocation != nil {
		if process, err = e.entry.Invocation.compose(call, e.entry, request); err != nil {
			return Result{}, err
		}
	}
	use := &ToolUse{Tool: e.entry.ToolName, Version: e.entry.Version, File: e.entry.File,
		Executable: path, Args: process.args}
	if e.entry.Invocation == nil {
		use.Stdin = request
	}
	failed := func(err error) (Result, error) {
		use.Failed = err.Error()
		q.Compute.Ran(*use)
		return Result{}, err
	}
	timeout := e.timeout()
	started := time.Now()
	ex, err := e.invoke(ctx, path, process, timeout, e.outputLimit())
	if err != nil {
		process.remove()
		return failed(err)
	}
	reply, wrote, err := e.read(call, ex, process)
	process.remove()
	if err != nil {
		return failed(err)
	}
	bound, err := call.Bind(reply)
	if err != nil {
		return failed(err)
	}
	values := make([]Evaluation, 0, len(bound))
	for name, value := range bound {
		values = append(values, Evaluation{Name: name, Value: value})
	}
	sort.Slice(values, func(i, j int) bool { return values[i].Name < values[j].Name })
	q.Compute.Ran(*use)
	return Result{
		Question: q,
		Engine:   e.Name(),
		Claim:    ClaimValue,
		Strength: Observed,
		Values:   values,
		Reply:    wrote,
		Bounds:   Bounds{{Name: "tool", Limit: timeout.Milliseconds()}},
		Elapsed:  time.Since(started),
	}, nil
}

// RenderReply spells a reply's outputs canonically, by variable name, as it was written
// and before binding: two invocations of equal inputs compare by it.
func RenderReply(reply map[string]runtime.ToolValue) string {
	parts := make([]string, 0, len(reply))
	for variable, v := range reply {
		part := variable + "="
		if v.Items != nil {
			elements := make([]string, len(v.Items))
			for i, item := range v.Items {
				elements[i] = renderValue(item)
			}
			part += "(" + strings.Join(elements, ", ") + ")"
		} else {
			part += renderValue(v)
		}
		if v.Unit != "" {
			part += " [" + v.Unit + "]"
		}
		parts = append(parts, part)
	}
	sort.Strings(parts)
	return strings.Join(parts, " ")
}

// renderValue spells one carried value: text quoted, a scalar by FormatConst, an
// enumeration literal by its identity.
func renderValue(v runtime.ToolValue) string {
	if v.Enum != nil {
		return "literal " + strconv.Quote(v.Enum.LiteralID)
	}
	if v.Value.Kind == semantics.ValInvalid {
		return strconv.Quote(v.Text)
	}
	return semantics.FormatConst(v.Value)
}

// outputLimit is the bound on one reply, OutputLimitEnv's unless the engine was built without it.
func (e toolEngine) outputLimit() int {
	if e.limit == nil {
		return OutputLimitFromEnv()
	}
	return e.limit()
}

// execution is what one run of the executable produced: its captured standard streams and
// its exit status.
type execution struct {
	stdout, stderr []byte
	exit           int
}

// invoke runs the executable once as composed, under the timeout, and captures what it
// produced. Each argument is one argv entry as rendered; no shell is involved. A nil env
// inherits this process's, as an entry without an invocation block does. Under an `exitcode`
// reply a real exit status is data, not a process failure; anything else failed is.
func (e toolEngine) invoke(ctx context.Context, path string, process *composed, timeout time.Duration, limit int) (*execution, error) {
	tool := e.entry.ToolName
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(tctx, path, process.args...) // #nosec G204 -- the manifest names the executable; the arguments are values
	cmd.Env, cmd.Dir = process.env, process.dir
	cmd.Stdin = bytes.NewReader(process.stdin)
	stdout, stderr := NewBoundedBuffer(limit, cancel), NewBoundedBuffer(limit, cancel)
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	switch {
	case ctx.Err() != nil:
		return nil, ctx.Err()
	case stdout.Over() || stderr.Over():
		stream := "output"
		if stderr.Over() {
			stream = "error"
		}
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed,
			Detail: fmt.Sprintf("%s wrote more than %d bytes to standard %s (%s)", path, limit, stream, OutputLimitEnv)}
	case errors.Is(tctx.Err(), context.DeadlineExceeded):
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolTimeout,
			Detail: fmt.Sprintf("%s did not answer within %s (%s)", path, timeout, ToolTimeoutEnv)}
	case err != nil:
		var exitErr *exec.ExitError
		if e.entry.Reply != nil && e.entry.Reply.Format == ReplyExitCode && errors.As(err, &exitErr) && exitErr.ExitCode() >= 0 {
			return &execution{stdout: stdout.Bytes(), stderr: stderr.Bytes(), exit: exitErr.ExitCode()}, nil
		}
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolProcessFailed, Detail: ProcessDetail(path, err, stderr.Bytes())}
	}
	return &execution{stdout: stdout.Bytes(), stderr: stderr.Bytes()}, nil
}

// read parses the execution's reply as the entry's reply block says, reading the file a
// `file:` source names before the invocation's directory is removed. Only the outputs the
// call requests are bound, the first requested variable's fault failing; the divergence
// text is the canonical rendering of every mapped output the reply yielded.
func (e toolEngine) read(call *runtime.ToolCall, ex *execution, process *composed) (map[string]runtime.ToolValue, string, error) {
	tool := e.entry.ToolName
	r := e.entry.Reply
	if r == nil || r.Format == "" || r.Format == ReplyObject {
		source, err := e.replySource(ex, process)
		if err != nil {
			return nil, "", err
		}
		parsed, err := ToolReplyOf(tool, source)
		if err != nil {
			return nil, "", err
		}
		return parsed, RenderReply(parsed), nil
	}
	var outputs map[string]runtime.ToolValue
	var faults map[string]error
	if r.Format == ReplyExitCode {
		outputs = r.readExitCode(ex)
	} else {
		source, err := e.replySource(ex, process)
		if err != nil {
			return nil, "", err
		}
		if r.Format == ReplyJSON {
			outputs, faults, err = r.readJSON(e.entry, source)
		} else if r.Format == ReplyCSV {
			outputs, faults, err = r.readCSV(e.entry, source)
		} else {
			outputs, faults, err = r.readLines(e.entry, source)
		}
		if err != nil {
			return nil, "", err
		}
	}
	requested := make([]string, 0, len(call.Outputs))
	for _, out := range call.Outputs {
		requested = append(requested, out.Variable)
	}
	sort.Strings(requested)
	bound := make(map[string]runtime.ToolValue, len(requested))
	for _, variable := range requested {
		if fault, ok := faults[variable]; ok {
			return nil, "", fault
		}
		if value, ok := outputs[variable]; ok {
			bound[variable] = value
		}
	}
	return bound, RenderReply(outputs), nil
}

// replySource is the reply's bytes: standard output, or the file a `file:` source names —
// confined to {outputDir}, a regular file the tool wrote, within the output bound.
func (e toolEngine) replySource(ex *execution, process *composed) ([]byte, error) {
	tool := e.entry.ToolName
	r := e.entry.Reply
	if r == nil || r.compiled == nil || r.compiled.source == nil {
		return ex.stdout, nil
	}
	outputDir := filepath.Clean(process.tempDir)
	path, err := r.compiled.source.render(scope{tool: tool, outputDir: outputDir})
	if err != nil {
		return nil, err
	}
	path = filepath.Clean(path)
	if !within(outputDir, path) {
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed,
			Detail: fmt.Sprintf("reply source %s escapes {outputDir}", path)}
	}
	rel, err := filepath.Rel(outputDir, path)
	if err != nil {
		rel = path
	}
	cannotRead := func(err error) *runtime.ToolError {
		return &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed, Detail: "cannot read " + rel + ": " + err.Error()}
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed, Detail: "wrote no file " + rel}
	case err != nil:
		return nil, cannotRead(err)
	case !info.Mode().IsRegular():
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed, Detail: rel + " is not a regular file"}
	}
	// Symlinks among the path's ancestors may not lead out of {outputDir} either.
	resolved, err := filepath.EvalSymlinks(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed, Detail: "wrote no file " + rel}
	case err != nil:
		return nil, cannotRead(err)
	}
	realDir, err := filepath.EvalSymlinks(outputDir)
	if err != nil {
		realDir = outputDir
	}
	if !within(realDir, resolved) {
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed,
			Detail: fmt.Sprintf("reply source %s escapes {outputDir}", path)}
	}
	f, err := os.Open(path) // #nosec G304 -- a file under the invocation's own directory
	if err != nil {
		return nil, cannotRead(err)
	}
	defer f.Close() // the read below is the only use; a close error cannot lose data
	limit := e.outputLimit()
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, cannotRead(err)
	}
	if len(data) > limit {
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed,
			Detail: fmt.Sprintf("wrote more than %d bytes to %s (%s)", limit, rel, OutputLimitEnv)}
	}
	return data, nil
}

// ProcessDetail spells a failed process: how it exited and what it wrote to standard error.
func ProcessDetail(path string, err error, stderr []byte) string {
	detail := path + ": " + err.Error()
	if text := strings.TrimSpace(string(stderr)); text != "" {
		detail += ": " + text
	}
	return detail
}

// toolRequest is the JSON object one invocation writes to the tool.
type toolRequest struct {
	ToolName string                   `json:"toolName"`
	URI      string                   `json:"uri"`
	Inputs   map[string]protocolValue `json:"inputs"`
}

// toolReply is the JSON object the tool writes back: outputs, or an error. Both are kept
// raw so a member written as null is told apart from one not written.
type toolReply struct {
	Outputs json.RawMessage `json:"outputs"`
	Error   json.RawMessage `json:"error"`
}

// jsonNull reports a raw member written as the literal null.
func jsonNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

// protocolValue is one value on the wire: a JSON number, boolean or string, and for a
// quantity the unit expression it is measured in.
type protocolValue struct {
	Value json.RawMessage `json:"value"`
	Unit  string          `json:"unit,omitempty"`
}

// wiredValue is a protocolValue as the tool wrote it, the unit kept raw so one written as
// null or as no text is told apart from one omitted.
type wiredValue struct {
	Value json.RawMessage `json:"value"`
	Unit  json.RawMessage `json:"unit"`
}

// ToolRequestOf is the JSON object the protocol writes to the tool for one call: the
// toolName and uri passed through, the inputs keyed by ToolVariable name. Its bytes are
// the same for equal inputs, so two invocations compare by them.
func ToolRequestOf(call *runtime.ToolCall) ([]byte, error) {
	request := toolRequest{ToolName: call.ToolName, URI: call.URI, Inputs: make(map[string]protocolValue, len(call.Inputs))}
	for _, in := range call.Inputs {
		if in.Value.Items != nil {
			return nil, &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
				Detail: fmt.Sprintf("%s (%s): a sequence; the tool protocol carries scalars and strings", in.Variable, in.Parameter)}
		}
		value, err := encodeValue(in.Value)
		if err != nil {
			return nil, &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
				Detail: fmt.Sprintf("%s (%s): %v", in.Variable, in.Parameter, err)}
		}
		request.Inputs[in.Variable] = protocolValue{Value: value, Unit: in.Value.Unit}
	}
	return json.Marshal(request)
}

// canonicalRequestOf renders a call's inputs the way a runner deduplicates them:
// ToolRequestOf's form, but a sequence encodes as a JSON array rather than being
// refused — the refusal is the manifest protocol's, not the encoding's.
func canonicalRequestOf(call *runtime.ToolCall) ([]byte, error) {
	request := toolRequest{ToolName: call.ToolName, URI: call.URI, Inputs: make(map[string]protocolValue, len(call.Inputs))}
	for _, in := range call.Inputs {
		value, err := encodeValue(in.Value)
		if err != nil {
			return nil, err
		}
		request.Inputs[in.Variable] = protocolValue{Value: value, Unit: in.Value.Unit}
	}
	return json.Marshal(request)
}

// encodeValue is one runtime value as JSON: an integer, a finite real, a truth, a string,
// or a sequence as a JSON array of each item's encoded value and unit.
func encodeValue(v runtime.ToolValue) (json.RawMessage, error) {
	if v.Items != nil {
		items := make([]protocolValue, 0, len(v.Items))
		for _, item := range v.Items {
			value, err := encodeValue(item)
			if err != nil {
				return nil, err
			}
			items = append(items, protocolValue{Value: value, Unit: item.Unit})
		}
		return json.Marshal(items)
	}
	if v.Instance != nil {
		return encodeInstance(v.Instance)
	}
	if v.Enum != nil {
		return json.Marshal(wiredLiteral{LiteralID: v.Enum.LiteralID, EnumerationID: v.Enum.EnumerationID, Name: v.Enum.Name})
	}
	switch v.Value.Kind {
	case semantics.ValInt:
		return json.RawMessage(v.Value.FormatInt()), nil
	case semantics.ValReal:
		if math.IsInf(v.Value.Real, 0) || math.IsNaN(v.Value.Real) {
			return nil, fmt.Errorf("%v is not a JSON number", v.Value.Real)
		}
		return json.RawMessage(strconv.FormatFloat(v.Value.Real, 'g', -1, 64)), nil
	case semantics.ValRational:
		// A JSON number is decimal, so it carries a terminating Rational exactly and no other.
		text := v.Value.FormatRational()
		if strings.Contains(text, "/") {
			return nil, fmt.Errorf("%s has no exact JSON number", text)
		}
		return json.RawMessage(text), nil
	case semantics.ValBool:
		return json.RawMessage(strconv.FormatBool(v.Value.Bool)), nil
	case semantics.ValInvalid:
		return json.Marshal(v.Text)
	}
	return nil, fmt.Errorf("%s is not a JSON value", semantics.FormatConst(v.Value))
}

// wiredInstance is an object sent to a tool, with the values of its features by name; a
// repeat is its instanceId alone and one past the depth bound is truncated.
type wiredInstance struct {
	InstanceID string          `json:"instanceId"`
	TypeID     string          `json:"typeId,omitempty"`
	Features   json.RawMessage `json:"features,omitempty"`
	Omitted    []string        `json:"omitted,omitempty"`
	Truncated  bool            `json:"truncated,omitempty"`
}

// encodeInstance is an object as the protocol's JSON spells one.
func encodeInstance(inst *runtime.ToolInstance) (json.RawMessage, error) {
	wired := wiredInstance{InstanceID: strconv.FormatInt(inst.ID, 10), TypeID: inst.TypeID, Omitted: inst.Omitted, Truncated: inst.Truncated}
	if inst.Reference || inst.Truncated {
		return json.Marshal(wired)
	}
	features := make(map[string]protocolValue, len(inst.Features))
	for _, feature := range inst.Features {
		// A value JSON cannot spell, such as the Rational 1/3, is omitted like any other not carried.
		value, err := encodeValue(feature.Value)
		if err != nil {
			wired.Omitted = append(slices.Clone(wired.Omitted), feature.Name)
			continue
		}
		features[feature.Name] = protocolValue{Value: value, Unit: feature.Value.Unit}
	}
	slices.Sort(wired.Omitted)
	var err error
	if wired.Features, err = json.Marshal(features); err != nil {
		return nil, err
	}
	return json.Marshal(wired)
}

// ToolReplyOf reads the tool's standard output as the protocol's one JSON object: the
// outputs keyed by ToolVariable name, or the tool's own error as a ToolError.
func ToolReplyOf(tool string, stdout []byte) (map[string]runtime.ToolValue, error) {
	malformed := func(detail string, err error) error {
		if err != nil {
			detail += ": " + err.Error()
		}
		return &runtime.ToolError{Tool: tool, Kind: runtime.ToolMalformed, Detail: detail}
	}
	if len(bytes.TrimSpace(stdout)) == 0 {
		return nil, malformed("the tool wrote nothing to standard output", nil)
	}
	var reply toolReply
	if err := decodeOne(stdout, &reply); err != nil {
		return nil, malformed("standard output is not one JSON object of outputs or error", err)
	}
	if path, twice := repeatedKey(stdout); twice {
		return nil, malformed("the reply names "+path+" twice", nil)
	}
	if jsonNull(reply.Outputs) {
		reply.Outputs = nil
	}
	switch {
	case reply.Error != nil && reply.Outputs != nil:
		return nil, malformed("the reply carries both outputs and an error", nil)
	case jsonNull(reply.Error):
		return nil, malformed("the reply's error is null, not a message", nil)
	case reply.Error != nil:
		var message string
		if err := json.Unmarshal(reply.Error, &message); err != nil {
			return nil, malformed("the reply's error is not a message", err)
		}
		return nil, &runtime.ToolError{Tool: tool, Kind: runtime.ToolRefused, Detail: message}
	case reply.Outputs == nil:
		return nil, malformed("the reply carries neither outputs nor an error", nil)
	}
	var wired map[string]wiredValue
	if err := decodeOne(reply.Outputs, &wired); err != nil {
		return nil, malformed("outputs is not an object of values", err)
	}
	outputs := make(map[string]runtime.ToolValue, len(wired))
	for name, raw := range wired {
		value, err := decodeValue(raw)
		if err != nil {
			return nil, malformed(name+": "+err.Error(), nil)
		}
		outputs[name] = value
	}
	return outputs, nil
}

// repeatedKey is the first key an object anywhere in a JSON document spells twice, as the
// dotted path to it, which a struct or map decode would hide by keeping the last spelling.
// Only well-formed JSON is walked; anything else is left to the decoder to report.
func repeatedKey(document []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(document))
	// One frame per open object or array; only an object's frame has seen keys.
	type frame struct {
		seen  map[string]bool
		inKey bool
	}
	var path []string
	var open []*frame
	valueDone := func() {
		if top := len(open) - 1; top >= 0 && open[top].inKey {
			open[top].inKey = false
			path = path[:len(path)-1]
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", false
		}
		switch tok {
		case json.Delim('{'):
			open = append(open, &frame{seen: make(map[string]bool)})
			continue
		case json.Delim('['):
			open = append(open, &frame{})
			continue
		case json.Delim('}'), json.Delim(']'):
			open = open[:len(open)-1]
			valueDone()
			continue
		}
		top := len(open) - 1
		if top >= 0 && open[top].seen != nil && !open[top].inKey {
			key, _ := tok.(string)
			if open[top].seen[key] {
				return strings.Join(append(path, key), "."), true
			}
			open[top].seen[key], open[top].inKey = true, true
			path = append(path, key)
			continue
		}
		valueDone()
	}
}

// nullMember is the dotted path of the first member an object anywhere in a JSON document
// sets to null, which a struct decode would hide as a zero value; malformed JSON is not walked.
func nullMember(document []byte) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(document))
	// One frame per open object or array; only an object's frame has a key in hand.
	type frame struct {
		isObject bool
		inKey    bool
	}
	var path []string
	var open []*frame
	valueDone := func() {
		if top := len(open) - 1; top >= 0 && open[top].inKey {
			open[top].inKey = false
			path = path[:len(path)-1]
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", false
		}
		switch tok {
		case json.Delim('{'):
			open = append(open, &frame{isObject: true})
			continue
		case json.Delim('['):
			open = append(open, &frame{})
			continue
		case json.Delim('}'), json.Delim(']'):
			open = open[:len(open)-1]
			valueDone()
			continue
		}
		top := len(open) - 1
		if top >= 0 && open[top].isObject {
			if !open[top].inKey {
				key, _ := tok.(string)
				open[top].inKey = true
				path = append(path, key)
				continue
			}
			if tok == nil {
				return strings.Join(path, "."), true
			}
		}
		valueDone()
	}
}

// decodeValue reads one wire value: a JSON number as an Integer when it is one and fits,
// else a finite Real; a boolean as a truth; a string as text. Only a number carries a unit,
// which when written is a string of text.
func decodeValue(raw wiredValue) (runtime.ToolValue, error) {
	if len(raw.Value) == 0 {
		return runtime.ToolValue{}, errors.New("no value")
	}
	unit, err := decodeUnit(raw.Unit)
	if err != nil {
		return runtime.ToolValue{}, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw.Value))
	dec.UseNumber()
	var decoded any
	if err := dec.Decode(&decoded); err != nil {
		return runtime.ToolValue{}, err
	}
	out := runtime.ToolValue{Unit: unit}
	if items, isArray := decoded.([]any); isArray {
		seq := make([]runtime.ToolValue, 0, len(items))
		var want string
		for i, elem := range items {
			switch elem.(type) {
			case []any, nil:
				return runtime.ToolValue{}, fmt.Errorf("element %d is %s, not a number, boolean, string or enumeration literal", i, jsonKindOf(elem))
			}
			kind := jsonWireKind(elem)
			if i == 0 {
				want = kind
			} else if kind != want {
				return runtime.ToolValue{}, fmt.Errorf("element %d is a %s after element 0 is a %s", i, kind, want)
			}
			if unit != "" && kind != "number" {
				return runtime.ToolValue{}, fmt.Errorf("a %s has no unit, got %q", kind, unit)
			}
			item, _, err := decodeScalar(elem)
			if err != nil {
				return runtime.ToolValue{}, fmt.Errorf("element %d: %v", i, err)
			}
			seq = append(seq, item)
		}
		out.Items = seq
		return out, nil
	}
	value, kind, err := decodeScalar(decoded)
	if err != nil {
		switch decoded.(type) {
		case json.Number, map[string]any:
			return runtime.ToolValue{}, err
		}
		return runtime.ToolValue{}, fmt.Errorf("%s is not a number, boolean, string or enumeration literal", strings.TrimSpace(string(raw.Value)))
	}
	if unit != "" && kind != "number" {
		return runtime.ToolValue{}, fmt.Errorf("a %s has no unit, got %q", kind, unit)
	}
	out.Value = value.Value
	out.Text = value.Text
	out.Enum = value.Enum
	return out, nil
}

// wiredLiteral is an enumeration literal on the wire, in the gRPC contract's enumLiteral
// shape: literalId is its identity, enumerationId and name describe it.
type wiredLiteral struct {
	LiteralID     string `json:"literalId"`
	EnumerationID string `json:"enumerationId,omitempty"`
	Name          string `json:"name,omitempty"`
}

// decodeLiteral reads a decoded JSON object as an enumeration literal: a literalId, and
// optionally the enumerationId and name it was sent with, all strings and nothing else.
func decodeLiteral(object map[string]any) (*runtime.ToolEnumLiteral, error) {
	var lit runtime.ToolEnumLiteral
	for key, held := range object {
		text, isString := held.(string)
		var into *string
		switch key {
		case "literalId":
			into = &lit.LiteralID
		case "enumerationId":
			into = &lit.EnumerationID
		case "name":
			into = &lit.Name
		default:
			return nil, fmt.Errorf("an object with member %q is not an enumeration literal", key)
		}
		if !isString {
			return nil, fmt.Errorf("an enumeration literal's %s is %s, not a string", key, jsonKindOf(held))
		}
		*into = text
	}
	if lit.LiteralID == "" {
		return nil, errors.New("an object without a literalId is not an enumeration literal")
	}
	return &lit, nil
}

// decodeScalar reads one decoded JSON scalar or literal object, reporting its kind so a caller
// can tell a sequence's element kinds apart; Integer and Real both report "number".
func decodeScalar(decoded any) (runtime.ToolValue, string, error) {
	switch v := decoded.(type) {
	case json.Number:
		if i, ok := semantics.ParseInteger(v.String()); ok {
			return runtime.ToolValue{Value: i}, "number", nil
		}
		f, err := strconv.ParseFloat(v.String(), 64)
		if err != nil || math.IsInf(f, 0) {
			return runtime.ToolValue{}, "", fmt.Errorf("%s is not a finite number", v.String())
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: f}}, "number", nil
	case bool:
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValBool, Bool: v}}, "boolean", nil
	case string:
		return runtime.ToolValue{Text: v}, "string", nil
	case map[string]any:
		lit, err := decodeLiteral(v)
		if err != nil {
			return runtime.ToolValue{}, "", err
		}
		return runtime.ToolValue{Enum: lit}, literalWireKind, nil
	}
	return runtime.ToolValue{}, "", errors.New("not a scalar")
}

// decodeUnit reads a wire value's unit: none when omitted, else a string of unit expression
// text; null or another kind of value is malformed.
func decodeUnit(raw json.RawMessage) (string, error) {
	if len(raw) == 0 {
		return "", nil
	}
	if jsonNull(raw) {
		return "", errors.New("unit is null, not a unit expression")
	}
	var unit string
	if err := json.Unmarshal(raw, &unit); err != nil {
		return "", fmt.Errorf("unit %s is not a unit expression", strings.TrimSpace(string(raw)))
	}
	if strings.TrimSpace(unit) == "" {
		return "", errors.New("unit is empty")
	}
	return strings.TrimSpace(unit), nil
}

// ErrWrongTool is the typed error a tool engine refuses with for a call naming another tool.
var ErrWrongTool = errors.New("call names another tool")

// WrongToolError reports a Compute question put to the engine of a tool it does not name.
type WrongToolError struct {
	Engine string
	Tool   string
}

// Error names the engine and the tool the call named.
func (e *WrongToolError) Error() string {
	return fmt.Sprintf("%s does not answer for tool '%s'", e.Engine, e.Tool)
}

// Is matches ErrWrongTool.
func (e *WrongToolError) Is(target error) bool { return target == ErrWrongTool }

// ErrToolVariable is the typed error for a call using tool variables the manifest entry does not accept.
var ErrToolVariable = errors.New("tool does not accept the variable")

// ToolVariableError reports the tool variables a call uses that the tool's entry does not list.
type ToolVariableError struct {
	Tool      string
	Variables []string
}

// Error names the tool and the variables.
func (e *ToolVariableError) Error() string {
	return fmt.Sprintf("tool '%s' does not accept %s; its manifest entry lists the variables it does",
		e.Tool, strings.Join(e.Variables, ", "))
}

// Is matches ErrToolVariable.
func (e *ToolVariableError) Is(target error) bool { return target == ErrToolVariable }
