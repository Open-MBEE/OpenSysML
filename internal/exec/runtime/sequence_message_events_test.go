package runtime

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// A message stating no `from` and `to` runs between the events of the lifelines that reference its source and
// target events (SysML 7.9.5), or between those its body binds (SysML 8.4.12.2).
func TestOccurrenceRunsAMessageBetweenTheEventsGivingItsEnds(t *testing.T) {
	tests := []struct{ name, occurrence, body, from, to string }{
		{"unnamed events", "Seq", `part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;`, "client.(ping.sourceEvent)", "server.(ping.targetEvent)"},
		{"named events", "Seq", `part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping;`, "client.sent", "server.got"},
		{"events of the occurrences at its ends", "Seq", `part client { event occurrence sent references ping.source; }
			part server { event occurrence got references ping.target; }
			message ping of Ping;`, "client.sent", "server.got"},
		{"its own event before the occurrence at that end", "Seq", `part other { event occurrence during references ping.source; }
			part client { event occurrence sent references ping.sourceEvent; }
			part server { event occurrence got references ping.targetEvent; }
			message ping of Ping;`, "client.sent", "server.got"},
		{"parameters of its body", "Seq", `part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of Ping { in :>> sourceEvent = client.sent; in :>> targetEvent = server.got; }`, "client.sent", "server.got"},
		{"inherited", "Der", `part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;`, "client.(ping.sourceEvent)", "server.(ping.targetEvent)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
				item def Ping;
				occurrence def Seq { `+tt.body+` }
				occurrence def Der :> Seq;
			}`))
			run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), tt.occurrence, ast.DefOccurrence))
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if len(run.Transfers) != 1 {
				t.Fatalf("transfers = %v, want the one message", transferNames(run))
			}
			if tr := run.Transfers[0]; tr.Name != "ping" || tr.FromEvent != tt.from || tr.ToEvent != tt.to {
				t.Errorf("%s runs %s -> %s, want ping from %s to %s", tr.Name, tr.FromEvent, tr.ToEvent, tt.from, tt.to)
			}
		})
	}
}

// A message redefining an inherited one is that message in the specialization (KerML 7.3.4.5): it runs once,
// between the events referencing the one it redefines.
func TestOccurrenceRunsARedefinedMessageOnce(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
		item def Ping;
		occurrence def Base {
			part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;
		}
		occurrence def Der :> Base { message pinged :>> ping; }
	}`))
	run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Der", ast.DefOccurrence))
	if err != nil {
		t.Fatalf("ExecuteOccurrence: %v", err)
	}
	if got := transferNames(run); !slices.Equal(got, []string{"pinged"}) {
		t.Errorf("transfers = %v, want [pinged]", got)
	}
}

// A message redefining one that states its ends, itself stating none, runs between those ends (KerML 7.3.4.5).
func TestOccurrenceRunsARedefiningMessageBetweenTheEndsTheRedefinedOneStates(t *testing.T) {
	tests := []struct{ name, message string }{
		{"from and to", `message ping of Ping from client.sent to server.got;`},
		{"parameters of its body", `message ping of Ping { in :>> sourceEvent = client.sent; in :>> targetEvent = server.got; }`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
				item def Ping;
				occurrence def Base {
					part client { event occurrence sent; }
					part server { event occurrence got; }
					`+tt.message+`
				}
				occurrence def Der :> Base { message pinged :>> ping; }
			}`))
			run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Der", ast.DefOccurrence))
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if len(run.Transfers) != 1 {
				t.Fatalf("transfers = %v, want the one message", transferNames(run))
			}
			if tr := run.Transfers[0]; tr.Name != "pinged" || tr.FromEvent != "client.sent" || tr.ToEvent != "server.got" {
				t.Errorf("%s runs %s -> %s, want pinged from client.sent to server.got", tr.Name, tr.FromEvent, tr.ToEvent)
			}
		})
	}
}

// A `then` between events with no name of their own orders the messages they give ends to, whatever order the
// messages are declared in.
func TestOccurrenceOrdersMessagesByAThenBetweenUnnamedEvents(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
		item def Ping;
		item def Pong;
		occurrence def Seq {
			part client { event reply.targetEvent; }
			part server { event request.targetEvent; then event reply.sourceEvent; }
			part asker { event request.sourceEvent; }
			message reply of Pong;
			message request of Ping;
		}
	}`))
	run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Seq", ast.DefOccurrence))
	if err != nil {
		t.Fatalf("ExecuteOccurrence: %v", err)
	}
	if got := transferNames(run); !slices.Equal(got, []string{"request", "reply"}) {
		t.Errorf("transfers = %v, want [request reply]", got)
	}
}

// An event with a short name is registered under both its names and is one event of its lifeline, so what it
// performs is performed once.
func TestSequenceGraphHoldsAShortNamedEventOnce(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
		item def Ping;
		action def Log;
		occurrence def Seq {
			part client { event occurrence <s> sent; }
			part server { event occurrence <g> got { perform action log : Log; } }
			message ping of Ping from client.sent to server.got;
		}
	}`))
	graph, err := lower.ToSequenceGraph(findSymbolByName(idx.DocumentRoot("<test>"), "Seq", ast.DefOccurrence), ctx.Resolver())
	if err != nil {
		t.Fatalf("ToSequenceGraph: %v", err)
	}
	var events []string
	for _, ev := range graph.Events {
		events = append(events, ev.Text())
	}
	if !slices.Equal(events, []string{"client.sent", "server.got"}) {
		t.Errorf("events = %v, want [client.sent server.got]", events)
	}
}

// An action an event performs, or a constraint it asserts, is registered under both its names when it has a short
// one and is performed, or checked, once.
func TestSequenceGraphHoldsAShortNamedPerformOrAssertOfAnEventOnce(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
		item def Ping;
		action def Log;
		occurrence def Seq {
			part client { event occurrence sent; }
			part server {
				event occurrence got {
					perform action <l> log : Log;
					assert constraint <c> checked { true }
				}
			}
			message ping of Ping from client.sent to server.got;
		}
	}`))
	graph, err := lower.ToSequenceGraph(findSymbolByName(idx.DocumentRoot("<test>"), "Seq", ast.DefOccurrence), ctx.Resolver())
	if err != nil {
		t.Fatalf("ToSequenceGraph: %v", err)
	}
	for _, ev := range graph.Events {
		if ev.Text() != "server.got" {
			continue
		}
		if len(ev.Performs) != 1 || len(ev.Asserts) != 1 {
			t.Errorf("server.got performs %d actions and asserts %d constraints, want 1 and 1", len(ev.Performs), len(ev.Asserts))
		}
		return
	}
	t.Error("the graph holds no event server.got")
}

// A message with a short name is registered under both its names and is one message, run once, whether it states
// its ends or events give them.
func TestOccurrenceRunsAShortNamedMessageOnce(t *testing.T) {
	tests := []struct{ name, body string }{
		{"stated ends", `part client { event occurrence sent; }
			part server { event occurrence got; }
			message <m> ping of Ping from client.sent to server.got;`},
		{"ends given by events", `part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message <m> ping of Ping;`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t,
				`package test { item def Ping; occurrence def Seq { `+tt.body+` } }`))
			run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Seq", ast.DefOccurrence))
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if got := transferNames(run); !slices.Equal(got, []string{"ping"}) {
				t.Errorf("transfers = %v, want [ping]", got)
			}
		})
	}
}

// An occurrence usage typed by an interaction whose lifelines hold only unnamed events uses that interaction.
func TestOccurrencePerformsANestedInteractionOfUnnamedEvents(t *testing.T) {
	idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
		item def Ping;
		occurrence def Sub {
			part client { event ping.sourceEvent; }
			part server { event ping.targetEvent; }
			message ping of Ping;
		}
		occurrence def Outer { occurrence sub : Sub; }
	}`))
	run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Outer", ast.DefOccurrence))
	if err != nil {
		t.Fatalf("ExecuteOccurrence: %v", err)
	}
	if got := transferNames(run); !slices.Equal(got, []string{"ping"}) {
		t.Errorf("transfers = %v, want [ping]", got)
	}
}

// A message redefining another and stating no payload carries the payload the redefined one states, its type and
// its value alike (KerML 7.3.4.5), read where that message states it; one stating its own carries that.
func TestOccurrenceTransfersThePayloadTheRedefinedMessageStates(t *testing.T) {
	const base = `item def Ping;
		item def Pong :> Ping;
		occurrence def Base {
			part client { event occurrence sent; event occurrence sent2; }
			part server { event occurrence got; }
			message ping of Ping from client.sent to server.got;
		}
		occurrence def BaseVal {
			attribute v : ScalarValues::Integer = 42;
			part client { event occurrence sent; }
			part server { event occurrence got; }
			message ping of p : ScalarValues::Integer = v from client.sent to server.got;
		}`
	tests := []struct {
		name, occurrence, model, signal string
		value                           int64
	}{
		{"renamed", "Der", base + `occurrence def Der :> Base { message pinged :>> ping; }`, "test::Ping", 0},
		{"through two redefinitions", "Der2", base + `occurrence def Der :> Base { message pinged :>> ping; }
			occurrence def Der2 :> Der { message pinged2 :>> pinged; }`, "test::Ping", 0},
		{"restating its ends", "Der", base + `occurrence def Der :> Base { message pinged :>> ping from client.sent2 to server.got; }`, "test::Ping", 0},
		{"unnamed", "Der", base + `occurrence def Der :> Base { message :>> ping; }`, "test::Ping", 0},
		{"a payload with a value", "DerVal", base + `occurrence def DerVal :> BaseVal { message pinged :>> ping; }`, "", 42},
		{"from another package", "Der", `package Lib {` + base + `}
			item def Ping;
			occurrence def Der :> Lib::Base { message pinged :>> ping; }`, "test::Lib::Ping", 0},
		{"a value from another package", "DerVal", `package Lib {` + base + `}
			attribute v : ScalarValues::Integer = 7;
			occurrence def DerVal :> Lib::BaseVal { message pinged :>> ping; }`, "", 42},
		{"its own", "Der", base + `occurrence def Der :> Base { message pinged :>> ping of Pong; }`, "test::Pong", 0},
		{"a value under a payload it restates", "DerVal", base + `occurrence def DerVal :> BaseVal { message pinged :>> ping of p : ScalarValues::Integer; }`, "ScalarValues::Integer", 42},
		{"a value under a type it restates", "DerVal", base + `occurrence def DerVal :> BaseVal { message pinged :>> ping of ScalarValues::Integer; }`, "ScalarValues::Integer", 42},
		{"a value through a restated payload", "DerVal2", base + `occurrence def DerVal :> BaseVal { message pinged :>> ping of p : ScalarValues::Integer; }
			occurrence def DerVal2 :> DerVal { message pinged2 :>> pinged; }`, "ScalarValues::Integer", 42},
		{"its own value", "DerVal", base + `occurrence def DerVal :> BaseVal { message pinged :>> ping of p : ScalarValues::Integer = 7; }`, "ScalarValues::Integer", 7},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {`+tt.model+`}`))
			run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), tt.occurrence, ast.DefOccurrence))
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if len(run.Transfers) != 1 {
				t.Fatalf("transfers = %v, want one", transferNames(run))
			}
			msg := run.Transfers[0].Message
			if got := idx.QualifiedIdentity(msg.Signal); tt.signal != "" && got != tt.signal {
				t.Errorf("signal = %q (type %q), want %s", got, msg.SignalType, tt.signal)
			}
			if tt.value != 0 && (msg.Value == nil || msg.Value.Const.Int != tt.value) {
				t.Errorf("value = %v, want %d", msg.Value, tt.value)
			}
		})
	}
}

// A message redefining several messages conforms to each (KerML 7.3.4.5, 7.3.4.4): it posts the stated
// payload type conforming to all the others, whatever the order or depth it is stated at, and ends where
// they all end unless it states its own ends.
func TestOccurrenceTransfersWhatEveryRedefinedMessageAgreesOn(t *testing.T) {
	const parts = `part client { event occurrence sent; event occurrence sent2; }
		part server { event occurrence got; event occurrence got2; }`
	model := func(types, old, b, bEnds, m string) string {
		generals := "A, B"
		if strings.Contains(m, "c, ") || strings.HasSuffix(m, ", c") {
			generals += ", C"
		}
		return `item def X; ` + types + `
			occurrence def Old { ` + parts + ` message old of ` + old + ` from client.sent to server.got; }
			occurrence def A :> Old { message a :>> old; }
			occurrence def B { ` + parts + ` message b of ` + b + ` ` + bEnds + `; }
			occurrence def C { ` + parts + ` message c of Z from client.sent to server.got; }
			occurrence def Der :> ` + generals + ` { message m :>> ` + m + `; }`
	}
	const same, other = "from client.sent to server.got", "from client.sent2 to server.got2"
	const unrelated, special = `item def Y; item def Z :> X, Y;`, `item def Y :> X; item def Z :> Y;`
	tests := []struct {
		name, model, signal, from string
		want                      error
	}{
		{"unrelated types", model(unrelated, "X", "Y", same, "a, b"), "", "", lower.ErrMessagePayloadConflict},
		{"unrelated types, reversed", model(unrelated, "X", "Y", same, "b, a"), "", "", lower.ErrMessagePayloadConflict},
		{"a more specific type", model(special, "X", "Y", same, "a, b"), "test::Y", "client.sent", nil},
		{"a more specific type, reversed", model(special, "X", "Y", same, "b, a"), "test::Y", "client.sent", nil},
		{"different ends", model(special, "X", "Y", other, "a, b"), "", "", lower.ErrMessageEndConflict},
		{"different ends, reversed", model(special, "X", "Y", other, "b, a"), "", "", lower.ErrMessageEndConflict},
		{"the more specific type stated deeper", model(special, "Y", "X", same, "a, b"), "test::Y", "client.sent", nil},
		{"the more specific type stated deeper, reversed", model(special, "Y", "X", same, "b, a"), "test::Y", "client.sent", nil},
		{"its own type conforming to unrelated ones", model(unrelated, "X", "Y", same, "a, b of Z"), "test::Z", "client.sent", nil},
		{"its own type conforming to one only", model(unrelated+` item def W :> X;`, "X", "Y", same, "a, b of W"), "", "", lower.ErrMessagePayloadConflict},
		{"its own ends over different ones", model(special, "X", "Y", other, "a, b from client.sent2 to server.got"), "test::Y", "client.sent2", nil},
		{"three messages", model(special, "X", "Y", same, "a, b, c"), "test::Z", "client.sent", nil},
		{"three messages, one unrelated", model(`item def Y :> X; item def Z;`, "X", "Y", same, "c, b, a"), "", "", lower.ErrMessagePayloadConflict},
		{"one message by two paths", `item def X;
			occurrence def Old { ` + parts + ` message old of X from client.sent to server.got; }
			occurrence def A :> Old { message a :>> old; }
			occurrence def A2 :> Old { message a2 :>> old; }
			occurrence def Der :> A, A2 { message m :>> a, a2; }`, "test::X", "client.sent", nil},
		{"two bound values", `occurrence def P { ` + parts + ` message p of v : ScalarValues::Integer = 1 from client.sent to server.got; }
			occurrence def Q { ` + parts + ` message q of v : ScalarValues::Integer = 2 from client.sent to server.got; }
			occurrence def Der :> P, Q { message m :>> p, q; }`, "", "", lower.ErrMessagePayloadConflict},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {`+tt.model+`}`))
			der := findSymbolByName(idx.DocumentRoot("<test>"), "Der", ast.DefOccurrence)
			run, err := ctx.ExecuteOccurrence(der)
			if tt.want != nil {
				if !errors.Is(err, tt.want) {
					t.Fatalf("error = %v, want %v", err, tt.want)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if len(run.Transfers) != 1 {
				t.Fatalf("transfers = %v, want one", transferNames(run))
			}
			if got := idx.QualifiedIdentity(run.Transfers[0].Message.Signal); got != tt.signal {
				t.Errorf("signal = %q, want %s", got, tt.signal)
			}
			graph, err := lower.ToSequenceGraph(der, ctx.Resolver())
			if err != nil {
				t.Fatalf("ToSequenceGraph: %v", err)
			}
			if got := graph.Transfers[0].From.Text(); got != tt.from {
				t.Errorf("source = %s, want %s", got, tt.from)
			}
		})
	}
}

// A payload of several types conforms to a redefined one when each type of that one is met by one of its
// own, however they are listed (KerML 7.3.4.2). A bound payload value wins over a default the other
// redefined messages give, and a default applies only where none binds (KerML 7.4.11, 8.3.4.8.6).
func TestOccurrenceTransfersSeveralTypedAndDefaultedPayloads(t *testing.T) {
	const parts = `part client { event occurrence sent; } part server { event occurrence got; }`
	const ends = ` from client.sent to server.got; }`
	typed := func(base, own string) string {
		return `item def X; item def Y; item def W; item def XSub :> X;
			occurrence def Base { ` + parts + ` message ping of ` + base + ends + `
			occurrence def Der :> Base { message pinged :>> ping of ` + own + `; }`
	}
	valued := func(p, q, m string) string {
		return `occurrence def P { ` + parts + ` message a of p : ScalarValues::Integer ` + p + ends + `
			occurrence def Q { ` + parts + ` message b of p : ScalarValues::Integer ` + q + ends + `
			occurrence def Der :> P, Q { message m :>> ` + m + `; }`
	}
	tests := []struct {
		name, model string
		value       int64
		want        error
		message     string
	}{
		{"the required type listed second", typed("Y", "p : X, Y"), 0, nil, ""},
		{"the required type listed first", typed("Y", "p : Y, X"), 0, nil, ""},
		{"a specialization of the required type among several", typed("X", "p : Y, XSub"), 0, nil, ""},
		{"several required types", typed("p : X, Y", "p : Y, W, XSub"), 0, nil, ""},
		{"several required types, reversed", typed("p : Y, X", "p : XSub, W, Y"), 0, nil, ""},
		{"several required types, one unmet", typed("p : X, Y", "p : W, X"), 0, lower.ErrMessagePayloadConflict, "conforms to the others"},
		{"a default and a bound value", valued("default = 1", "= 42", "a, b"), 42, nil, ""},
		{"a bound value and a default", valued("default = 1", "= 42", "b, a"), 42, nil, ""},
		{"one default", valued("default = 1", "", "a, b"), 1, nil, ""},
		{"two different defaults", valued("default = 1", "default = 2", "a, b"), 0, lower.ErrMessagePayloadConflict, "each give it a default value, and none binds one"},
		{"two bound values", valued("= 1", "= 2", "a, b"), 0, lower.ErrMessagePayloadConflict, "each bind a value to it"},
		{"its own value over a default", valued("default = 1", "default = 2", "a, b of p : ScalarValues::Integer = 7"), 7, nil, ""},
		{"a bound value over its own default", valued("default = 1", "= 42", "a, b of p : ScalarValues::Integer default = 7"), 42, nil, ""},
		{"its own default over two defaults", valued("default = 1", "default = 2", "a, b of p : ScalarValues::Integer default = 7"), 7, nil, ""},
		{"a bound value over the default of the message redefining it", `occurrence def BaseBound { ` + parts + ` message a of p : ScalarValues::Integer = 42` + ends + `
			occurrence def Der :> BaseBound { message m :>> a of p : ScalarValues::Integer default = 1; }`, 42, nil, ""},
		{"a bound value over a default between it and the message", `occurrence def BaseBound { ` + parts + ` message a of p : ScalarValues::Integer = 42` + ends + `
			occurrence def MidDef :> BaseBound { message b :>> a of p : ScalarValues::Integer default = 1; }
			occurrence def Der :> MidDef { message m :>> b; }`, 42, nil, ""},
		{"a bound value between a default and the message", `occurrence def BaseDef { ` + parts + ` message a of p : ScalarValues::Integer default = 1` + ends + `
			occurrence def MidBound :> BaseDef { message b :>> a of p : ScalarValues::Integer = 42; }
			occurrence def Der :> MidBound { message m :>> b; }`, 42, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {`+tt.model+`}`))
			run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Der", ast.DefOccurrence))
			if tt.want != nil {
				if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.message) {
					t.Fatalf("error = %v, want %v saying %q", err, tt.want, tt.message)
				}
				return
			}
			if err != nil {
				t.Fatalf("ExecuteOccurrence: %v", err)
			}
			if len(run.Transfers) != 1 {
				t.Fatalf("transfers = %v, want one", transferNames(run))
			}
			msg := run.Transfers[0].Message
			if msg.Signal == nil {
				t.Errorf("the message is typed by no payload type")
			}
			if tt.value != 0 && (msg.Value == nil || msg.Value.Const.Int != tt.value) {
				t.Errorf("value = %v, want %d", msg.Value, tt.value)
			}
		})
	}
}

// A payload of several types is an instance of each (KerML 7.3.4.2), so the message posted carries them all
// and an accept typed by any of them, or by a supertype of one, takes it, in whatever order they are listed.
func TestOccurrencePostsEveryTypeOfASeveralTypedPayload(t *testing.T) {
	const ends = ` from client.sent to server.got; }`
	const head = `item def S; item def X :> S; item def Y; item def Z;
		action def RecvX { accept x : X; }
		action def RecvY { accept y : Y; }
		action def RecvS { accept s : S; }
		action def RecvZ { accept z : Z; }
		occurrence def Base { part client { event occurrence sent; } part server { event occurrence got; }
			message ping of Y` + ends
	models := []struct{ name, model string }{
		{"its own, X first", `occurrence def Der { part client { event occurrence sent; } part server { event occurrence got; }
			message ping of p : X, Y` + ends},
		{"its own, Y first", `occurrence def Der { part client { event occurrence sent; } part server { event occurrence got; }
			message ping of p : Y, X` + ends},
		{"over a redefined one, X first", `occurrence def Der :> Base { message pinged :>> ping of p : X, Y; }`},
		{"over a redefined one, Y first", `occurrence def Der :> Base { message pinged :>> ping of p : Y, X; }`},
	}
	for _, m := range models {
		for _, accept := range []struct {
			action string
			taken  bool
		}{{"RecvX", true}, {"RecvY", true}, {"RecvS", true}, {"RecvZ", false}} {
			t.Run(m.name+"/"+accept.action, func(t *testing.T) {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {`+head+m.model+`}`))
				root := idx.DocumentRoot("<test>")
				run, err := ctx.ExecuteOccurrence(findSymbolByName(root, "Der", ast.DefOccurrence))
				if err != nil {
					t.Fatalf("ExecuteOccurrence: %v", err)
				}
				if len(run.Transfers) != 1 {
					t.Fatalf("transfers = %v, want one", transferNames(run))
				}
				msg := run.Transfers[0].Message
				msg.Object, msg.Delivery = 0, 0
				_, _, err = ctx.ExecuteActionWithEvents(findSymbolByName(root, accept.action, ast.DefAction), nil, nil, []Message{msg})
				if taken := err == nil; taken != accept.taken {
					t.Errorf("taken = %v (%v), want %v", taken, err, accept.taken)
				}
			})
		}
	}
}

// A message's transfer runs from its source event to its target event (SysML
// 9.2.9.2.3), so an accept performed at an earlier event of the receiving lifeline
// takes another message, or waits, and never the one in flight to a later event.
func TestOccurrenceHoldsAMessageForItsTargetEvent(t *testing.T) {
	const fed = `part client { event occurrence sent;
			then event occurrence feed { perform action s : SendY { in target = server; } } }
		part server { event occurrence early { perform action r : RecvY; } then event occurrence got; }
		first client.feed then server.early;`
	const unfed = `part client { event occurrence sent; }
		part server { event occurrence early { perform action r : RecvY; } then event occurrence got; }
		first client.sent then server.early;`
	for _, payload := range []string{"p : X, Y", "p : Y, X", "Y", "p : Y"} {
		for _, c := range []struct {
			name, body string
			wantErr    error
		}{{"an accept fed by a send", fed, nil}, {"an accept nothing feeds", unfed, ErrAcceptDeadlock}} {
			t.Run(payload+"/"+c.name, func(t *testing.T) {
				idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
					item def X; item def Y;
					action def SendY { in target; send new Y() to target; }
					action def RecvY { accept y : Y; }
					occurrence def Der { `+c.body+`
						message ping of `+payload+` from client.sent to server.got;
					}
				}`))
				run, err := ctx.ExecuteOccurrence(findSymbolByName(idx.DocumentRoot("<test>"), "Der", ast.DefOccurrence))
				if !errors.Is(err, c.wantErr) || errors.Is(err, errTransferLost) {
					t.Fatalf("ExecuteOccurrence: %v, want %v", err, c.wantErr)
				}
				if c.wantErr != nil {
					return
				}
				if got := transferNames(run); !slices.Equal(got, []string{"ping"}) {
					t.Errorf("transfers = %v, want ping", got)
				}
				if tr := run.Transfers[0]; tr.ToEvent != "server.got" || tr.Message.EventName != "ping" {
					t.Errorf("ping taken at %s as %s, want at server.got", tr.ToEvent, tr.Message.EventName)
				}
				if pending := ctx.PendingMessages(); len(pending) != 0 {
					t.Errorf("%d messages left in flight, want the accept to have taken the sent one", len(pending))
				}
			})
		}
	}
}

// A port whose inward feature is typed receives a message of several types by any
// of them, whichever the message is held as first, and refuses one of none.
func TestTypedPortReceivesASeveralTypedMessageByAnyOfItsTypes(t *testing.T) {
	idx, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, `package test {
		item def S; item def X :> S; item def Y; item def Z;
		port def PX { in item x : X; } port def PY { in item y : Y; }
		port def PS { in item s : S; } port def PZ { in item z : Z; }
		part def Server { port px : PX; port py : PY; port ps : PS; port pz : PZ; }
	}`))
	root := idx.DocumentRoot("<test>")
	def := func(name string) *symbols.Symbol {
		t.Helper()
		sym := findSymbolByName(root, name, ast.DefItem)
		if sym == nil {
			t.Fatalf("no %s", name)
		}
		return sym
	}
	server := findSymbolByName(root, "Server", ast.DefPart)
	for _, c := range []struct {
		port              string
		receives, refuses bool
	}{{"px", true, false}, {"py", true, false}, {"ps", true, false}, {"pz", false, true}} {
		for _, msg := range []Message{
			{SignalType: "X", Signal: def("X"), Signals: []*symbols.Symbol{def("Y")}},
			{SignalType: "Y", Signal: def("Y"), Signals: []*symbols.Symbol{def("X")}},
		} {
			receives, refuses := ctx.endReceivesMessage(server.Scope, c.port, msg)
			if receives != c.receives || refuses != c.refuses {
				t.Errorf("%s, message held as %s: receives %v refuses %v, want %v %v",
					c.port, msg.SignalType, receives, refuses, c.receives, c.refuses)
			}
		}
	}
}

// A message an interaction posts is held for its target event, which only that
// interaction reaches (SysML 9.2.9.2.3), so an interaction that fails takes back
// the ones it did not deliver: nothing is left in flight for a later run or a
// later accept of the lifeline object to find.
func TestOccurrenceThatFailsLeavesNoMessageInFlight(t *testing.T) {
	const lifelines = `part client { event occurrence sent; }
		part server { event occurrence early { %s } then event occurrence got; }
		message ping of Y from client.sent to server.got;
		first client.sent then server.early;`
	for _, c := range []struct {
		name, model string
		wantErr     error
	}{
		{"an accept nothing feeds", `occurrence def Fails { ` + fmt.Sprintf(lifelines, `perform action r : RecvZ;`) + ` }`, ErrAcceptDeadlock},
		{"an assertion that does not hold", `occurrence def Fails { ` + fmt.Sprintf(lifelines, `assert constraint { false }`) + ` }`, ErrViolated},
		{"a nested interaction that fails", `occurrence def Sub { ` + fmt.Sprintf(lifelines, `perform action r : RecvZ;`) + ` }
			occurrence def Fails {
				part outerClient { event occurrence sent; }
				part outerServer { event occurrence got; }
				occurrence sub : Sub;
				message outerPing of Y from outerClient.sent to outerServer.got;
				succession beforeSub first outerClient.sent then sub;
				succession afterSub first sub then outerServer.got;
			}`, ErrAcceptDeadlock},
	} {
		t.Run(c.name, func(t *testing.T) {
			idx, _, ctx := buildRuntimeWithLibraries(t, "<test>", parseAndBuild(t, `package test {
				item def Y; item def Z;
				action def RecvY { accept y : Y; }
				action def RecvZ { accept z : Z; }
				`+c.model+`
				occurrence def Good {
					part client { event occurrence sent; }
					part server { event occurrence got; }
					message pong of Y from client.sent to server.got;
				}
			}`))
			root := idx.DocumentRoot("<test>")
			inFlight := func(after string) {
				t.Helper()
				for _, m := range ctx.PendingMessages() {
					t.Errorf("after %s: message %s of type %s is left in flight", after, m.EventName, m.SignalType)
				}
			}
			for range 2 {
				if _, err := ctx.ExecuteOccurrence(findSymbolByName(root, "Fails", ast.DefOccurrence)); !errors.Is(err, c.wantErr) {
					t.Fatalf("ExecuteOccurrence(Fails): %v, want %v", err, c.wantErr)
				}
				inFlight("the failed run")
			}
			run, err := ctx.ExecuteOccurrence(findSymbolByName(root, "Good", ast.DefOccurrence))
			if err != nil {
				t.Fatalf("ExecuteOccurrence(Good): %v", err)
			}
			if got := transferNames(run); !slices.Equal(got, []string{"pong"}) {
				t.Errorf("transfers of the run after = %v, want [pong]", got)
			}
			inFlight("the run after")
			// The leftover is not delivered to a later accept either.
			if _, err := ctx.ExecuteAction(findSymbolByName(root, "RecvY", ast.DefAction)); !errors.Is(err, ErrAcceptDeadlock) {
				t.Errorf("a later accept of Y: %v, want it to find no message", err)
			}
		})
	}
}
