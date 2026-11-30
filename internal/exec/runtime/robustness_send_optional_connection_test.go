package runtime

import (
	"errors"
	"strings"
	"testing"
)

// TestRuntimeRobustnessSendOptionalConnection: a send through a port only an empty optional
// connection usage names fails as a typed error naming the port; never delivered or dropped.
func TestRuntimeRobustnessSendOptionalConnection(t *testing.T) {
	t.Run("unbound_optional_connection_is_unroutable", testUnboundOptionalConnectionIsUnroutable)
	t.Run("optional_connection_with_a_subsetter_routes", testOptionalConnectionWithASubsetterRoutes)
}

const optionalConnectionHead = `
	package test {
		item def Ping;
		port def Wire { in item request : Ping; }
		part def Box {
			part system {
				port inp : Wire;
			}
			part operator {
				port outp : ~Wire;
				perform action go {
					first start;
					then action p send new Ping() via outp;
					then done;
				}
			}
			interface link [0..*] connect operator.outp to system.inp;
`

// testUnboundOptionalConnectionIsUnroutable: `[0..*]` with nothing binding it holds no connector.
func testUnboundOptionalConnectionIsUnroutable(t *testing.T) {
	_, _, err := instantiateInSource(t, optionalConnectionHead+"}\n}", "test::Box")
	if !errors.Is(err, errUnroutableSend) {
		t.Fatalf("err = %v, want errUnroutableSend", err)
	}
	if !strings.Contains(err.Error(), `"outp"`) {
		t.Errorf("err = %v, want it to name the port", err)
	}
}

// testOptionalConnectionWithASubsetterRoutes: a subsetting connection makes the same usage present.
func testOptionalConnectionWithASubsetterRoutes(t *testing.T) {
	src := optionalConnectionHead + `
			interface wired :> link connect operator.outp to system.inp;
		}
	}`
	if _, _, err := instantiateInSource(t, src, "test::Box"); err != nil {
		t.Fatalf("instantiate: %v", err)
	}
}
