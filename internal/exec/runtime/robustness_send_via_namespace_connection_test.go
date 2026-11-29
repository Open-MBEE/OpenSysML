package runtime

import (
	"errors"
	"testing"
)

// namespaceConnectionHead declares two parts at package level: a sender with a port
// the performed action sends through, and a receiver whose machine counts what arrives.
const namespaceConnectionHead = `
	package test {
		private import ScalarValues::*;
		item def Ping;
		port def Wire { in item request : Ping; }
		part system {
			port inp : Wire;
			exhibit state m {
				attribute heard : Integer = 0;
				entry; then waiting;
				state waiting;
				state counted;
				transition first waiting accept Ping via inp
					do assign heard := heard + 1
					then counted;
			}
		}
		part operator {
			port outp : ~Wire;
			perform action go {
				first start;
				then action p send new Ping() via outp;
				then done;
			}
		}
`

// TestRuntimeRobustnessSendViaNamespaceConnection: a `send … via p` of a part declared in a
// package routes over the connections that package declares at its own level, as it routes
// over those a type declares; with none, the send stays unroutable.
func TestRuntimeRobustnessSendViaNamespaceConnection(t *testing.T) {
	t.Run("a_package_level_interface_delivers_the_send", func(t *testing.T) {
		src := namespaceConnectionHead + `
		interface link connect operator.outp to system.inp;
	}`
		file := parseAndBuild(t, src)
		idx, _, ctx := buildRuntime(t, "<test>", file)
		if _, err := instantiateReporting(ctx, oneSymbol(t, idx, "test::operator")); err != nil {
			t.Fatalf("instantiate: %v", err)
		}
		ids := ctx.occurrences[oneSymbol(t, idx, "test::system")]
		if len(ids) != 1 {
			t.Fatalf("occurrences[system] = %v, want the receiver the connection reaches", ids)
		}
		system, ok := ctx.Instance(ids[0])
		if !ok {
			t.Fatalf("system object #%d not found", ids[0])
		}
		if got := heardBy(t, ctx, system, "m"); got != 1 {
			t.Fatalf("system.m.heard = %d, want 1: the send did not arrive", got)
		}
	})

	t.Run("without_a_connection_the_send_is_unroutable", func(t *testing.T) {
		src := namespaceConnectionHead + `
	}`
		_, _, err := instantiateInSource(t, src, "test::operator")
		if !errors.Is(err, errUnroutableSend) {
			t.Fatalf("err = %v, want errUnroutableSend", err)
		}
	})
}
