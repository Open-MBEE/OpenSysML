package opensysml

import (
	"context"
	"fmt"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// EngineInfo is one analysis engine the service answers with, as ListEngines
// and `sysml -engines` report it.
type EngineInfo struct {
	// Name is the engine's name, what an engine option spells.
	Name string
	// Authority is the strongest strength the engine's answers may carry.
	Authority string
	// Answers are the question kinds the engine answers.
	Answers []string
	// Bounds are the names of the bounds the engine reports on its answers.
	Bounds []string
	// Process is the external process the engine runs, empty for none.
	Process string
	// ProcessFound is where that process was found, empty when it was not.
	ProcessFound string
	// Ready is whether the engine can answer now.
	Ready bool
	// Unavailable says why the engine cannot answer, empty when Ready.
	Unavailable string
	// Kind is where the engine comes from: "built-in" for the service's own, else
	// the manifest entry's kind: "tool", "engine", "policy" or "sampler".
	Kind string
	// Protocol is how the engine is spoken to: "-" for a built-in one, "object" or
	// "argv+<stdin>[/<reply format>]" for a tool, "<transport>/<protocol>" for an engine.
	Protocol string
	// Source is the manifest file the engine was registered from, empty for a
	// built-in one.
	Source string
	// Command is the command the manifest entry resolved to, empty for a built-in one.
	Command string
	// Version is the version the manifest entry declares, empty for a built-in one.
	Version string
	// Served is whether the service runs the engine for a request naming it: a
	// manifest engine is listed unserved until the service is started serving it.
	Served bool
}

// Bound is one bound an engine's answer ran under, with whether reaching it
// was what stopped the run.
type Bound struct {
	// Name is the bound's name as the budget spells it: "runs", "depth", "steps".
	Name string
	// Limit is the bound's value.
	Limit int64
	// Reached is true when the run stopped at the limit, which lowers the
	// answer's strength.
	Reached bool
}

// Standing is how strongly an answer stands: the engine that answered, the
// strength of its evidence and the bounds it ran under. Zero from a service
// without CapabilityEngines.
type Standing struct {
	// Engine is the engine that answered, as ListEngines names it.
	Engine string
	// Strength is "not covered", "observed", "witnessed", "bounded" or "proved".
	Strength string
	// Bounds are the bounds the answer ran under.
	Bounds []Bound
}

// The engine selections every call accepts beside an engine's name.
const (
	// EngineAuto lets the service pick the engine, which sending no engine does.
	EngineAuto = "auto"
	// EngineAll puts the question to every engine that covers it and composes
	// their answers.
	EngineAll = "all"
)

// WithEngine names the engine that answers a verification, as `sysml -engine`
// spells it: an engine's name, EngineAuto or EngineAll. Requires the engines
// capability, checked before anything is sent.
func WithEngine(engine string) VerifyOption {
	return func(o *verifyOptions) { o.engine = engine }
}

// Engine names the engine that answers an analysis, as WithEngine does for a
// verification. Requires the engines capability, checked before anything is
// sent.
func Engine(engine string) AnalysisOption {
	return func(o *analysisOptions) { o.engine = engine }
}

// engineField is the engine as sent: empty for auto, which every service
// reads as such.
func engineField(engine string) string {
	if engine == EngineAuto {
		return ""
	}
	return engine
}

// requireEngine refuses to send a named engine to a service without the
// engines capability, which would answer under auto rather than refuse it.
func (c *client) requireEngine(ctx context.Context, engine string) error {
	if engineField(engine) == "" {
		return nil
	}
	info, err := c.serverInfo(ctx)
	if err != nil {
		return err
	}
	if !info.Has(CapabilityEngines) {
		return &StatusError{
			Code:    CodeUnimplemented,
			Message: fmt.Sprintf("capability %q is unavailable", CapabilityEngines),
		}
	}
	return nil
}

// EngineOption configures ListEngines. Options run in order over the request sent, in which the client sets nothing.
type EngineOption func(*pb.ListEnginesRequest)

// Probe starts each external engine the service serves and checks its
// handshake, as sysml -probe does, so Ready reports what the process said.
func Probe() EngineOption {
	return func(req *pb.ListEnginesRequest) { req.Probe = true }
}

func (c *client) ListEngines(ctx context.Context, opts ...EngineOption) ([]EngineInfo, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req := &pb.ListEnginesRequest{}
	for _, opt := range opts {
		opt(req)
	}
	resp, err := c.caller.listEngines(ctx, req)
	if err != nil {
		return nil, err
	}
	out := make([]EngineInfo, 0, len(resp.Engines))
	for _, engine := range resp.Engines {
		if engine == nil {
			continue
		}
		out = append(out, EngineInfo{
			Name:         engine.Name,
			Authority:    engine.Authority,
			Answers:      append([]string(nil), engine.Answers...),
			Bounds:       append([]string(nil), engine.Bounds...),
			Process:      engine.Process,
			ProcessFound: engine.ProcessFound,
			Ready:        engine.Ready,
			Unavailable:  engine.Unavailable,
			Kind:         engine.Kind,
			Protocol:     engine.Protocol,
			Source:       engine.Source,
			Command:      engine.Command,
			Version:      engine.Version,
			Served:       engine.Served,
		})
	}
	return out, nil
}

func standingFromProto(engine, strength string, bounds []*pb.Bound) Standing {
	out := Standing{Engine: engine, Strength: strength}
	for _, bound := range bounds {
		if bound == nil {
			continue
		}
		out.Bounds = append(out.Bounds, Bound{Name: bound.Name, Limit: bound.Limit, Reached: bound.Reached})
	}
	return out
}
