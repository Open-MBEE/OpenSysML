package repl

import (
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// occurrenceModel is a migrated use case: a lifeline subsetting a part, events
// performing body-less actions, signal payloads and signatureless messages.
const occurrenceModel = `package Instrument {
    part Operator;
    part def Stage { action detectCharging; }
    item def PositionStage;
    occurrence def Acquire {
        ref part operator :> Operator {
            event occurrence positionSent;
            then event occurrence chargingSent;
        }
        ref part stage : Stage {
            event occurrence positionReceived;
            then event occurrence chargingReceived {
                perform action detectChargingCall ::> Stage::detectCharging;
            }
        }
        message position of PositionStage[1] from operator.positionSent to stage.positionReceived;
        message detectCharging from operator.chargingSent to stage.chargingReceived;
    }
}`

func occurrenceSession(t *testing.T) *Session {
	t.Helper()
	s := NewSession()
	res := s.Submit(occurrenceModel)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	return s
}

// withinCommandDeadline runs a session command, failing the test if it has not
// returned in time: a command blocked on the session is a hang at the prompt.
func withinCommandDeadline(t *testing.T, what string, run func() []string) []string {
	t.Helper()
	done := make(chan []string, 1)
	go func() { done <- run() }()
	select {
	case out := <-done:
		return out
	case <-time.After(20 * time.Second):
		t.Fatalf("%s did not return: the command is blocked", what)
		return nil
	}
}

// TestOccurrenceCommandReturnsAtThePrompt pins that `%occurrence`, run where the
// session is already held, prints its transfers and the prompt takes the next line.
func TestOccurrenceCommandReturnsAtThePrompt(t *testing.T) {
	s := occurrenceSession(t)
	out := withinCommandDeadline(t, "%occurrence", func() []string {
		lines, _, err := s.RunMeta("%occurrence Instrument::Acquire")
		if err != nil {
			t.Errorf("%%occurrence: %v", err)
		}
		return lines
	})
	want := []string{
		"message position: operator.positionSent -> stage.positionReceived",
		"message detectCharging: operator.chargingSent -> stage.chargingReceived",
	}
	if strings.Join(out, "\n") != strings.Join(want, "\n") {
		t.Errorf("%%occurrence printed:\n%s\nwant:\n%s", strings.Join(out, "\n"), strings.Join(want, "\n"))
	}
	next := withinCommandDeadline(t, "%help after %occurrence", func() []string {
		lines, _, _ := s.RunMeta("%help")
		return lines
	})
	if len(next) == 0 {
		t.Errorf("%%help after %%occurrence printed nothing")
	}
	verdict := s.RunOccurrence("Instrument::Acquire")
	if verdict.Status != VerdictHolds || len(verdict.Values) != 2 {
		t.Errorf("RunOccurrence = %+v, want two transfers", verdict)
	}
}

// TestOccurrenceCommandNamesItsError pins that a run that cannot be performed is
// reported at the prompt with the construct at fault rather than silence.
func TestOccurrenceCommandNamesItsError(t *testing.T) {
	s := occurrenceSession(t)
	res := s.Submit(`package Broken {
        occurrence def Seq {
            part a { event occurrence sent; }
            part b;
            message m from a.sent to b;
        }
    }`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	out := withinCommandDeadline(t, "%occurrence of a broken interaction", func() []string {
		lines, _, _ := s.RunMeta("%occurrence Broken::Seq")
		return lines
	})
	text := strings.Join(out, "\n")
	if !strings.Contains(text, "error") || !strings.Contains(text, "b") {
		t.Errorf("%%occurrence on a message end no lifeline owns printed:\n%s", text)
	}
}

// A session keeps one runtime across its commands, so a `%occurrence` that fails
// leaves none of its messages in flight there: the next run starts from an empty
// bus and delivers only its own.
func TestOccurrenceCommandThatFailsLeavesNoMessageInFlight(t *testing.T) {
	s := NewSession()
	res := s.Submit(`package Flight {
        item def Y; item def Z;
        action def RecvZ { accept z : Z; }
        occurrence def Fails {
            part client { event occurrence sent; }
            part server { event occurrence early { perform action r : RecvZ; } then event occurrence got; }
            message ping of Y from client.sent to server.got;
            first client.sent then server.early;
        }
        occurrence def Good {
            part client { event occurrence sent; }
            part server { event occurrence got; }
            message pong of Y from client.sent to server.got;
        }
    }`)
	for _, d := range res.Diagnostics {
		if d.Severity == diag.SeverityError {
			t.Fatalf("model did not load: %v", res.Diagnostics)
		}
	}
	inFlight := func(after string) {
		t.Helper()
		for _, m := range s.rtCtx.PendingMessages() {
			t.Errorf("after %s: message %s is left in flight", after, m.EventName)
		}
	}
	for range 2 {
		if verdict := s.RunOccurrence("Flight::Fails"); verdict.Status != VerdictUnresolved {
			t.Fatalf("RunOccurrence(Fails) = %+v, want it unresolved", verdict)
		}
		inFlight("the failed run")
	}
	verdict := s.RunOccurrence("Flight::Good")
	if verdict.Status != VerdictHolds || len(verdict.Values) != 1 || verdict.Values[0].Name != "1 pong" {
		t.Errorf("RunOccurrence(Good) = %+v, want the one transfer pong", verdict)
	}
	inFlight("the run after")
}
