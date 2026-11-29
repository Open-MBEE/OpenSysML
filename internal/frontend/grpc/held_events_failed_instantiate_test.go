package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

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
	held := srv.objects(cached)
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
	t.Cleanup(srv.Close)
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
	t.Setenv(HeldObjectsEnvVar, "12")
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
