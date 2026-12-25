package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// callRaw calls a tool with its arguments as the literal JSON text a client sent.
func callRaw(t *testing.T, cs *sdk.ClientSession, name, args string) (string, bool) {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &sdk.CallToolParams{Name: name, Arguments: json.RawMessage(args)})
	if err != nil {
		t.Fatalf("%s %s: %v", name, args, err)
	}
	var text strings.Builder
	for _, c := range res.Content {
		if tc, ok := c.(*sdk.TextContent); ok {
			text.WriteString(tc.Text)
		}
	}
	return text.String(), res.IsError
}

func TestIntegerInputsAcceptIntegralNumbers(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "fleet.sysml", "package Fleet {\n    part def Vehicle;\n    part def Vehicular;\n    part car : Vehicle;\n}\n")
	cs := connect(t, Config{Root: root, Groups: []Group{GroupLSP}})

	cases := []struct {
		tool     string
		integer  string
		integral []string
	}{
		{"hover", `{"path":"fleet.sysml","position":{"line":4,"column":16}}`, []string{
			`{"path":"fleet.sysml","position":{"line":4.0,"column":16.0}}`,
			`{"path":"fleet.sysml","position":{"line":4e0,"column":1.6E1}}`,
			`{"path":"fleet.sysml","position":{"line":0.4e1,"column":160e-1}}`,
		}},
		{"definition", `{"path":"fleet.sysml","position":{"line":4,"column":16}}`, []string{
			`{"path":"fleet.sysml","position":{"line":4.0,"column":16.0}}`,
			`{"path":"fleet.sysml","position":{"line":4.00,"column":1.6e+1}}`,
			`{"path":"fleet.sysml","position":{"line":4.0000000000000001,"column":16.0000000000000001}}`,
		}},
		{"workspace_symbols", `{"query":"Veh","limit":1}`, []string{
			`{"query":"Veh","limit":1.0}`,
			`{"query":"Veh","limit":1e0}`,
			`{"query":"Veh","limit":10e-1}`,
			`{"query":"Veh","limit":1.0000000000000001}`,
		}},
	}
	for _, c := range cases {
		want, failed := callRaw(t, cs, c.tool, c.integer)
		if failed {
			t.Fatalf("%s %s: %s", c.tool, c.integer, want)
		}
		for _, args := range c.integral {
			if got, failed := callRaw(t, cs, c.tool, args); failed || got != want {
				t.Errorf("%s %s:\n%s\nwant what %s answers:\n%s", c.tool, args, got, c.integer, want)
			}
		}
	}
	if all, _ := callRaw(t, cs, "workspace_symbols", `{"query":"Veh"}`); !strings.Contains(all, "Vehicular") {
		t.Fatalf("workspace_symbols without a limit does not list Vehicular, so the limit is not observed: %s", all)
	}
	if one, _ := callRaw(t, cs, "workspace_symbols", `{"query":"Veh","limit":1.0}`); strings.Contains(one, "Vehicular") {
		t.Errorf("workspace_symbols with limit 1.0 lists more than one match: %s", one)
	}
}

func TestIntegerInputsRefuseNonIntegralNumbers(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "fleet.sysml", "package Fleet {\n    part def Vehicle;\n    part car : Vehicle;\n}\n")
	cs := connect(t, Config{Root: root, Groups: []Group{GroupLSP}})

	for _, c := range []struct{ tool, args string }{
		{"hover", `{"path":"fleet.sysml","position":{"line":3.5,"column":16}}`},
		{"hover", `{"path":"fleet.sysml","position":{"line":3,"column":16.5}}`},
		{"definition", `{"path":"fleet.sysml","position":{"line":3,"column":165e-1}}`},
		{"definition", `{"path":"fleet.sysml","position":{"line":3.000000000000001,"column":16}}`},
		{"workspace_symbols", `{"query":"Veh","limit":6.5}`},
		{"workspace_symbols", `{"query":"Veh","limit":1e-1}`},
		// Exponents past a float64 or an int64: refused, not a crash.
		{"workspace_symbols", `{"query":"Veh","limit":1e9223372036854775807}`},
		{"hover", `{"path":"fleet.sysml","position":{"line":3e9223372036854775807,"column":16}}`},
	} {
		if got, failed := callRaw(t, cs, c.tool, c.args); !failed {
			t.Errorf("%s %s is accepted:\n%s", c.tool, c.args, got)
		}
	}
}

// The rewrite is the server's, not a tool's: a runtime tool's int64 field takes 2.0 as well.
func TestIntegerInputsAcceptIntegralNumbersInEveryGroup(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "spin.sysml", "package Demo {\n    action def Spin {\n        action step;\n    }\n}\n")
	cs := connect(t, Config{Root: root, Groups: []Group{GroupRuntime}})

	const args = `{"paths":["spin.sysml"],"actionSymbolId":"Demo::Spin","draws":"min","runs":%s}`
	want, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(args, "2"))
	if failed || !strings.Contains(want, "2") {
		t.Fatalf("run_runs with runs 2: %s", want)
	}
	for _, runs := range []string{"2.0", "2e0", "20e-1", "2.00000000000000001"} {
		if got, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(args, runs)); failed || got != want {
			t.Errorf("run_runs with runs %s:\n%s\nwant what runs 2 answers:\n%s", runs, got, want)
		}
	}
	for _, runs := range []string{"2.5", "2e9223372036854775807"} {
		if got, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(args, runs)); !failed {
			t.Errorf("run_runs with runs %s is accepted:\n%s", runs, got)
		}
	}

	// A seed is a uint64, and one past 2^53 is the integer written, not a float64 near it.
	const seeded = `{"paths":["spin.sysml"],"actionSymbolId":"Demo::Spin","runs":2,"seed":%s}`
	for plain, spellings := range map[string][]string{
		"9007199254740993":     {"9007199254740993.0", "9007199254740993e0", "9.007199254740993e15"},
		"9223372036854775807":  {"9223372036854775807.0", "9223372036854775807e0", "9.223372036854775807e18"},
		"9223372036854775808":  {"9223372036854775808.0", "9.223372036854775808e18"},
		"18446744073709551615": {"18446744073709551615.0", "1.8446744073709551615e19"},
	} {
		want, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(seeded, plain))
		if failed {
			t.Fatalf("run_runs with seed %s: %s", plain, want)
		}
		for _, seed := range spellings {
			if got, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(seeded, seed)); failed || got != want {
				t.Errorf("run_runs with seed %s:\n%s\nwant what seed %s answers:\n%s", seed, got, plain, want)
			}
		}
	}

	// A whole number past the field's own type is refused as out of range, in any spelling.
	for _, c := range []string{
		`"runs":9223372036854775808`, `"runs":9223372036854775808.0`, `"runs":3e19`, `"runs":-30000000000000000000`, `"runs":1e30`,
		`"runs":2,"seed":18446744073709551616`, `"runs":2,"seed":18446744073709551616.0`,
		`"runs":2,"seed":3e19`, `"runs":2,"seed":30000000000000000000`, `"runs":2,"seed":1e30`,
	} {
		got, failed := callRaw(t, cs, "run_runs", fmt.Sprintf(`{"paths":["spin.sysml"],"actionSymbolId":"Demo::Spin",%s}`, c))
		if !failed || !strings.Contains(got, "out of range") {
			t.Errorf("run_runs with %s is not refused as out of range:\n%s", c, got)
		}
	}
}

// A real keeps the spelling it came in: -0.0 is still a negative zero when the calculation reads it.
func TestIntegerInputsLeaveRealsAsWritten(t *testing.T) {
	root := t.TempDir()
	writeModel(t, root, "calc.sysml", "package Demo {\n    calc def Same {\n        in x : ScalarValues::Real;\n        return : ScalarValues::Real = x;\n    }\n}\n")
	cs := connect(t, Config{Root: root, Groups: []Group{GroupRuntime}})

	const args = `{"paths":["calc.sysml"],"symbolId":"Demo::Same","arguments":[{"realValue":%s}]}`
	for _, c := range []struct{ real, want string }{{"-0.0", "-0"}, {"0.0", "0"}, {"5.0", "5"}} {
		got, failed := callRaw(t, cs, "evaluate_calc", fmt.Sprintf(args, c.real))
		if failed || !strings.Contains(got, "("+c.want+")") {
			t.Errorf("evaluate_calc with realValue %s:\n%s\nwant (%s)", c.real, got, c.want)
		}
	}
}

// Every tool registers through toolkit.AddTool, the one place a call's reals are read as written.
func TestToolsRegisterThroughToolkit(t *testing.T) {
	direct := regexp.MustCompile(`\b(mcp|sdk)\.AddTool\(`)
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if n := len(direct.FindAll(src, -1)); n > 0 && filepath.ToSlash(path) != "toolkit/numbers.go" {
			t.Errorf("%s registers %d tool(s) with the SDK's AddTool; use toolkit.AddTool", path, n)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
