package fmi

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
)

// runnerRequest is the JSON object written to the runner's standard input.
type runnerRequest struct {
	Protocol   int                  `json:"protocol"`
	FMU        string               `json:"fmu"`
	Interface  string               `json:"interface"`
	Experiment runnerExperiment     `json:"experiment"`
	Start      map[string]any       `json:"start"`
	Outputs    []string             `json:"outputs"`
	Series     *runnerSeriesRequest `json:"series,omitempty"`
}

// runnerSeriesRequest asks for a trajectory beside the scalar outputs.
// Times, when present, names the exact instants instead of even spacing.
type runnerSeriesRequest struct {
	Samples int       `json:"samples"`
	Times   []float64 `json:"times,omitempty"`
	Outputs []string  `json:"outputs"`
}

// runnerExperiment is the request's experiment member: startTime and stopTime
// always, stepSize and tolerance only when the call or the DefaultExperiment
// gives one.
type runnerExperiment struct {
	StartTime float64  `json:"startTime"`
	StopTime  float64  `json:"stopTime"`
	StepSize  *float64 `json:"stepSize,omitempty"`
	Tolerance *float64 `json:"tolerance,omitempty"`
}

// runnerReply is the runner's time and outputs, or its error.
// A trajectory answers one series member with times and samples.
type runnerReply struct {
	Protocol int                        `json:"protocol"`
	Time     *float64                   `json:"time"`
	Outputs  map[string]json.RawMessage `json:"outputs"`
	Series   *runnerSeriesReply         `json:"series,omitempty"`
	Error    *string                    `json:"error"`
}

// runnerSeriesReply is the trajectory of a series request: Times holds one
// instant per sample and Outputs maps each requested variable to its samples.
// An instant is a pointer so that a null one is told from zero.
type runnerSeriesReply struct {
	Times   []*float64                   `json:"times"`
	Outputs map[string][]json.RawMessage `json:"outputs"`
}

// requestOf composes the request for one call: interface, experiment, start
// values, stopTime outputs and any sampled trajectory. Its plan validates the reply.
func requestOf(call *runtime.ToolCall, d *Description, fmu string) ([]byte, seriesPlan, error) {
	fields, plan, err := requestFields(call, d, fmu)
	if err != nil {
		return nil, seriesPlan{}, err
	}
	encoded, err := json.Marshal(fields)
	return encoded, plan, err
}

// requestFields composes a call's request and its series plan before encoding;
// a session reuses it for init, clearing the stopTime outputs.
func requestFields(call *runtime.ToolCall, d *Description, fmu string) (runnerRequest, seriesPlan, error) {
	var iface string
	switch {
	case d.CoSimulation != nil:
		iface = "coSimulation"
	case d.ModelExchange != nil:
		iface = "modelExchange"
	default:
		iface = "scheduledExecution"
	}
	request := runnerRequest{
		Protocol:  1,
		FMU:       fmu,
		Interface: iface,
		Start:     make(map[string]any),
	}
	startTime, stopTime := 0.0, 1.0
	if d.DefaultExperiment != nil {
		if d.DefaultExperiment.HasStart {
			startTime = d.DefaultExperiment.StartTime
		}
		if d.DefaultExperiment.HasStop {
			stopTime = d.DefaultExperiment.StopTime
		}
	}
	var stepSize, tolerance *float64
	if d.DefaultExperiment != nil {
		if d.DefaultExperiment.HasStepSize {
			s := d.DefaultExperiment.StepSize
			stepSize = &s
		}
		if d.DefaultExperiment.HasTolerance {
			t := d.DefaultExperiment.Tolerance
			tolerance = &t
		}
	}
	var samples, interval *float64
	for _, in := range call.Inputs {
		kind, v := classifyInput(in.Variable, d)
		if kind == reservedInput {
			unit := ""
			if in.Variable != "fmi:tolerance" && in.Variable != seriesSamplesInput {
				unit = "s"
			}
			n, err := reservedNumber(call, in, unit)
			if err != nil {
				return runnerRequest{}, seriesPlan{}, err
			}
			switch in.Variable {
			case "fmi:startTime":
				startTime = n
			case "fmi:stopTime":
				stopTime = n
			case "fmi:stepSize":
				s := n
				stepSize = &s
			case "fmi:tolerance":
				t := n
				tolerance = &t
			case seriesSamplesInput:
				samples = &n
			case seriesIntervalInput:
				interval = &n
			}
			continue
		}
		value, err := inputValue(call, in, d, v)
		if err != nil {
			return runnerRequest{}, seriesPlan{}, err
		}
		request.Start[v.Name] = value
	}
	plan, err := planSeries(call, d, startTime, stopTime, samples, interval)
	if err != nil {
		return runnerRequest{}, seriesPlan{}, err
	}
	if namesStep(call, d) && namesSeries(call, d) {
		return runnerRequest{}, seriesPlan{}, &SessionSeriesError{Tool: call.ToolName}
	}
	if plan.requested() {
		outputs := plan.vars
		if outputs == nil {
			outputs = []string{}
		}
		request.Series = &runnerSeriesRequest{Samples: plan.samples, Times: plan.instants, Outputs: outputs}
	}
	for _, out := range call.Outputs {
		if kind, v, _ := classifyOutput(out.Variable, d); kind == fmuOutput {
			request.Outputs = append(request.Outputs, v.Name)
		}
	}
	request.Experiment = runnerExperiment{StartTime: startTime, StopTime: stopTime,
		StepSize: stepSize, Tolerance: tolerance}
	return request, plan, nil
}

// reservedNumber is the number a reserved fmi: input carries: Real or Integer,
// converted to unit when the value was sent measured — the experiment times
// read as seconds, so a time sent in minutes converts; a measured tolerance is
// refused, the tolerance being a plain number.
func reservedNumber(call *runtime.ToolCall, in runtime.ToolInput, unit string) (float64, error) {
	value := in.Value.Value
	if in.Value.Unit != "" {
		if unit == "" {
			return 0, &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
				Detail: fmt.Sprintf("%s (%s): %s is measured in %s, but %s is a plain number", in.Variable, in.Parameter, displayValue(in.Value), in.Value.Unit, in.Variable)}
		}
		num, err := call.ConvertInput(in, unit)
		if err != nil {
			return 0, err
		}
		value = num
	}
	switch value.Kind {
	case semantics.ValReal:
		return value.Real, nil
	case semantics.ValInt, semantics.ValRational:
		return value.AsReal(), nil
	}
	return 0, &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
		Detail: fmt.Sprintf("%s (%s): %s is not a number", in.Variable, in.Parameter, displayValue(in.Value))}
}

// inputValue is the JSON value one call input carries for the FMU variable:
// a scalar typed by the variable's kind, converted to the variable's coherent
// unit when the value was sent measured, or an array for a fixed one-dimensional
// variable. A measured value against a variable resolving no unit, or a
// scalar/sequence against the wrong shape, fails before the process starts.
func inputValue(call *runtime.ToolCall, in runtime.ToolInput, d *Description, v Variable) (any, error) {
	fault := func(detail string) error {
		return &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
			Detail: fmt.Sprintf("%s (%s): %s", in.Variable, in.Parameter, detail)}
	}
	if in.Value.Items != nil {
		if len(v.Dimensions) != 1 || !v.Dimensions[0].HasStart {
			return nil, fault(fmt.Sprintf("a sequence was sent for %s, which is not a fixed one-dimensional array", v.Name))
		}
		if uint64(len(in.Value.Items)) != v.Dimensions[0].Start {
			return nil, fault(fmt.Sprintf("%d values were sent for %s, whose dimension holds %d", len(in.Value.Items), v.Name, v.Dimensions[0].Start))
		}
		items := make([]any, 0, len(in.Value.Items))
		for _, item := range in.Value.Items {
			if item.Unit == "" {
				item.Unit = in.Value.Unit
			}
			value, err := scalarValue(call, in, d, v, item)
			if err != nil {
				return nil, err
			}
			items = append(items, value)
		}
		return items, nil
	}
	if len(v.Dimensions) != 0 {
		return nil, fault(fmt.Sprintf("%s is an array but %s is not a sequence", v.Name, displayValue(in.Value)))
	}
	return scalarValue(call, in, d, v, in.Value)
}

// scalarValue is the JSON one scalar of the variable's kind holds, the number
// converted to the variable's coherent unit when the value was sent measured.
func scalarValue(call *runtime.ToolCall, in runtime.ToolInput, d *Description, v Variable, tv runtime.ToolValue) (any, error) {
	fault := func(detail string) error {
		return &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolUnsentInput,
			Detail: fmt.Sprintf("%s (%s): %s", in.Variable, in.Parameter, detail)}
	}
	if tv.Enum != nil || tv.Instance != nil {
		return nil, fault(fmt.Sprintf("%s is not a %s", displayValue(tv), v.Kind))
	}
	if tv.Unit != "" {
		base, ok := v.UnitExponents(d)
		if !ok {
			return nil, fault(fmt.Sprintf("%s is measured in %s but variable %s resolves no coherent unit", displayValue(tv), tv.Unit, v.Name))
		}
		num, err := call.ConvertInput(runtime.ToolInput{Variable: in.Variable, Parameter: in.Parameter, Value: tv}, base.SIExpression())
		if err != nil {
			return nil, err
		}
		tv.Value, tv.Unit = num, ""
	}
	switch v.Kind {
	case KindReal:
		switch tv.Value.Kind {
		case semantics.ValReal:
			return tv.Value.Real, nil
		// An FMU Real variable is a binary64, so an exact Rational crosses it rounded once.
		case semantics.ValInt, semantics.ValRational:
			return tv.Value.AsReal(), nil
		}
	case KindInteger, KindEnumeration:
		if n, ok := tv.Value.Int64(); ok && tv.Value.Kind == semantics.ValInt {
			return n, nil
		}
	case KindBoolean:
		if tv.Value.Kind == semantics.ValBool {
			return tv.Value.Bool, nil
		}
	case KindString:
		if tv.Value.Kind == semantics.ValInvalid {
			return tv.Text, nil
		}
	}
	return nil, fault(fmt.Sprintf("%s is not a %s", displayValue(tv), v.Kind))
}

// displayValue spells a ToolValue in an error.
func displayValue(v runtime.ToolValue) string {
	if v.Enum != nil {
		return "the enumeration literal " + v.Enum.LiteralID
	}
	if v.Instance != nil {
		return "an object of " + v.Instance.TypeID
	}
	if v.Value.Kind == semantics.ValInvalid {
		return strconv.Quote(v.Text)
	}
	return semantics.FormatConst(v.Value)
}

// replyOf binds the runner's outputs to the call's variables.
// A series is never collapsed to the scalar answer at stopTime.
func replyOf(call *runtime.ToolCall, d *Description, plan seriesPlan, stdout, stderr []byte) (map[string]runtime.ToolValue, error) {
	malformed := func(detail string) error {
		return &runtime.ToolError{Tool: call.ToolName, Kind: runtime.ToolMalformed, Detail: detail}
	}
	var reply runnerReply
	if err := json.Unmarshal(bytes.TrimSpace(stdout), &reply); err != nil {
		return nil, malformed(fmt.Sprintf("the runner wrote no JSON object: %v", err))
	}
	if reply.Protocol != 1 {
		return nil, malformed(fmt.Sprintf("the runner spoke protocol %d; the protocol is 1", reply.Protocol))
	}
	if reply.Error != nil {
		return nil, &RunnerError{Message: *reply.Error, Stderr: strings.TrimSpace(string(stderr))}
	}
	if reply.Time == nil {
		return nil, malformed("the runner answered no time")
	}
	if math.IsNaN(*reply.Time) || math.IsInf(*reply.Time, 0) {
		return nil, malformed(fmt.Sprintf("the runner answered a non-finite time %v", *reply.Time))
	}
	times, err := sampleTimesOf(&reply, plan)
	if err != nil {
		return nil, malformed(err.Error())
	}
	series := reply.Series
	outputs := make(map[string]runtime.ToolValue, len(call.Outputs))
	for _, out := range call.Outputs {
		kind, v, name := classifyOutput(out.Variable, d)
		switch kind {
		case replyTime:
			outputs[out.Variable] = runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: *reply.Time}}
		case sampleTimes:
			items := make([]runtime.ToolValue, 0, plan.samples)
			for _, t := range times {
				items = append(items, runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: t}})
			}
			outputs[out.Variable] = runtime.ToolValue{Unit: "s", Items: items}
		case sampleSeries:
			value, err := seriesOutput(d, name, plan.samples, series.Outputs[name])
			if err != nil {
				return nil, malformed(err.Error())
			}
			outputs[out.Variable] = value
		case fmuOutput:
			raw, ok := reply.Outputs[v.Name]
			if !ok {
				return nil, malformed(fmt.Sprintf("the runner answered no output %q", v.Name))
			}
			value, err := outputValue(d, v, raw)
			if err != nil {
				return nil, malformed(err.Error())
			}
			outputs[out.Variable] = value
		default:
			return nil, malformed(fmt.Sprintf("the call names unknown output %q", out.Variable))
		}
	}
	return outputs, nil
}

// sampleTimesOf reads the sample times of a reply to a call asking for a series, which
// are to be the plan's instants; a call asking for none has none.
func sampleTimesOf(reply *runnerReply, plan seriesPlan) ([]float64, error) {
	if !plan.requested() {
		return nil, nil
	}
	if reply.Series == nil {
		return nil, errors.New("the runner answered no series")
	}
	if len(reply.Series.Times) != plan.samples {
		return nil, fmt.Errorf("the runner answered %d sample times, expected %d", len(reply.Series.Times), plan.samples)
	}
	times := make([]float64, 0, plan.samples)
	for i, at := range reply.Series.Times {
		if at == nil {
			return nil, fmt.Errorf("sample time %d is absent", i)
		}
		t := *at
		if math.IsNaN(t) || math.IsInf(t, 0) {
			return nil, fmt.Errorf("sample time %d is not finite", i)
		}
		if i > 0 && t < times[i-1] {
			return nil, fmt.Errorf("sample times are not ordered at index %d", i)
		}
		times = append(times, t)
	}
	for i, want := range plan.instants {
		if got := times[i]; math.Abs(got-want) > 1e-9*math.Max(1, math.Abs(want)) {
			return nil, fmt.Errorf("sample time %d is %v, expected %v from %s", i, got, want, seriesIntervalInput)
		}
	}
	return times, nil
}

// seriesOutput is one variable's trajectory as a ToolValue: one item per sample,
// typed and measured in the variable's unit. Bad shapes are protocol breaks.
func seriesOutput(d *Description, name string, samples int, raws []json.RawMessage) (runtime.ToolValue, error) {
	if raws == nil {
		return runtime.ToolValue{}, fmt.Errorf("the runner answered no series for %q", name)
	}
	if len(raws) != samples {
		return runtime.ToolValue{}, fmt.Errorf("series %q answered %d samples, expected %d", name, len(raws), samples)
	}
	v, _ := d.Variable(name)
	unit := ""
	if exponents, ok := v.UnitExponents(d); ok {
		unit = exponents.SIExpression()
	}
	items := make([]runtime.ToolValue, 0, len(raws))
	for i, raw := range raws {
		value, err := scalarOutput(v, raw)
		if err != nil {
			return runtime.ToolValue{}, fmt.Errorf("series %q sample %d: %w", name, i, err)
		}
		items = append(items, value)
	}
	return runtime.ToolValue{Unit: unit, Items: items}, nil
}

// outputValue is the JSON the runner answered for one variable as a ToolValue,
// typed by the variable's kind and measured in its coherent unit when it
// resolves one; a sequence for a scalar or a scalar for an array, a wrongly
// typed value, a null array or one of the wrong element count is a protocol break.
func outputValue(d *Description, v Variable, raw json.RawMessage) (runtime.ToolValue, error) {
	text := strings.TrimSpace(string(raw))
	unit := ""
	if b, ok := v.UnitExponents(d); ok {
		unit = b.SIExpression()
	}
	if len(v.Dimensions) != 0 {
		var elems []json.RawMessage
		if err := json.Unmarshal(raw, &elems); err != nil || text == "null" {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not an array", v.Name, text)
		}
		count, whole, ok := elementCount(v.Dimensions)
		answered := uint64(len(elems))
		switch {
		case !ok && (whole || answered != 0):
			return runtime.ToolValue{}, fmt.Errorf("output %q answered %d elements, its dimensions hold more than a reply can", v.Name, answered)
		case ok && (whole || count == 0) && answered != count:
			return runtime.ToolValue{}, fmt.Errorf("output %q answered %d elements, its dimensions hold %d", v.Name, answered, count)
		case ok && !whole && count != 0 && answered%count != 0:
			return runtime.ToolValue{}, fmt.Errorf("output %q answered %d elements, not a multiple of the %d its fixed dimensions hold", v.Name, answered, count)
		}
		items := make([]runtime.ToolValue, 0, len(elems))
		for _, elem := range elems {
			item, err := scalarOutput(v, elem)
			if err != nil {
				return runtime.ToolValue{}, err
			}
			items = append(items, item)
		}
		// Elements bind as plain numbers: a sequence of measured values has no
		// SysML form, so an array parameter types as Real and carries no unit.
		return runtime.ToolValue{Items: items}, nil
	}
	if strings.HasPrefix(text, "[") {
		return runtime.ToolValue{}, fmt.Errorf("output %q is %s, an array the variable does not declare", v.Name, text)
	}
	value, err := scalarOutput(v, raw)
	if err != nil {
		return runtime.ToolValue{}, err
	}
	value.Unit = unit
	return value, nil
}

// elementCount is the product of the fixed dimensions (FMI 3.0 §2.2.7.1), the array's
// length when whole (none structural), else its divisor; not ok past uint64, 0 with any 0.
func elementCount(dims []Dimension) (count uint64, whole, ok bool) {
	count, whole, ok = 1, true, true
	zero := false
	for _, dim := range dims {
		switch {
		case !dim.HasStart:
			whole = false
		case dim.Start == 0:
			zero = true
		case ok:
			hi, lo := bits.Mul64(count, dim.Start)
			count, ok = lo, hi == 0
		}
	}
	if zero {
		return 0, whole, true
	}
	return count, whole, ok
}

// scalarOutput is the JSON of one scalar as a ToolValue, typed by the variable's
// kind; a wrongly typed value is a protocol break.
func scalarOutput(v Variable, raw json.RawMessage) (runtime.ToolValue, error) {
	text := strings.TrimSpace(string(raw))
	switch v.Kind {
	case KindReal:
		f, err := strconv.ParseFloat(text, 64)
		if err != nil || math.IsInf(f, 0) || math.IsNaN(f) {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not a real", v.Name, text)
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValReal, Real: f}}, nil
	case KindInteger, KindEnumeration:
		if strings.ContainsAny(text, ".eE") {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not an integer", v.Name, text)
		}
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not an integer", v.Name, text)
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValInt, Int: n}}, nil
	case KindBoolean:
		b, err := strconv.ParseBool(text)
		if err != nil {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not a boolean", v.Name, text)
		}
		return runtime.ToolValue{Value: semantics.Value{Kind: semantics.ValBool, Bool: b}}, nil
	case KindString:
		var s string
		if text == "null" || json.Unmarshal(raw, &s) != nil {
			return runtime.ToolValue{}, fmt.Errorf("output %q is %s, not a string", v.Name, text)
		}
		return runtime.ToolValue{Text: s}, nil
	}
	return runtime.ToolValue{}, fmt.Errorf("output %q is a %s, which the reply cannot carry", v.Name, v.Kind)
}
