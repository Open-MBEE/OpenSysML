//go:build unix || windows

package analysis

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Ending a session ends the engine's children with it: a child that outlived the engine
// would keep the engine's standard output open, so the output ending shows that none did.
func TestSessionEndEndsTheEnginesChildren(t *testing.T) {
	unix, windows := []string{"-c", "sleep 300 & echo started; wait"}, []string{"/c", "echo started & ping -n 300 127.0.0.1"}
	endsTheEnginesChildren(t, unix, windows, func(s *session) { s.end(errors.New("the test ends the session")) })
}

// An engine that ends by itself when its plan closes its input leaves no child behind.
func TestSessionCloseEndsTheChildrenOfAnEngineThatExited(t *testing.T) {
	unix := []string{"-c", "sleep 300 & echo started; read line; exit 0"}
	windows := []string{"/c", "echo started & start /b ping -n 300 127.0.0.1 & set /p line= & exit /b 0"}
	endsTheEnginesChildren(t, unix, windows, func(s *session) {
		s.close()
		if s.exit != nil {
			t.Errorf("the engine did not end by itself: %v", s.exit)
		}
	})
}

// Closing a session whose end is still under way returns once the engine's tree is ended:
// a host that exits on the close's return would leave the engine and its children.
func TestSessionCloseWaitsForAnEndUnderWay(t *testing.T) {
	unix, windows := []string{"-c", "sleep 300 & echo started; wait"}, []string{"/c", "echo started & ping -n 300 127.0.0.1"}
	endsTheEnginesChildren(t, unix, windows, func(s *session) {
		s.timeout = 2 * time.Second // the grace the first close gives the engine, which ignores it
		first := make(chan struct{})
		go func() {
			defer close(first)
			s.close()
		}()
		<-s.ended
		s.close()
		select {
		case <-s.waited:
		case <-time.After(time.Second):
			t.Error("close returned with the engine still running")
		}
		<-first
	})
}

// endsTheEnginesChildren runs a shell as an engine with a child, ends its session and
// requires the engine's standard output to end.
func endsTheEnginesChildren(t *testing.T, unix, windows []string, end func(*session)) {
	t.Helper()
	name, args, childLines := "sh", unix, 0
	if runtime.GOOS == "windows" {
		// ping writes as it starts, so its first line shows the child is running.
		name, args, childLines = "cmd", windows, 1
	}
	path, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("no %s to play an engine with a child: %v", name, err)
	}
	s := newSession(EngineEntry{Name: "parent", Executable: path}, DefaultOutputLimit, time.Minute)
	s.cmd = exec.Command(path, args...)
	stdout, err := s.launch()
	if err != nil {
		t.Fatal(err)
	}
	over := make(chan error, 1)
	running := make(chan struct{})
	go func() {
		defer close(s.drained)
		lines := bufio.NewReader(stdout)
		for started, left := false, childLines; !started || left > 0; {
			line, err := lines.ReadString('\n')
			if err != nil {
				over <- errors.New("the engine's output ended before its child ran")
				return
			}
			switch text := strings.TrimSpace(line); {
			case text == "started":
				started = true
			case started && text != "":
				left--
			}
		}
		close(running)
		_, err := io.Copy(io.Discard, lines)
		over <- err
	}()
	select {
	case <-running:
	case err := <-over:
		s.end(err)
		t.Fatal(err)
	case <-time.After(20 * time.Second):
		s.end(errors.New("the test gave up"))
		t.Fatal("the engine's child did not start")
	}
	end(s)
	select {
	case err := <-over:
		if err != nil {
			t.Fatalf("reading the engine's output: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("a child of the engine still holds its output open after the session ended")
	}
}
