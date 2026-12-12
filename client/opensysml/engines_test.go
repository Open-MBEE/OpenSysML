package opensysml_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/privatedir"
)

func engineNames(engines []opensysml.EngineInfo) []string {
	names := make([]string, 0, len(engines))
	for _, engine := range engines {
		names = append(names, engine.Name)
	}
	return names
}

func TestListEnginesNamesEveryEngineInOrder(t *testing.T) {
	client := newClient(t)
	engines, err := client.ListEngines(context.Background())
	if err != nil {
		t.Fatalf("ListEngines: %v", err)
	}
	names := engineNames(engines)
	if !slices.IsSorted(names) {
		t.Errorf("engines = %v, want name order", names)
	}
	for _, want := range []string{"explore", "run", "solve", "sweep"} {
		if !slices.Contains(names, want) {
			t.Errorf("engines = %v, want %s among them", names, want)
		}
	}
	for _, engine := range engines {
		if engine.Authority == "" || len(engine.Answers) == 0 {
			t.Errorf("%s: authority %q answers %v, want both reported", engine.Name, engine.Authority, engine.Answers)
		}
		if engine.Name == "run" && (engine.Authority != "observed" || !engine.Ready) {
			t.Errorf("run: authority %q ready %v, want observed and ready", engine.Authority, engine.Ready)
		}
	}
}

func TestListEnginesAnswersTheSameRemotely(t *testing.T) {
	remote := dialClient(t, startService(t))
	got, err := remote.ListEngines(context.Background())
	if err != nil {
		t.Fatalf("remote ListEngines: %v", err)
	}
	want, err := newClient(t).ListEngines(context.Background())
	if err != nil {
		t.Fatalf("in-process ListEngines: %v", err)
	}
	if !slices.Equal(engineNames(got), engineNames(want)) {
		t.Errorf("remote engines = %v, in-process %v", engineNames(got), engineNames(want))
	}
}

// Every engine is listed with its origin: a built-in one as such, a manifest
// tool and a manifest engine with the entry they were registered from.
func TestListEnginesReportsEachEnginesOrigin(t *testing.T) {
	command, err := os.Executable()
	if err != nil {
		t.Fatalf("Executable: %v", err)
	}
	dir := privatedir.New(t)
	toolFile := filepath.Join(dir, "solver.json")
	engineFile := filepath.Join(dir, "standin.json")
	entries := map[string]string{
		toolFile: `{"kind":"tool","toolName":"Solver","version":"1.0","executable":"` + command + `",` +
			`"variables":["x","y"],"invocation":{"args":["--x","{x}"],"stdin":"none"},` +
			`"reply":{"format":"csv","outputs":{"y":{"column":"y"}}}}`,
		engineFile: `{"kind":"engine","name":"standin","version":"1.0.0","command":["` + command + `"],` +
			`"protocol":1,"answers":["holds"],"model":["sources"],"witness":"schedule","authority":"bounded"}`,
	}
	for file, entry := range entries {
		if err := os.WriteFile(file, []byte(entry), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(analysis.ToolsEnv, dir)
	t.Setenv(analysis.EnginesEnv, "")

	clients := map[string]opensysml.Client{
		"in-process": newClient(t),
		"remote":     dialClient(t, startService(t)),
	}
	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			engines, err := client.ListEngines(context.Background())
			if err != nil {
				t.Fatalf("ListEngines: %v", err)
			}
			seen := map[string]bool{}
			for _, engine := range engines {
				seen[engine.Name] = true
				origin := opensysml.EngineInfo{
					Name: engine.Name, Kind: engine.Kind, Protocol: engine.Protocol, Source: engine.Source,
					Command: engine.Command, Version: engine.Version, Served: engine.Served,
				}
				want := opensysml.EngineInfo{Name: engine.Name, Kind: "built-in", Protocol: "-", Served: true}
				switch engine.Name {
				case "tool:fmi":
					want.Kind, want.Protocol = "tool", "fmi/1"
				case "tool:Solver":
					want = opensysml.EngineInfo{
						Name: engine.Name, Kind: "tool", Protocol: "argv+none/csv", Source: toolFile,
						Command: command, Version: "1.0", Served: true,
					}
				case "standin":
					want = opensysml.EngineInfo{
						Name: engine.Name, Kind: "engine", Protocol: "stdio/1", Source: engineFile,
						Command: command, Version: "1.0.0",
					}
					if engine.Ready || engine.Unavailable != "" || engine.Authority != "bounded" || !slices.Equal(engine.Answers, []string{"holds"}) {
						t.Errorf("standin = %+v, want an unserved engine answering holds at bounded, not ready with no fault", engine)
					}
				}
				if !reflect.DeepEqual(origin, want) {
					t.Errorf("%s origin = %+v, want %+v", engine.Name, origin, want)
				}
			}
			wanted := []string{"run", "tool:Solver", "standin"}
			if fmiLinked {
				wanted = append(wanted, "tool:fmi")
			}
			for _, want := range wanted {
				if !seen[want] {
					t.Errorf("engines = %v, want %s among them", engineNames(engines), want)
				}
			}
		})
	}
}

func TestTheClientNamesTheEnginesCapability(t *testing.T) {
	client := newClient(t)
	info, err := client.ServerInfo(context.Background())
	if err != nil {
		t.Fatalf("ServerInfo: %v", err)
	}
	if !info.Has(opensysml.CapabilityEngines) {
		t.Errorf("capabilities = %v, want %s", info.Capabilities, opensysml.CapabilityEngines)
	}
}

// Every verdict carries the standing of its answer: which engine answered,
// how strongly, and the bounds it ran under.
func TestVerdictsCarryTheirStanding(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model := parse(t, client, verificationSource)

	verification, err := client.VerifyConstraint(ctx, model, "Demo::Vehicle::massLight",
		opensysml.Against("Demo::sedan"))
	if err != nil {
		t.Fatalf("VerifyConstraint: %v", err)
	}
	if got := verification.Verdict.Standing; got.Engine != "run" || got.Strength != "observed" {
		t.Errorf("constraint standing = %+v, want run at observed", got)
	}

	satisfaction, err := client.VerifySatisfaction(ctx, model, "Demo::analysis")
	if err != nil {
		t.Fatalf("VerifySatisfaction: %v", err)
	}
	if len(satisfaction.Verdicts) == 0 {
		t.Fatal("satisfaction reports no verdicts")
	}
	for _, verdict := range satisfaction.Verdicts {
		if verdict.Standing.Engine != "run" || verdict.Standing.Strength == "" {
			t.Errorf("%s: standing = %+v, want run with a strength", verdict.Element, verdict.Standing)
		}
	}

	calculation, err := client.EvaluateCalc(ctx, model, "Demo::add", opensysml.Real(1), opensysml.Real(2))
	if err != nil {
		t.Fatalf("EvaluateCalc: %v", err)
	}
	if got := calculation.Standing; got.Engine != "run" || got.Strength != "observed" {
		t.Errorf("calculation standing = %+v, want run at observed", got)
	}
	for _, bound := range calculation.Standing.Bounds {
		if bound.Reached {
			t.Errorf("bound %s (%d) reported reached on a run that finished", bound.Name, bound.Limit)
		}
	}
}

// WithEngine and Engine put the question to the engine named; auto and the
// default select the same engine the service would.
func TestANamedEngineAnswers(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model := parse(t, client, verificationSource)

	for _, engine := range []string{"", opensysml.EngineAuto, "run"} {
		verification, err := client.VerifyConstraint(ctx, model, "Demo::Vehicle::massLight",
			opensysml.Against("Demo::sedan"), opensysml.WithEngine(engine))
		if err != nil {
			t.Fatalf("VerifyConstraint under %q: %v", engine, err)
		}
		if !verification.Verdict.Holds || verification.Verdict.Standing.Engine != "run" {
			t.Errorf("under %q: holds %v by %q, want holds by run",
				engine, verification.Verdict.Holds, verification.Verdict.Standing.Engine)
		}
	}
	analysis, err := client.RunAnalysis(ctx, parse(t, client, verdictSource), "Demo::checkBound", opensysml.Engine("run"))
	if err != nil {
		t.Fatalf("RunAnalysis under run: %v", err)
	}
	if analysis.Standing.Engine != "run" || analysis.Standing.Strength == "" {
		t.Errorf("analysis standing = %+v, want run with a strength", analysis.Standing)
	}
	calculation, err := client.Calculate(ctx, model, "Demo::add",
		opensysml.CalcArguments(opensysml.Real(1), opensysml.Real(2)), opensysml.CalcEngine("run"))
	if err != nil {
		t.Fatalf("Calculate under run: %v", err)
	}
	if calculation.Standing.Engine != "run" || calculation.Standing.Strength != "observed" {
		t.Errorf("calculation standing = %+v, want run at observed", calculation.Standing)
	}
	if got, ok := sole(t, "add", calculation.Result).(opensysml.Real); !ok || float64(got) != 3 {
		t.Errorf("calculation result = %#v, want Real(3)", calculation.Result)
	}
}

// A failure names the method that was called, Calculate or EvaluateCalc.
func TestACalculationFailureNamesItsMethod(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model := parse(t, client, verificationSource)

	for op, call := range map[string]func() (*opensysml.Calculation, error){
		"Calculate":    func() (*opensysml.Calculation, error) { return client.Calculate(ctx, model, "Demo::missing") },
		"EvaluateCalc": func() (*opensysml.Calculation, error) { return client.EvaluateCalc(ctx, model, "Demo::missing") },
	} {
		_, err := call()
		var failure *opensysml.VerifyError
		if !errors.As(err, &failure) || failure.Op != op {
			t.Errorf("%s: err = %v, want a *VerifyError with Op %q", op, err, op)
		}
	}
}

// An engine the service does not register is refused as an invalid argument
// naming it, on every path that selects one.
func TestAnUnknownEngineIsInvalidArgument(t *testing.T) {
	ctx := context.Background()
	client := newClient(t)
	model := parse(t, client, verificationSource)

	_, err := client.VerifyConstraint(ctx, model, "Demo::Vehicle::massLight",
		opensysml.Against("Demo::sedan"), opensysml.WithEngine("oracle"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("VerifyConstraint: err = %v, want CodeInvalidArgument naming oracle", err)
	}
	_, err = client.VerifyRequirement(ctx, model, "Demo::Vehicle::lightEnough",
		opensysml.Against("Demo::sedan"), opensysml.WithEngine("oracle"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("VerifyRequirement: err = %v, want CodeInvalidArgument naming oracle", err)
	}
	_, err = client.VerifySatisfaction(ctx, model, "Demo::analysis", opensysml.WithEngine("oracle"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("VerifySatisfaction: err = %v, want CodeInvalidArgument naming oracle", err)
	}
	_, err = client.RunAnalysis(ctx, parse(t, client, verdictSource), "Demo::checkBound", opensysml.Engine("oracle"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("RunAnalysis: err = %v, want CodeInvalidArgument naming oracle", err)
	}
	_, err = client.Calculate(ctx, model, "Demo::add",
		opensysml.CalcArguments(opensysml.Real(1), opensysml.Real(2)), opensysml.CalcEngine("oracle"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) || !strings.Contains(err.Error(), "oracle") {
		t.Errorf("Calculate: err = %v, want CodeInvalidArgument naming oracle", err)
	}
}

// A satisfaction verification has no subject of its own to name.
func TestVerifySatisfactionRefusesASubject(t *testing.T) {
	client := newClient(t)
	model := parse(t, client, verificationSource)
	_, err := client.VerifySatisfaction(context.Background(), model, "Demo::analysis",
		opensysml.Against("Demo::sedan"))
	if !errors.Is(err, opensysml.CodeInvalidArgument) {
		t.Errorf("err = %v, want CodeInvalidArgument", err)
	}
}
