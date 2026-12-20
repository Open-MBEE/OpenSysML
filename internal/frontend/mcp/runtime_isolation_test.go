package mcp

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
)

// runners are two principals who read the workspace and run its models.
var runners = BearerToken{Authenticator: tokens{
	"key-alice":   {Subject: "alice", Source: "api-key", Scopes: []string{string(catalog.ScopeRead), string(catalog.ScopeExecute)}},
	"key-alice-2": {Subject: "alice", Source: "api-key", Scopes: []string{string(catalog.ScopeRead), string(catalog.ScopeExecute)}},
	"key-bob":     {Subject: "bob", Source: "api-key", Scopes: []string{string(catalog.ScopeRead), string(catalog.ScopeExecute)}},
}}

// TestTwoPrincipalsDoNotShareHeldObjects checks an object one principal instantiates is
// read by that principal alone, with and without the workspace group: another holds its own.
func TestTwoPrincipalsDoNotShareHeldObjects(t *testing.T) {
	const demo = "package Demo { private import ScalarValues::*; part def Vehicle { attribute mass : Real = 1200.0; } part sedan : Vehicle; part coupe : Vehicle; }\n"
	for name, groups := range map[string][]Group{"runtime": {GroupRuntime}, "workspace and runtime": {GroupLSP, GroupRuntime}} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "demo.sysml"), []byte(demo), 0o600); err != nil {
				t.Fatal(err)
			}
			var logs bytes.Buffer
			endpoint, stop := serveHTTPWith(t, Config{Root: root, Groups: groups, Version: "test"}, &logs, "127.0.0.1:0", runners)
			alice, bob := connectAs(t, endpoint, "key-alice"), connectAs(t, endpoint, "key-bob")
			paths := func(object string) map[string]any {
				return map[string]any{"paths": []string{"demo.sysml"}, "object": map[string]any{"path": object}}
			}
			instantiate := func(symbol string) map[string]any {
				return map[string]any{"paths": []string{"demo.sysml"}, "symbolId": symbol}
			}

			if res := call(t, alice, "instantiate", instantiate("Demo::sedan"), nil); res.IsError {
				t.Fatalf("alice instantiate: %s", resultText(res))
			}
			if res := call(t, bob, "instance_paths", paths("Demo::sedan"), nil); !res.IsError {
				t.Errorf("bob, who instantiated nothing, reads alice's object: %s", resultText(res))
			}
			// The builder reads its object, in this session and in another of its own.
			for who, cs := range map[string]*sdk.ClientSession{"alice": alice, "alice's second session": connectAs(t, endpoint, "key-alice-2")} {
				if res := call(t, cs, "instance_paths", paths("Demo::sedan"), nil); res.IsError || !strings.Contains(resultText(res), "Demo::sedan") {
					t.Errorf("%s instance_paths = %s; want her object", who, resultText(res))
				}
			}
			// Another principal's objects neither displace the first's nor are read by it.
			for _, symbol := range []string{"Demo::sedan", "Demo::coupe"} {
				if res := call(t, bob, "instantiate", instantiate(symbol), nil); res.IsError {
					t.Fatalf("bob instantiate %s: %s", symbol, resultText(res))
				}
			}
			if res := call(t, alice, "instance_paths", paths("#1"), nil); res.IsError || !strings.Contains(resultText(res), "Demo::sedan") {
				t.Errorf("alice's first object after bob instantiated = %s; want Demo::sedan", resultText(res))
			}
			if res := call(t, alice, "instance_paths", paths("Demo::coupe"), nil); !res.IsError {
				t.Errorf("alice reads bob's object: %s", resultText(res))
			}
			if res := call(t, alice, "instance_paths", paths("#2"), nil); !res.IsError {
				t.Errorf("alice reads bob's second object by id: %s", resultText(res))
			}
			if err := stop(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
