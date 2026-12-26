package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// heldEventsModel is a lamp whose machine records events as it starts, and a
// rack of four of them; a lamp is five objects.
const heldEventsModel = `package Lamps {
	state def LampMachine {
		entry; then off;
		state off;
	}
	part def Lamp { exhibit state lp : LampMachine; }
	part lamp : Lamp;
	part def Rack { part lamps : Lamp[4]; }
	part rack : Rack;
}`

// heldHistory is the event history a model's held objects keep, one line per
// record, headed by how many records its bound has discarded.
func heldHistory(srv *Service, hash string) string {
	cached, _ := srv.cache.Get(hash)
	held := srv.objects(context.Background(), cached)
	defer held.lock(context.Background())()
	recorder := held.rt.Trace()
	dropped, upTo := recorder.Dropped()
	lines := []string{fmt.Sprintf("dropped %d up to %v", dropped, upTo)}
	for _, r := range recorder.Records() {
		line, _ := r.Line()
		lines = append(lines, fmt.Sprintf("#%d %v %s", r.Origin.Object.ID, r.Kind, line))
	}
	return strings.Join(lines, "\n")
}

// heldLamps is a service keeping at most events records, holding two lamps of
// heldEventsModel, with the history they left: more than a rack's start records.
func heldLamps(t *testing.T, events int) (*Service, string, string) {
	t.Helper()
	t.Setenv(HeldEventsEnvVar, fmt.Sprint(events))
	srv := mustNewService(t, 8)
	closeAtEnd(t, srv)
	hash := mustParse(t, srv, heldEventsModel)
	holdObject(t, srv, hash, "Lamps::lamp")
	holdObject(t, srv, hash, "Lamps::lamp")
	history := heldHistory(srv, hash)
	if records := strings.Count(history, "\n"); records != events {
		t.Fatalf("two lamps left %d records, want the bound of %d filled:\n%s", records, events, history)
	}
	return srv, hash, history
}

// An Instantiate refused at the held-objects bound leaves the event history as it
// was, though the rack started lamps enough to push every record past the bound.
func TestInstantiateRefusedAtTheBoundLeavesTheEventHistory(t *testing.T) {
	t.Setenv(HeldObjectsEnvVar, "26")
	srv, hash, history := heldLamps(t, 2)
	_, err := srv.Instantiate(context.Background(), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Lamps::rack"})
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("a rack over the bound: code = %v, want RESOURCE_EXHAUSTED: %v", connect.CodeOf(err), err)
	}
	if after := heldHistory(srv, hash); after != history {
		t.Errorf("history after the refused rack:\n%s\nbefore it:\n%s", after, history)
	}
}

// An Instantiate stopped by its context, at any of its looks, leaves the event
// history as it was; the one that runs to its end adds its records.
func TestCancelledInstantiateLeavesTheEventHistory(t *testing.T) {
	srv, hash, history := heldLamps(t, 2)
	for _, cause := range []error{context.Canceled, context.DeadlineExceeded} {
		stopped := 0
		for live := 0; ; live++ {
			if live > 10_000 {
				t.Fatalf("%v: Instantiate still stops after %d looks", cause, live)
			}
			resp, err := srv.Instantiate(cancelAfter(live, cause), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Lamps::rack"})
			if err == nil {
				if resp.Error != "" {
					t.Fatalf("%v: undisturbed Instantiate: %s", cause, resp.Error)
				}
				break
			}
			if !errors.Is(err, cause) {
				t.Fatalf("%v after %d looks: %v", cause, live, err)
			}
			stopped++
			if after := heldHistory(srv, hash); after != history {
				t.Fatalf("%v after %d looks, history:\n%s\nbefore the call:\n%s", cause, live, after, history)
			}
		}
		if stopped < 3 {
			t.Fatalf("%v stopped %d calls, want one at each look", cause, stopped)
		}
		made := heldHistory(srv, hash)
		if made == history {
			t.Fatalf("%v: the rack that was made left no records of its own:\n%s", cause, made)
		}
		history = made
	}
}

// heldCallModel is a server whose machine leaves idle for busy on a Ping, running
// effect on the way, and a client that sends the Ping as it starts.
func heldCallModel(effect string) string {
	return `package Net {
	item def Ping;
	state def Serve {
		attribute n : ScalarValues::Integer := 0;
		entry; then idle;
		state idle;
		state busy;
		transition first idle
			accept Ping
			do action { ` + effect + ` }
			then busy;
	}
	part def Server { exhibit state sm : Serve; }
	part server : Server;
	state def Call {
		entry; then calling;
		state calling { entry send new Ping() to server; }
	}
	part def Client { exhibit state cm : Call; }
	part client : Client;
}`
}

// endlessEffect is a transition effect no bound lets finish: it runs until the
// held-objects bound refuses it or its caller is gone.
const endlessEffect = `first start; then while n >= 0 { assign n := n + 1; } done;`

// heldServer holds a server of heldCallModel and answers its history.
func heldServer(t *testing.T, effect string) (*Service, string, string) {
	t.Helper()
	srv := mustNewService(t, 8)
	closeAtEnd(t, srv)
	hash := mustParse(t, srv, heldCallModel(effect))
	holdObject(t, srv, hash, "Net::server")
	history := heldHistory(srv, hash)
	if !strings.HasSuffix(history, "enter: idle") {
		t.Fatalf("the server did not start in idle:\n%s", history)
	}
	return srv, hash, history
}

// An Instantiate refused while an older object is between two states puts the
// object back in the state it had left, with no record of the transition begun.
func TestInstantiateRefusedMidTransitionRestoresTheOlderObject(t *testing.T) {
	t.Setenv(HeldObjectsEnvVar, "200")
	srv, hash, history := heldServer(t, endlessEffect)
	_, err := srv.Instantiate(context.Background(), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Net::client"})
	if connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatalf("a client whose call never ends: code = %v, want RESOURCE_EXHAUSTED: %v", connect.CodeOf(err), err)
	}
	if after := heldHistory(srv, hash); after != history {
		t.Errorf("history after the refused client:\n%s\nbefore it:\n%s", after, history)
	}
}

// An Instantiate whose caller leaves while an older object is between two states
// restores the object too, so a later client still finds it in idle.
func TestInstantiateStoppedMidTransitionRestoresTheOlderObject(t *testing.T) {
	t.Parallel()
	srv, hash, history := heldServer(t, endlessEffect)
	for _, patience := range []time.Duration{time.Millisecond, 5 * time.Millisecond, 25 * time.Millisecond} {
		ctx, cancel := context.WithTimeout(context.Background(), patience)
		_, err := srv.Instantiate(ctx, &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Net::client"})
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("a caller gone after %v: %v, want its deadline", patience, err)
		}
		if after := heldHistory(srv, hash); after != history {
			t.Fatalf("history after a caller gone after %v:\n%s\nbefore the call:\n%s", patience, after, history)
		}
	}
}

// An Instantiate cancelled once an older object has answered it undoes the
// answer: the object is where it was, and the next client's Ping is its first.
func TestCancelledInstantiateUndoesWhatOlderObjectsDid(t *testing.T) {
	t.Parallel()
	srv, hash, history := heldServer(t, "first start; then done;")
	stopped := 0
	for live := 0; ; live++ {
		if live > 10_000 {
			t.Fatalf("Instantiate still stops after %d looks", live)
		}
		_, err := srv.Instantiate(cancelAfter(live, context.Canceled), &pb.InstantiateRequest{ModelHash: hash, SymbolId: "Net::client"})
		if err == nil {
			break
		}
		stopped++
		if after := heldHistory(srv, hash); after != history {
			t.Fatalf("after %d looks, history:\n%s\nbefore the call:\n%s", live, after, history)
		}
	}
	if stopped < 3 {
		t.Fatalf("Instantiate stopped %d calls, want one at each look", stopped)
	}
	if made := heldHistory(srv, hash); strings.Count(made, "enter: busy") != 1 {
		t.Errorf("the client that was made did not move the server to busy once:\n%s", made)
	}
}
