package analysis

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis/enginewire"
)

func TestExternalCoversObeysPlanDeadline(t *testing.T) {
	for _, selection := range []Selection{Only("standin"), All()} {
		t.Run(selection.String(), func(t *testing.T) {
			f := parseFixture(t)
			race := f.checked(t, "race")
			t.Setenv(engineStandinMode, "silent-covers")
			t.Setenv(ToolTimeoutEnv, "5s")
			registered := standinRegistry(t, "{}", WitnessSchedule)
			r := NewRegistry()
			if err := r.Register(registered.engines["standin"]); err != nil {
				t.Fatal(err)
			}
			q := checkQuestion(t, f, Holds, &CheckAsk{Start: race.start})
			plan, err := r.AnswerWith(context.Background(), f.building(), q, Budget{Deadline: time.Now().Add(300 * time.Millisecond)}, selection)
			if !errors.Is(err, context.DeadlineExceeded) || len(plan.Steps) != 1 ||
				!errors.Is(plan.Steps[0].Err, context.DeadlineExceeded) {
				t.Fatalf("steps %+v, error %v; want deadline during covers", plan.Steps, err)
			}
		})
	}
}

func TestExternalCoversGetsFullTimeoutAfterColdStart(t *testing.T) {
	f := parseFixture(t)
	race := f.checked(t, "race")
	t.Setenv("ENGINE_STANDIN_COVERAGE_DELAY", "700ms")
	t.Setenv(ToolTimeoutEnv, "1s")
	r := standinRegistry(t, `{}`, WitnessSchedule)
	q := checkQuestion(t, f, Holds, &CheckAsk{Start: race.start})
	plan, err := r.AnswerWith(t.Context(), f.building(), q, Budget{}, Only("standin"))
	if err != nil || len(plan.Steps) != 1 || plan.Steps[0].Result == nil {
		t.Fatalf("steps %+v, error %v; want engine to run after cold start", plan.Steps, err)
	}
}

func TestExternalCoversReportsDescribeTimeoutDuringColdStart(t *testing.T) {
	f := parseFixture(t)
	race := f.checked(t, "race")
	t.Setenv(engineStandinMode, "silent-describe")
	t.Setenv(ToolTimeoutEnv, "1s")
	r := standinRegistry(t, `{}`, WitnessSchedule)
	q := checkQuestion(t, f, Holds, &CheckAsk{Start: race.start})
	plan, err := r.AnswerWith(t.Context(), f.building(), q, Budget{}, Only("standin"))
	if err != nil {
		t.Fatal(err)
	}
	var timeout *EngineTimeoutError
	if refusal := plan.Refused(); !errors.As(refusal, &timeout) ||
		timeout.Method != enginewire.MethodDescribe || timeout.Timeout != time.Second {
		t.Fatalf("refusal %v; want a 1s describe timeout", refusal)
	}
}

func TestExternalRunObeysToolTimeout(t *testing.T) {
	f := parseFixture(t)
	race := f.checked(t, "race")
	t.Setenv(engineStandinMode, "cancel-ignored")
	t.Setenv(ToolTimeoutEnv, "500ms")
	r := standinRegistry(t, "{}", WitnessSchedule)
	q := checkQuestion(t, f, Holds, &CheckAsk{Start: race.start})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	plan, err := r.AnswerWith(ctx, f.building(), q, Budget{}, Only("standin"))
	if err != nil {
		t.Fatal(err)
	}
	notCovered(t, plan.Result, "did not answer run within 500ms")
}

type startedInput struct {
	io.WriteCloser
	started chan struct{}
}

func (in startedInput) Write(p []byte) (int, error) {
	close(in.started)
	return in.WriteCloser.Write(p)
}

func TestSessionRunBlockedWriteObeysCallerDeadline(t *testing.T) {
	t.Setenv(engineStandinMode, "stops-after-covers")
	s := standinSession(t, standinEntry(t), 5*time.Second)
	if _, err := s.call(context.Background(), enginewire.MethodCovers, enginewire.CoversParams{Question: questionA()}, nil); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	s.stdin = startedInput{WriteCloser: s.stdin, started: started}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	q := questionA()
	q.Subject = strings.Repeat("A", 2<<20)
	go func() {
		_, err := s.call(ctx, enginewire.MethodRun, enginewire.RunParams{Question: q}, nil)
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("run write did not start")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrEngineTimeout) || s.alive() {
			t.Fatalf("got %v, alive %t; want a blocked-write timeout and an ended session", err, s.alive())
		}
	case <-time.After(3 * time.Second):
		s.end(errors.New("test stopped the session"))
		t.Fatal("a blocked run write outlived the caller deadline")
	}
}
