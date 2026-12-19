package runtime

import (
	"errors"
	"fmt"
	"testing"
)

// TestRuntimeRobustnessVariantSelection covers which variation a selection made
// with no selecting object applies to.
func TestRuntimeRobustnessVariantSelection(t *testing.T) {
	t.Run("same_named_variation_elsewhere", testSameNamedVariationElsewhere)
	t.Run("same_named_variation_interface_elsewhere", testSameNamedVariationInterfaceElsewhere)
	t.Run("same_named_variation_interface_of_another_action", testSameNamedVariationInterfaceOfAnotherAction)
}

// unselectedRoute is a machine nothing selects a variant of `link` for; its guard
// reads, with no object, another namespace's `link` bound to a variant named `direct`.
const unselectedRoute = `
	package Demo {
		item def Ping;
		port def PingPort { in item ping : Ping; }

		%s

		state def Route {
			port outPort : PingPort;
			port inPort : PingPort;
			port bypass : PingPort;

			variation interface link {
				variant interface direct connect outPort to inPort;
				variant interface indirect connect outPort to bypass;
			}

			entry; then begin;
			state begin;
			state sending { entry send new Ping() via outPort; }
			state arrived;
			state diverted;
			transition first begin if %s then sending;
			transition first sending accept Ping via inPort then arrived;
			transition first sending accept Ping via bypass then diverted;
		}
	}`

// testSameNamedVariationElsewhere: a selection applies to the variation it was made on
// (SysML v2 §7.20), so one sharing only its name and a variant's name routes nothing.
func testSameNamedVariationElsewhere(t *testing.T) {
	for _, tt := range []struct{ name, elsewhere, guard string }{
		{
			"variation_usage",
			`package Config {
				abstract part family {
					variation attribute link {
						variant attribute direct;
						variant attribute indirect;
					}
				}
				part chosen :> family { attribute :>> link = link::direct; }
			}`,
			`Config::chosen::link == Config::family::link::direct`,
		},
		{
			"feature_typed_by_a_variation_definition",
			`package Other {
				variation attribute def LinkKind {
					variant attribute direct;
					variant attribute indirect;
				}
			}
			package Config {
				attribute link : Other::LinkKind = Other::LinkKind::direct;
			}`,
			`Config::link == Other::LinkKind::direct`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := stateRunErrorForSource(t, "Route", fmt.Sprintf(unselectedRoute, tt.elsewhere, tt.guard))
			if !errors.Is(err, errUnroutableSend) {
				t.Errorf("Route ran to %v, want errUnroutableSend: nothing selected a variant of Route::link", err)
			}
		})
	}
}

// testSameNamedVariationInterfaceElsewhere: of two machines each declaring a
// `variation interface link`, only the one whose variation was selected routes its send.
func testSameNamedVariationInterfaceElsewhere(t *testing.T) {
	const route = `
		state def Route {
			port outPort : PingPort;
			port inPort : PingPort;
			port bypass : PingPort;

			variation interface link {
				variant interface direct connect outPort to inPort;
				variant interface indirect connect outPort to bypass;
			}

			entry; then sending;
			state sending { entry send new Ping() via outPort; }
			state arrived;
			transition first sending accept Ping via inPort then arrived;
		}`
	src := `
	package Demo {
		item def Ping;
		port def PingPort { in item ping : Ping; }
		package Near {` + route + `}
		package Far {` + route + `}
	}`
	for _, tt := range []struct {
		machine string
		routed  bool
	}{{"Demo::Near::Route", true}, {"Demo::Far::Route", false}} {
		t.Run(tt.machine, func(t *testing.T) {
			idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
			ctx.selectVariant(variantSelection{variation: oneSymbol(t, idx, "Demo::Near::Route::link")}, "direct")
			exec, err := newStateExecutor(ctx, oneSymbol(t, idx, tt.machine), nil)
			if err == nil {
				err = exec.initialize()
			}
			if err == nil {
				err = exec.RunToCompletion()
			}
			if tt.routed && err != nil {
				t.Errorf("%s: %v, want its send routed through the selected variant", tt.machine, err)
			}
			if !tt.routed && !errors.Is(err, errUnroutableSend) {
				t.Errorf("%s ran to %v, want errUnroutableSend: the selection was made on Near::Route::link", tt.machine, err)
			}
		})
	}
}

// testSameNamedVariationInterfaceOfAnotherAction: an action's send is routed by the
// selection made on its own `variation interface link`, not on another action's.
func testSameNamedVariationInterfaceOfAnotherAction(t *testing.T) {
	const pipeline = `
		action pipeline {
			port outPort;
			port inPort;
			variation interface link {
				variant interface direct connect outPort to inPort;
			}
			first start;
			action sender { send 42 via outPort; }
			action reader accept msg : Integer via inPort;
			done;
			succession first start then sender;
			succession first sender then reader;
			succession first reader then done;
		}`
	src := `
	package Demo {
		package Near {` + pipeline + `}
		package Far {` + pipeline + `}
	}`
	for _, tt := range []struct {
		action string
		routed bool
	}{{"Demo::Near::pipeline", true}, {"Demo::Far::pipeline", false}} {
		t.Run(tt.action, func(t *testing.T) {
			idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, src))
			ctx.selectVariant(variantSelection{variation: oneSymbol(t, idx, "Demo::Near::pipeline::link")}, "direct")
			_, err := ctx.ExecuteAction(oneSymbol(t, idx, tt.action))
			if tt.routed && err != nil {
				t.Errorf("%s: %v, want its send routed through the selected variant", tt.action, err)
			}
			if !tt.routed && !errors.Is(err, errUnroutableSend) {
				t.Errorf("%s ran to %v, want errUnroutableSend: the selection was made on Near::pipeline::link", tt.action, err)
			}
		})
	}
}
