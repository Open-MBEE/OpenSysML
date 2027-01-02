package runtime

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
)

// ExploreWith explores as Explore does with up to jobs runs going concurrently, fresh building
// each run's context for the job making it; the result does not depend on jobs.
//
// The prefixes form a work queue in plan order, the order one job visits them, and the runs
// budget is a cut in that order. Plan order is by departures first — every prefix departing
// from the first run at one choice before any departing at two — so a budget of one more run
// than the first run's choice points varies each of them at least once, then by the position
// of the choice varied, earliest first. A run is committed once every prefix before it has completed;
// one started earlier is speculative, and at most jobs of those are discarded in all. The queue
// never holds more than runs prefixes, so no more than runs jobs are ever put to work.
func ExploreWith(stop context.Context, policy SchedulePolicy, jobs int, fresh func(job int) (*Context, error), run func(*Context) (Outcome, error)) (*Exploration, error) {
	budget, ok := policy.Exploration()
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotExploring, policy)
	}
	return newExploreQueue(policy, budget, jobs).explore(stop, fresh, run)
}

// MaxExploreJobs bounds the jobs one exploration puts to work: each is a goroutine holding
// a worker's context, and both the count asked for and the runs budget come from outside.
const MaxExploreJobs = 256

// newExploreQueue is the queue over an exploration's prefixes under budget, the root prefix
// queued, for min(jobs, runs, MaxExploreJobs) jobs.
func newExploreQueue(policy SchedulePolicy, budget ExploreBudget, jobs int) *exploreQueue {
	q := &exploreQueue{
		policy:        policy,
		budget:        budget,
		jobs:          max(min(jobs, budget.Runs, MaxExploreJobs), 1),
		result:        &Exploration{Budget: budget},
		reached:       make(map[string]int),
		probabilities: &probabilityNode{children: make(map[int]*probabilityNode)},
	}
	q.wake = sync.NewCond(&q.mu)
	q.insert([]*explorePrefix{{}})
	return q
}

// explore puts the jobs to work on the queue until it is over or the caller (stop) goes
// away, and assembles the exploration.
func (q *exploreQueue) explore(stop context.Context, fresh func(job int) (*Context, error), run func(*Context) (Outcome, error)) (*Exploration, error) {
	var wg sync.WaitGroup
	for job := 0; job < q.jobs; job++ {
		wg.Add(1)
		go func(job int) {
			defer wg.Done()
			q.work(stop, job, fresh, run)
		}(job)
	}
	q.watch(stop, &wg)
	if q.err != nil {
		return nil, q.err
	}
	if q.beyond {
		q.result.BudgetsHit = append(q.result.BudgetsHit, "runs")
	}
	if q.depthHit {
		q.result.BudgetsHit = append(q.result.BudgetsHit, "depth")
	}
	if q.result.Weighted() {
		setOutcomeProbabilities(q.probabilities, q.result.Outcomes)
	}
	sortOutcomes(q.result.Outcomes)
	return q.result, nil
}

// prefixState is where a prefix on the queue stands.
type prefixState int

const (
	prefixQueued  prefixState = iota
	prefixRunning             // a job is running it
	prefixDone                // run, its outcome waiting to be folded in plan order
	prefixDropped             // past the runs cut; a run of it is discarded
)

// explorePrefix is one prefix on the queue: its position in plan order and, once run, the result,
// held only until the run is folded or dropped so the queue keeps no context but the witnesses'.
type explorePrefix struct {
	// record is the run departed from, up to its last departure and shared by them, until the
	// prefix's run starts; the prefix is record up to departs, which takes its next alternative.
	record  []exploreSlot
	departs int
	// key places the prefix in plan order: its parent's key, then its rank among the
	// prefixes the parent's run left; its length is how many choices the run departs at.
	key         []int
	index       int
	state       prefixState
	replay      *exploreRun // nil when fresh failed
	outcome     Outcome
	identity    string
	gaps        []CoverageGap // the coverage gaps the run left on its context
	unevaluated []string      // the satisfactions the run left unevaluated
	coverage    Coverage      // the states the run entered and the transitions it took
	err         error         // fresh failed, or the run diverged
}

// exploreQueue coordinates the jobs over the prefixes discovered within the runs cut.
type exploreQueue struct {
	mu   sync.Mutex
	wake *sync.Cond

	policy SchedulePolicy
	budget ExploreBudget
	jobs   int

	order     []*explorePrefix // in plan order; never longer than the runs budget
	frontier  int              // order[:frontier] are folded into the result
	running   int              // runs in flight, dropped ones included
	pending   []*explorePrefix // started, neither folded nor dropped
	discarded int              // speculative runs dropped past the cut
	beyond    bool             // a prefix was discovered past the runs cut
	done      bool             // every prefix within the cut is folded, or the exploration failed

	result        *Exploration
	reached       map[string]int
	probabilities *probabilityNode
	depthHit      bool
	err           error
}

// work is one job: it runs prefixes as the queue hands them out until the queue is over.
func (q *exploreQueue) work(stop context.Context, job int, fresh func(int) (*Context, error), run func(*Context) (Outcome, error)) {
	for {
		p := q.next(stop)
		if p == nil {
			return
		}
		ctx, err := fresh(job)
		if err != nil {
			q.finish(p, nil, Outcome{}, &SetupError{Err: err})
			continue
		}
		replay := &exploreRun{prefix: p.plan(), depth: q.budget.Depth}
		p.record = nil
		ctx.keepCoverage()
		ctx.beginExploration(q.policy, replay)
		outcome, runErr := run(ctx)
		if runErr != nil {
			var setup *SetupError
			if errors.As(runErr, &setup) {
				q.finish(p, nil, Outcome{}, runErr)
				continue
			}
			outcome = Outcome{Err: runErr, ctx: ctx}
		}
		p.gaps = ctx.gaps()
		p.unevaluated = ctx.mergeUnevaluated(nil)
		p.coverage = ctx.runCoverage()
		q.finish(p, replay, outcome, nil)
	}
}

// watch waits for the jobs to finish, waking the idle ones when the caller goes away.
func (q *exploreQueue) watch(stop context.Context, wg *sync.WaitGroup) {
	finished := make(chan struct{})
	go func() {
		wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-stop.Done():
		q.mu.Lock()
		q.wake.Broadcast()
		q.mu.Unlock()
		<-finished
	}
}

// next hands a job the least prefix it may start, waiting until there is one; nil once the
// queue is over, which is after every run in flight has completed, or the caller went away.
func (q *exploreQueue) next(stop context.Context) *explorePrefix {
	q.mu.Lock()
	defer q.mu.Unlock()
	for {
		if q.done {
			return nil
		}
		if q.frontier == len(q.order) {
			if q.running == 0 {
				q.done = true
				q.wake.Broadcast()
				return nil
			}
			q.wake.Wait()
			continue
		}
		if err := stop.Err(); err != nil {
			q.fail(err)
			return nil
		}
		if p := q.startable(); p != nil {
			p.state = prefixRunning
			q.running++
			q.pending = append(q.pending, p)
			return p
		}
		q.wake.Wait()
	}
}

// startable is the least queued prefix a job may start: the one at the frontier, or a
// speculative one while the discards it could add stay within jobs.
func (q *exploreQueue) startable() *explorePrefix {
	for i := q.frontier; i < len(q.order); i++ {
		p := q.order[i]
		if p.state != prefixQueued {
			continue
		}
		if i == q.frontier || q.discarded+q.speculative() < q.jobs {
			return p
		}
		return nil
	}
	return nil
}

// speculative counts the runs started past the frontier, whose position may still move.
func (q *exploreQueue) speculative() int {
	n := 0
	for _, p := range q.pending {
		if p.index > q.frontier {
			n++
		}
	}
	return n
}

// finish records a run's result, queues the prefixes it leaves in plan order and folds
// what is now committed; a run dropped meanwhile is discarded.
func (q *exploreQueue) finish(p *explorePrefix, replay *exploreRun, outcome Outcome, err error) {
	if err == nil {
		if err = replay.followed(); err == nil {
			p.identity = outcome.identity()
		}
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	defer q.wake.Broadcast()
	q.running--
	if p.state == prefixDropped || q.done {
		return
	}
	p.state, p.replay, p.outcome, p.err = prefixDone, replay, outcome, err
	if err == nil {
		children := replay.unexplored()
		next := make([]*explorePrefix, len(children))
		if len(children) > 0 {
			// The departures share the record up to the last of them, so the run's later choices and the context they hold go with the run.
			shared := slices.Clone(replay.record[:children[len(children)-1]+1])
			for i, departs := range children {
				next[i] = &explorePrefix{record: shared, departs: departs, key: append(slices.Clone(p.key), i)}
			}
		}
		q.insert(next)
	}
	q.fold()
}

// plan is the prefix as a run follows it, built once when the run starts: the shared record
// up to the departure, copied so that choice can take its next alternative.
func (p *explorePrefix) plan() []exploreSlot {
	if p.record == nil {
		return nil
	}
	plan := make([]exploreSlot, p.departs+1)
	copy(plan, p.record[:p.departs+1])
	plan[p.departs].taken++
	return plan
}

// before reports whether p precedes o in plan order: fewer departures, then the lesser key.
func (p *explorePrefix) before(o *explorePrefix) bool {
	if len(p.key) != len(o.key) {
		return len(p.key) < len(o.key)
	}
	return slices.Compare(p.key, o.key) < 0
}

// insert queues one run's prefixes, consecutive in plan order, where that order puts them,
// moving what follows back; whatever moves past the runs cut is dropped, a started run among
// it discarded.
func (q *exploreQueue) insert(prefixes []*explorePrefix) {
	if len(prefixes) == 0 {
		return
	}
	at, _ := slices.BinarySearchFunc(q.order, prefixes[0], func(o, p *explorePrefix) int {
		if o.before(p) {
			return -1
		}
		return 1
	})
	q.order = slices.Insert(q.order, at, prefixes...)
	if len(q.order) > q.budget.Runs {
		q.beyond = true
		for _, p := range q.order[q.budget.Runs:] {
			if p.state == prefixRunning || p.state == prefixDone {
				q.discarded++
				q.forget(p)
			}
			p.state = prefixDropped
			p.release()
		}
		clear(q.order[q.budget.Runs:])
		q.order = q.order[:q.budget.Runs]
	}
	for i := at; i < len(q.order); i++ {
		q.order[i].index = i
	}
}

// fold takes every done prefix at the frontier into the result in plan order; the first that
// failed fails the exploration at its run.
func (q *exploreQueue) fold() {
	for q.frontier < len(q.order) && q.order[q.frontier].state == prefixDone {
		p := q.order[q.frontier]
		q.forget(p)
		q.frontier++
		q.result.Runs = q.frontier
		if p.err != nil {
			if p.replay != nil {
				p.err = fmt.Errorf("%w: run %d: %v", ErrExplorationDiverged, q.frontier, p.err)
			}
			q.fail(p.err)
			return
		}
		q.depthHit = q.depthHit || p.replay.depthHit
		q.result.Unenumerated = mergeGaps(q.result.Unenumerated, p.gaps)
		q.result.Unevaluated = union(q.result.Unevaluated, p.unevaluated)
		q.result.Coverage.merge(p.coverage)
		if errors.Is(p.outcome.Err, errStatementOrderSweepLimit) &&
			!slices.Contains(q.result.BudgetsHit, boundStatementOrders) {
			q.result.BudgetsHit = append(q.result.BudgetsHit, boundStatementOrders)
		}
		q.result.Scope = scopeWith(q.result.Scope, p.outcome.Scope)
		if i, seen := q.reached[p.identity]; !seen {
			q.reached[p.identity] = len(q.result.Outcomes)
			q.result.Outcomes = append(q.result.Outcomes, ExploredOutcome{
				Outcome:        p.outcome,
				Linearizations: 1,
				Witness:        p.replay.choices(),
				WitnessRun:     q.frontier,
			})
			q.recordProbabilityPath(p.replay, len(q.result.Outcomes)-1, !p.replay.duplicate)
		} else if !p.replay.duplicate {
			q.result.Outcomes[i].Linearizations++
			q.recordProbabilityPath(p.replay, i, true)
		} else {
			q.recordProbabilityPath(p.replay, i, false)
		}
		p.release()
	}
}

// release lets go of the prefix's run, its replay and the outcome's context, once the result
// has what it keeps of it.
func (p *explorePrefix) release() {
	p.replay, p.outcome, p.err = nil, Outcome{}, nil
	p.coverage = Coverage{}
}

// forget takes a prefix off the pending list.
func (q *exploreQueue) forget(p *explorePrefix) {
	if i := slices.Index(q.pending, p); i >= 0 {
		q.pending = slices.Delete(q.pending, i, i+1)
	}
}

// fail ends the exploration with err: the first failure in plan order, or the caller's.
func (q *exploreQueue) fail(err error) {
	if q.err == nil {
		q.err = err
	}
	q.done = true
	q.wake.Broadcast()
}
