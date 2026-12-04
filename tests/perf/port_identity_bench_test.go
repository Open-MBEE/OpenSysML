package perf

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl"
)

// fanModel is a hub sending one signal to each of workers workers every second, each answering through
// its own port: every machine scanning the bus asks which port object each message reached.
func fanModel(workers int) string {
	var b strings.Builder
	each := func(format string) {
		for k := 0; k < workers; k++ {
			fmt.Fprintf(&b, format, k)
		}
	}
	b.WriteString(`package Fan {
    private import ScalarValues::*;
    private import SI::*;
    item def Job { attribute n : Integer; }
    item def Done { attribute n : Integer; }
    port def Link { out item job : Job; in item done : Done; }
    part def Worker { port hub : ~Link; attribute a0 : Integer = 0;
        exhibit state run { entry; then idle; state idle;
            transition first idle accept j : Job via hub
                do action { assign a0 := j.n + 1; send new Done(n = a0) via hub; } then idle;
        }
    }
    part def Hub { attribute got : Integer = 0; attribute round : Integer = 0;
`)
	each("        port w%d : Link;\n")
	b.WriteString(`        exhibit state run { entry; then idle; state idle;
            transition first idle accept after 1 [SI::s] do action { assign round := round + 1;
`)
	each("                send new Job(n = round) via w%d;\n")
	b.WriteString("            } then idle;\n")
	each("            transition first idle accept d : Done via w%d do action { assign got := got + 1; } then idle;\n")
	b.WriteString("        }\n    }\n    part plant { part hub : Hub;\n")
	each("        part n%d : Worker;\n")
	each("        connect hub.w%[1]d to n%[1]d.hub;\n")
	b.WriteString("    }\n}\n")
	return b.String()
}

// BenchmarkExploreFanPorts explores the fan's hub under an explore schedule, which resolves a consumer's
// port for every message a scan examines (Context.portInstanceID). The model is loaded outside the timer.
func BenchmarkExploreFanPorts(b *testing.B) {
	path := filepath.Join(b.TempDir(), "fan.sysml")
	if err := os.WriteFile(path, []byte(fanModel(12)), 0o600); err != nil {
		b.Fatal(err)
	}
	policy, err := runtime.ParseSchedulePolicy("explore:runs=2,depth=20000")
	if err != nil {
		b.Fatal(err)
	}
	states := []repl.Behavior{{Name: "Fan::Hub::run", Performer: []string{"Fan::plant.hub"}}}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		s := loadedSession(b, path)
		if err := s.SetSchedule(policy); err != nil {
			b.Fatal(err)
		}
		b.StartTimer()
		verdicts := s.RunFor(nil, states, 6)
		if len(verdicts) != len(states) {
			b.Fatalf("%d verdicts for %d behaviors", len(verdicts), len(states))
		}
		// The runs budget stops the exploration short by design; one that explored counts its runs, none failed.
		for _, v := range verdicts {
			if x := v.Exploration; x == nil || x.Runs == 0 || x.FailedLinearizations != 0 {
				b.Fatalf("%s: %v", v.Subject, v.Lines)
			}
		}
	}
}
