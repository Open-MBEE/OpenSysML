//go:build review_repro

package repro

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
)

type raceEngine struct{ name string }

func (e raceEngine) Name() string                   { return e.name }
func (e raceEngine) Describe() analysis.Description { return analysis.Description{} }
func (e raceEngine) Covers(*analysis.Model, analysis.Question) analysis.Coverage {
	return analysis.Coverage{}
}
func (e raceEngine) Run(context.Context, *analysis.Model, analysis.Question, analysis.Budget) (analysis.Result, error) {
	return analysis.Result{}, nil
}

// TestRegistryConcurrentRegisterRace: Registry.Register writes r.engines without
// locking while Names/Engines/Select/Listings read the same map without locking.
// Run with -race where available; without it the runtime's own concurrent-map
// check aborts the test with "concurrent map iteration and map write".
func TestRegistryConcurrentRegisterRace(t *testing.T) {
	r := analysis.NewRegistry()
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 5000; i++ {
			_ = r.Register(raceEngine{name: fmt.Sprintf("e%d", i)})
		}
	}()
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = r.Names()
				}
			}
		}()
	}
	wg.Wait()
}
