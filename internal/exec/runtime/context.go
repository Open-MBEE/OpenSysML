package runtime

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Context is the run-derived state of one execution over a Model: the objects
// it created, their values and lifetimes, the messages in flight, the clock, the
// executors' progress. A snapshot captures it; the Model it runs over is shared
// with every other run of the same model and is not part of it.
type Context struct {
	// model is the model-derived part every context over one model shares.
	model *Model
	// ids hands out instance identities. Contexts holding the same objects share
	// one sequence, so no two of them name different objects alike.
	ids *idSequence
	// took is one past the highest identity this context took from ids (see idMark).
	took      *idMark
	maxSteps  int64
	instances map[int64]*Instance
	// interrupt, when set, stops every run at its next step once raised: a
	// shared flag, so a driver stops runs under way without holding them.
	interrupt *atomic.Bool
	// traceEnded gives the error that ended the trace search this context serves; it is
	// scoped to one search branch, and the driver flag stays independent.
	traceEnded func() error
	// flowShares caches, by graph, whether two moves of its flow may touch what another does.
	flowShares map[*lower.ActionGraph]bool
	created    []int64
	// lives holds, per registered object, when it began and ended (lifetimes.go).
	lives map[int64]life
	// shots holds, per object, the start and end snapshots handed out for it (occurrence_shots.go).
	shots map[int64]occurrenceShots
	// startValues holds, per performance, the values it held when it began (occurrence_shots.go).
	startValues map[int64]map[string]Value
	// fired holds, per performance, the performances whose end let a succession start it (occurrence_successions.go).
	fired map[int64][]int64
	// transfers holds the Transfer performances the run completed, oldest first (occurrence_transfers.go).
	transfers []transferRecord
	// lifetimes stands for the lives as a `=` value reads them, to derive again when they change.
	lifetimes FeatureValue

	// maxActionSteps, maxStateEvents and maxDoSteps bound the executors this
	// context runs: token-flow steps, dispatched events, and do actions.
	// Unlike maxSteps they are counted by the executor, not here.
	maxActionSteps int64
	maxStateEvents int64
	maxDoSteps     int64

	// streaming holds the pins whose writes are being carried on along streaming flows
	// at this moment, to catch flows that lead a value back to where it was written.
	streaming map[streamKey]bool

	// maxElements bounds the collection elements one run materializes, which is
	// what its memory grows with, unlike a step.
	maxElements int64

	// maxInstances bounds the objects this context holds at once, nested ones
	// counted; zero leaves it unbounded.
	maxInstances int

	// framesReading holds the frame each object being read is (nil for a
	// transformation), so `target = that` finds it and a cycle is reported.
	framesReading map[int64]*CoordinateFrame

	// evaluations is the log of the case run under way (evaluation_log.go), nil
	// outside one.
	evaluations *evaluationLog

	// calcUsageRunning holds the calc usages whose bodies are running, so a body
	// reading its own usage is a recursion rather than a nested evaluation.
	calcUsageRunning map[calcUsageKey]*loadedCalc

	// activations numbers the body activations begun in this context: a calc
	// invocation, a block entry, a loop iteration, a body application.
	activations int64
	// runs numbers the behavior runs begun in this context — calc invocations, calc
	// usage evaluations, action performances — which functions closing over one carry.
	runs int64

	// occurrences holds the objects each usage carrying no value of its own denotes, in
	// declaration order: one for a usage of one occurrence, its lower bound for a collection.
	occurrences map[*symbols.Symbol][]int64
	// featureSlotsBySymbol lazily indexes held feature values by declaring symbol.
	featureSlotsBySymbol map[*symbols.Symbol]map[featureSlot]struct{}
	// featureSlotScans counts slot inspections performed via featureSlotsBySymbol.
	featureSlotScans int64
	// usageOccurrences holds the occurrence a calc or case usage is on each object it
	// is a feature of, keyed by the usage and that object.
	usageOccurrences map[calcUsageKey]int64
	// occurrenceTails holds, per usage whose lower bound is held lazily, the members past the recorded occurrences.
	occurrenceTails map[*symbols.Symbol]*requiredMembers
	// required holds the lazily held populations (required.go) by first identity, so an
	// identity reserved for a member is reached as that member.
	required []*requiredMembers
	// namespaceBindings holds the value each namespace-level object usage given a value
	// denotes, so every read of it reads the one binding rather than evaluating it anew.
	namespaceBindings map[*symbols.Symbol]Value
	// bindingStack holds the namespace-level usages whose values are being evaluated, innermost
	// last, so a value reaching back to its own usage is a cycle, and an extent finds no object of it yet.
	bindingStack []*symbols.Symbol
	// chainStack holds the chains being read through package-level usages no object
	// stands for, innermost last, so a value reading its own chain again is a cycle.
	chainStack []chainRead
	// bindingReads holds, per bound usage, the declarations its value read to arrive at the binding,
	// so a re-analysis carries the binding only while every one of them still reads the same.
	bindingReads map[*symbols.Symbol]*bindingReads
	// metadataObjects holds the object each metadata annotation denotes, so
	// reading `.metadata` twice reads one object per annotation. The annotation
	// is named by the element it annotates and its place among that element's
	// annotations, so a reanalysis can rebind it.
	metadataObjects map[metadataAnnotation]int64
	// tools runs the external tool a ToolExecution names; nil refuses every such action.
	tools ToolRunner
	// forwardNotes echoes each note to the context this one was seeded from
	// (see DeclaredReader); nil keeps notes here alone.
	forwardNotes func(RunNote)

	// variantObjects holds the object a variant stands for per owner that
	// selected it, so repeated reads of one selection read the same object.
	variantObjects map[variantObject]int64

	// selectedVariants records, per owner and variation declaration, the variant bound to it
	// in this run; routing realizes a `variant interface`'s connection only where it is selected.
	selectedVariants map[variantSelection]string

	// materializingConnectors holds the connectors whose ends are being attached,
	// so a connector reached from its own end is reported as a cycle.
	materializingConnectors map[connectorRef]bool

	// resolvingBindings guards binding endpoint resolution for one instance
	// feature, so a valueless binding cycle is reported rather than recursed.
	resolvingBindings map[featureValueRef]bool
	bindingOwners     map[featureValueRef]program.Origin

	// pendingBehaviors are the object behaviors attached but not yet run, drained
	// by the outermost materialization so a start reached from inside a running
	// behavior does not run it recursively.
	pendingBehaviors []*ObjectBehavior

	// attachingBehaviors are the members whose behaviors are attaching — bound,
	// materialized and initializing — but not yet recorded on the object: an
	// initialization that classifies the object (a bound feature typing it)
	// re-scans its types and must not attach the same member again.
	attachingBehaviors map[*Instance]map[*symbols.Symbol]bool

	// successionOrderNotes deduplicates succession notes per order and featuring object.
	successionOrderNotes map[successionOrderNoteKey]bool

	// behaviorRunDepth is the number of classifier-behavior starts under way.
	behaviorRunDepth int

	// stateExecutors are the live state machines this context can notify of a
	// completed feature write, in creation order.
	stateExecutors []*StateExecutor
	// actionExecutors are the live action runs over an occurrence, whose data
	// mirrors a write landing on it; a run leaves when it ends or is released.
	actionExecutors []*ActionExecutor

	// featureWriteDepth coalesces nested stores into one completed write.
	featureWriteDepth  int
	featureWriteState  bool
	featureWriteBefore map[*FeatureValue]featureWriteValue
	featureWriteOrder  []*FeatureValue

	// readRecorders collect feature values read by an observed change condition.
	readRecorders [][]*FeatureValue
	// verdictReads collect the feature values a verdict's conditions read, one
	// list per verdict being judged (see behavior_start_failure.go).
	verdictReads [][]*FeatureValue

	// declarative makes the context read declared values only: no classifier
	// behavior starts when an object is materialized (see DeclaredReader).
	declarative bool

	// coverageGaps holds the constructs this run performed in one order without
	// a choice point, recorded once each (coverage_gap.go).
	coverageGaps map[CoverageGap]bool
	// unevaluated holds, by satisfaction, why one could not be evaluated at a state reached.
	unevaluated map[*symbols.Symbol]string
	// coverage holds the states this run entered and the transitions it took,
	// qualified by the object running the machine, whether or not it is traced.
	coverage map[coverageKey]CoverageEntry
	// covering is whether a check or an exploration runs this context and reads its coverage.
	covering bool

	// heldBehaviors are the behaviors already holding work when the outermost
	// start under way began: a driver put it in flight, and dispatches it.
	heldBehaviors map[*ObjectBehavior]bool
	// holdingDriven marks that hold however it came out, nil map included; a
	// nested start leaves the driving to the outermost one.
	holdingDriven bool

	// objectBehaviors are every behavior an object of this context runs, so a
	// drain to quiescence can re-run one a sibling's send woke.
	objectBehaviors []*ObjectBehavior

	// trace records evaluation, nil when not tracing.
	trace *TraceRecorder
	// stepWrites is the ledger of the action step under way, nil between steps.
	stepWrites *stepWriteLedger
	// choiceSerials numbers the choice points this context classifies (order_marks.go).
	choiceSerials *choiceSerials
	// controls is the choice points the move under way stands on by control: the
	// guards read and branches drawn around it (order_marks.go), each once.
	controls []int64
	// controlSet is controls sorted, nil until controlling computes it, and
	// controlHeld the same by serial, which keeps each once.
	controlSet              []int64
	controlHeld             map[int64]struct{}
	activeTransitionChoices []int64
	// performing is the node whose performance the executor running is, nil for a
	// run of its own: a body's own place is stamped as that performance's.
	performing lower.FlowNode
	// performingParams are the parameters of the action performing runs, which
	// are that performance's own as its pins are.
	performingParams map[*symbols.Symbol]bool
	// writtenFeatures records (inst, fv) pairs stored by the statement under way
	// so order marks can attach to the exact written feature values.
	writtenFeatures []featureMarkKey
	trackingWrites  int

	// actionDepth is the number of action invocations currently on the stack,
	// bounding recursion across nested action executors.
	actionDepth int

	// body is the body run on the stack a breakpoint or a wait on the clock
	// pauses (action_body_run.go), nil while none is.
	body *bodyRun
	// invoking marks an invocation evaluated in one piece with no body on the stack:
	// the order of its tokens is still a choice of the invoking move.
	invoking bool
	// clockHeldBy names the behavior on the stack that must end at the instant it
	// runs at, so no wait on the clock under it may advance the clock; "" for none.
	clockHeldBy string

	// calcDepth is the number of calc invocations currently on the stack, which
	// maxCalcDepth bounds, so a recursion evaluates while it stays within it.
	calcDepth    int
	maxCalcDepth int64

	// maxSweepRuns bounds the runs one parameter sweep or sample asks for.
	maxSweepRuns int64

	// maxIntegerBits bounds the magnitude, in bits, of one Integer a run computes.
	maxIntegerBits int64
	// unitSystem is the unit system computed quantities are reported in, none by default.
	unitSystem semantics.UnitSystem

	// freeInvocationFrames are the frames of returned calc invocations, kept so a
	// recursion reuses storage rather than allocating per call.
	freeInvocationFrames []*invocationFrame

	// argStack holds the positional arguments of the calc invocations under way,
	// innermost last, so an invocation borrows rather than allocates its storage.
	argStack []Value

	// scalarStack holds the frames of the compiled calc invocations under way —
	// parameters, then body locals — innermost last, the compiled tier's
	// counterpart of argStack.
	scalarStack []scalar

	// libraryArgBuf holds the boxed arguments of the library call a compiled body
	// is making, and libraryEval the context a collection built-in it calls takes.
	libraryArgBuf []Value
	libraryEval   EvalContext

	// compileCalcs enables the compiled tier for eligible calc bodies; the
	// OPENSYSML_CALC_COMPILE escape hatch clears it.
	compileCalcs bool

	// probes is the number of probes under way; see beginProbe.
	probes int
	// identityScans counts the walks over every held identity made to release
	// the ones a probe took (see holdsIdentityFrom); a probe that took none makes no walk.
	identityScans int
	// statementOrderSweep resolves statement-order choices locally while a probe
	// enumerates the orders it can observe.
	statementOrderSweep       *statementOrderSweep
	statementOrderGuard       bool
	statementOrderGuardLabel  string
	statementOrderGuardBodies map[string]bool
	invocationOrderMemo       *invocationOrderMemo
	orderAnalysis             map[*symbols.Symbol]*bodyOrderAnalysis
	// journals is the number of probes and transactions under way: while one is,
	// every change is journaled for it to undo; see beginJournal.
	journals int
	// journalWrites are the feature values the journals under way changed, with
	// what each held before, restored as each is undone.
	journalWrites []journalWrite
	// journalUndos restore what else the journals under way changed on an object —
	// the identities it keeps for connectors not yet materialized — run in reverse
	// as each is undone; see noteProbeUndo.
	journalUndos []func()
	// snapshots are the live snapshots of this context, oldest first (snapshot.go);
	// each is a journal under way.
	snapshots []*Snapshot
	// deriving are the `=` values being derived, innermost last; every feature
	// value read while one is records it as a dependent (see dependents.go).
	deriving []derivation
	// mirroringBodyCell counts the body-cell mirrors writing an occurrence feature, whose
	// write the cell they mirror need not adopt.
	mirroringBodyCell int
	// tracing observes the derivations under way, innermost last, for the reads
	// that decide whether each is one every occurrence of its shape shares.
	tracing []derivationTrace
	// shareDefaults turns on the sharing of derived defaults between occurrences of
	// one shape; sharedDefaults holds them, shapes interns the shapes they are
	// keyed by, and sharedTaken counts the values taken from it (shared_default.go).
	shareDefaults  bool
	sharedDefaults map[sharedKey]*sharedDefault
	shapes         map[shapeNode]*shapeNode
	sharedTaken    int64
	// verdicts is the span sharing verdicts between objects of one shape; nil outside one.
	verdicts *verdictMemo
	// checkObjects are the objects the innermost check under way made for itself (constructed_objects.go).
	checkObjects *checkObjects
	// behaviorsAttached counts the object behaviors attached so far, so a
	// derivation knows whether one was attached under it.
	behaviorsAttached int64
	// runBoundaries mark, innermost last, where in objectBehaviors and in
	// pendingBehaviors the behaviors a change still to be kept or undone attached
	// begin: the only ones a drain under it may run (see nextRunnableBehavior).
	runBoundaries []runBoundary
	// storing are the stores under way, innermost last, each keeping the journal of the hold
	// it reached open until the behaviors the hold started have run (see storedBeforeStarting).
	storing []*storing
	// run is the state of the run under way, or of the latest one ended; see beginRun.
	run *runState
	// runDepth is the number of runs currently under way, so the state is installed
	// per top-level run rather than kept over the context's whole life.
	runDepth int

	// schedule is the policy the next run resolves its choice points under.
	schedule SchedulePolicy
	// modelSeed fixes the modeled draws of the runs, whatever the policy (modeled.go).
	modelSeed modelSeed
	// drawPolicy is how the runs resolve their random draws (draw_policy.go).
	drawPolicy DrawPolicy
	// exploring is the exploration run this context's runs take part in, nil
	// outside Explore (explore.go).
	exploring *exploreRun
	// replaying is the witness this context's runs follow in turn under a
	// `replay` policy (replay.go), nil under any other.
	replaying *replayRun
	// choices are the choice points the context's runs resolved, in order: the
	// witness a replay of them follows.
	choices []ChoiceTaken
	// draws are the random draws the context's runs made, in order (modeled.go).
	draws []DrawTaken

	// messages are the signals in flight, oldest first. The bus is context-wide,
	// so a message one behavior sends can be accepted in another.
	messages      []Message
	messageSerial uint64
	// bus counts what changed the messages in flight; writes counts the feature
	// values written or restored. A machine's poll of the bus is memoized on them.
	bus    busSerials
	writes uint64
	// polling, while a machine scans the bus, notes what the scan read beyond it.
	polling *pendingMemo
	// mail, while a state's do behavior runs, is where its accepts look in place
	// of the bus: the message its machine dispatched to it, none between dispatches.
	mail *[]Message

	// clock is the simulation time every executor of this context shares, and
	// clockRun the run an advance of it draws its due-order choices from.
	clock    Clock
	clockRun executorRun
	// advance is the advance of the clock under way, nil outside one: where a
	// behavior that fails while it runs is noted for the advance to report.
	advance *clockAdvance
	// futures memoizes what each executor on the clock may still touch, for
	// telling the turns whose moves interleave.
	futures *futureFootprints
	// work counts the changes that can leave an attached behavior holding work;
	// quiescent is the memo a full scan leaves when it finds them all idle.
	work      uint64
	quiescent quiescence
	// holding is the memo a full scan leaves when it finds some holding work.
	holding heldWork
	// held counts the behaviors that entered held on a succession; noneHeld is
	// the memo the cycle check leaves when it finds none held at that count.
	held     uint64
	noneHeld noneHeldMemo
	// onStack lists the runs of the executors whose calls are under way, outermost first.
	onStack []*executorRun

	// derivingFeatureValues holds the feature values whose defaults are being evaluated, so a
	// default that refers back to its own feature value is reported as a cycle.
	derivingFeatureValues map[featureValueRef]bool
	// readingHolders holds the feature values being read as holders of another's objects
	// (materializeHolders), so holders listing each other are each read once.
	readingHolders map[featureValueRef]bool

	// collectingSubsets holds the feature values whose subsetting features are being read,
	// so features that subset each other are reported as a cycle.
	collectingSubsets map[featureValueRef]bool
	// leadingSubsetters holds the single-valued feature values reading their leading subsetter.
	leadingSubsetters map[featureValueRef]bool
	// readingLed holds the feature values reading the single-valued feature whose value they hold.
	readingLed map[featureValueRef]bool
	// boundOutside holds, per bound feature value checked, the error of its value lying outside a feature it subsets.
	boundOutside map[featureValueRef]error
	// checkingOutside marks the feature values whose boundOutside verdict is being reached.
	checkingOutside map[featureValueRef]bool
	// awaitedOutside is the feature values the verdict being reached read while theirs was still being reached.
	awaitedOutside map[featureValueRef]bool
	// settled is the objects whose subsetting features were read together (settleSubsetting).
	settled map[int64]bool
	// settledRefusals is what those reads reported, by the feature read.
	settledRefusals map[featureValueRef]error
	// readingBound is the features whose bound features are being read ahead of them (readBoundData).
	readingBound map[featureValueRef]bool
	// materializing counts the reads materializing each feature value.
	materializing map[featureValueRef]int
	// readingSubsetted holds the optional features whose subsetted collections are
	// being read ahead of them, so two subsetting each other do not recurse.
	readingSubsetted map[featureValueRef]bool
	// drawingSubsetters holds the features drawing their values from what they subset
	// (materializeFromSubsetted), so a read of the subsetted feature meanwhile skips them.
	drawingSubsetters map[featureValueRef]bool
	// skippedBy holds, per subsetter skipped while drawing, the feature values read without it, which are
	// read again where they lack the value it comes to hold (rereadSkipping).
	skippedBy map[*FeatureValue][]*FeatureValue
	// readingHoldersOf holds the features whose holders are being read ahead of them
	// (materializeHolders), so a holder's derivation does not give way to a read of one again.
	readingHoldersOf map[featureValueRef]bool

	// resolvingNamespaceClasses holds the namespace binding classes being resolved, so
	// a member read while one is under way resolves as usual rather than recursing.
	resolvingNamespaceClasses map[*namespaceClass]bool
	// namespaceChainReads holds the classes whose chain ends are being evaluated:
	// such a read of a member of the same class is a cyclic dependency.
	namespaceChainReads map[*namespaceClass]bool
	// namespaceChainTakes holds the classes whose chain end under evaluation takes the class's
	// value, the model stating none for its last feature, with the fewest values that feature holds.
	namespaceChainTakes map[*namespaceClass]int64
	// heldConstruction is the constructor value a namespace usage or a feature is taking,
	// innermost first: the object it makes starts once it is held, not as it is made.
	heldConstruction *heldConstruction
	// heldStarts is the objects made while a package's reference takes its value, innermost
	// first: they start once the reference holds them, so their sends are routed through it.
	heldStarts *heldStarts
	// namespaceCollecting holds the namespace usages whose subsetting usages are
	// being read, so two subsetting each other are reported as a cycle.
	namespaceCollecting map[*symbols.Symbol]bool

	// bodyMemberReading holds the members of `{ … }` bodies whose values are being evaluated,
	// by declaration: a namesake a nested body declares is another feature, not a cycle.
	bodyMemberReading map[*symbols.Symbol]bool
	// bodyOccurrences is the object each part a `{ … }` body declares denotes, per object
	// the body's value is read on; an entry whose object is gone is made again.
	bodyOccurrences map[bodyOccurrenceKey]int64
}

// featureValueRef identifies one feature value of one instance.
type featureValueRef struct {
	instance int64
	feature  string
}

// featureOfType names a declared feature read as a feature of one type.
type featureOfType struct {
	feature, owner *symbols.Symbol
}

// variantSelection identifies a variation point of one object, by the declaration
// owning its variants: same-named variations are distinct, and so are two objects' selections.
type variantSelection struct {
	owner     int64
	variation *symbols.Symbol
}

// connectorRef identifies one connector being materialized in the context of
// the object whose features its ends name.
type connectorRef struct {
	owner     int64
	connector *symbols.Symbol
}

// NewContext creates a run's context over the model-derived part model.
// maxSteps sets the runaway guard (step counter limit); the executor bounds take
// their defaults, which SetBudgets replaces.
// It panics if maxSteps <= 0: the limit is a programmer-supplied invariant, not
// user input, so callers must pass a positive value.
func NewContext(model *Model, maxSteps int64) *Context {
	if maxSteps <= 0 {
		panic(fmt.Sprintf("runtime: maxSteps must be > 0, got %d", maxSteps))
	}
	if model == nil {
		panic("runtime: NewContext needs a Model")
	}
	ctx := &Context{
		model:       model,
		maxSteps:    maxSteps,
		instances:   make(map[int64]*Instance),
		lives:       make(map[int64]life),
		shots:       make(map[int64]occurrenceShots),
		startValues: make(map[int64]map[string]Value),
		fired:       make(map[int64][]int64),

		compileCalcs: calcCompileFromEnv(),

		choiceSerials: &choiceSerials{},

		run: &runState{
			calcUsageRuns: make(map[int64]map[calcUsageKey]*calcRun),
		},
		calcUsageRunning: make(map[calcUsageKey]*loadedCalc),

		maxActionSteps: DefaultMaxActionSteps,
		maxStateEvents: DefaultMaxStateEvents,
		maxDoSteps:     DefaultMaxDoSteps,
		maxElements:    DefaultMaxElements,
		maxCalcDepth:   DefaultMaxCalcDepth,
		maxSweepRuns:   DefaultMaxSweepRuns,
		maxIntegerBits: DefaultMaxIntegerBits,

		occurrences:       make(map[*symbols.Symbol][]int64),
		usageOccurrences:  make(map[calcUsageKey]int64),
		occurrenceTails:   make(map[*symbols.Symbol]*requiredMembers),
		namespaceBindings: make(map[*symbols.Symbol]Value),
		bindingReads:      make(map[*symbols.Symbol]*bindingReads),
		metadataObjects:   make(map[metadataAnnotation]int64),
		variantObjects:    make(map[variantObject]int64),
		selectedVariants:  make(map[variantSelection]string),

		materializingConnectors: make(map[connectorRef]bool),
		derivingFeatureValues:   make(map[featureValueRef]bool),
		readingHolders:          make(map[featureValueRef]bool),
		resolvingBindings:       make(map[featureValueRef]bool),
		bindingOwners:           make(map[featureValueRef]program.Origin),
		collectingSubsets:       make(map[featureValueRef]bool),
		leadingSubsetters:       make(map[featureValueRef]bool),
		readingLed:              make(map[featureValueRef]bool),
		boundOutside:            make(map[featureValueRef]error),
		checkingOutside:         make(map[featureValueRef]bool),
		settled:                 make(map[int64]bool),
		settledRefusals:         make(map[featureValueRef]error),
		readingBound:            make(map[featureValueRef]bool),
		materializing:           make(map[featureValueRef]int),
		readingSubsetted:        make(map[featureValueRef]bool),
		drawingSubsetters:       make(map[featureValueRef]bool),
		skippedBy:               make(map[*FeatureValue][]*FeatureValue),
		readingHoldersOf:        make(map[featureValueRef]bool),
		successionOrderNotes:    make(map[successionOrderNoteKey]bool),

		resolvingNamespaceClasses: make(map[*namespaceClass]bool),
		namespaceChainReads:       make(map[*namespaceClass]bool),
		namespaceChainTakes:       make(map[*namespaceClass]int64),
		namespaceCollecting:       make(map[*symbols.Symbol]bool),
		bodyMemberReading:         make(map[*symbols.Symbol]bool),
		bodyOccurrences:           make(map[bodyOccurrenceKey]int64),

		shareDefaults:  sharedDefaultsFromEnv(),
		sharedDefaults: make(map[sharedKey]*sharedDefault),
		shapes:         make(map[shapeNode]*shapeNode),
	}
	ctx.took = &idMark{high: 1}
	ctx.ids = newIDSequence(ctx.took)
	return ctx
}

// Model returns the model-derived part this context runs over.
func (ctx *Context) Model() *Model {
	return ctx.model
}

// declaredSymbol is the symbol a scope tree registered with the model declares
// for the declaration sym stands for, or sym itself when none does.
func (ctx *Context) declaredSymbol(sym *symbols.Symbol) *symbols.Symbol {
	return ctx.model.declaredSymbol(sym)
}

// collectDeclared records the symbol declaring each element under scope, by the element's key.
func collectDeclared(scope *symbols.Scope, into map[symbols.ElementKey]*symbols.Symbol) {
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym.Decl != nil {
			into[symbols.KeyOf(sym)] = sym
		}
		return true
	})
	for _, child := range scope.Children() {
		collectDeclared(child, into)
	}
}

// sourceLocation renders where a span in a file was written, as
// `file:line:col`. It falls back to a byte offset for a file whose text was not
// registered, and to the file name alone when there is no span, so a diagnostic
// always says as much as the context knows.
func (ctx *Context) sourceLocation(file string, span source.Span) string {
	if file == "" {
		return ""
	}
	sf, ok := ctx.model.sources[file]
	if !ok || span.End() > sf.Len() {
		if span.Len == 0 && span.Offset == 0 {
			return file
		}
		return fmt.Sprintf("%s:#%d", file, span.Offset)
	}
	pos := sf.Lines().PosAt(span.Offset)
	return fmt.Sprintf("%s:%d:%d", file, pos.Line, pos.Col)
}

// SetTrace attaches a trace recorder to this context, so that every expression
// and calc evaluated through it is recorded. Pass nil to stop tracing.
func (ctx *Context) SetTrace(tr *TraceRecorder) {
	ctx.trace = tr
}

// Trace is the recorder attached to this context, nil when not tracing.
func (ctx *Context) Trace() *TraceRecorder {
	return ctx.trace
}

// SetSchedule sets the policy the runs started from now on resolve their choice
// points under; a run already under way keeps the one it started with. An
// `explore` policy is ErrExploreUndriven: it is driven by Explore. A `replay`
// policy starts its witness over, which the runs then follow in turn.
func (ctx *Context) SetSchedule(policy SchedulePolicy) error {
	if _, explores := policy.Exploration(); explores {
		return fmt.Errorf("%w: %s replays whole runs from the start, so it is driven by Explore", ErrExploreUndriven, policy)
	}
	ctx.schedule = policy
	ctx.replaying = nil
	if policy.kind == scheduleReplay {
		ctx.replaying = newReplayRun(policy.replay.witness)
	}
	return nil
}

// ErrRescheduleMidRun is Reschedule from inside a step.
var ErrRescheduleMidRun = errors.New("reschedule inside a step")

// Reschedule is SetSchedule reaching the runs driven call by call as well — the
// clock and the behaviors the objects run — which resolve their choice points
// under the policy from their next step on, as a run started under it would from
// its first: their configurations, pending events, clock and choices so far are
// kept, and the draws of a seeded policy start over. It fails with
// ErrRescheduleMidRun from inside a step.
func (ctx *Context) Reschedule(policy SchedulePolicy) error {
	if ctx.runDepth > 0 || ctx.actionDepth > 0 || ctx.calcDepth > 0 || ctx.body != nil || ctx.probes > 0 {
		return ErrRescheduleMidRun
	}
	if err := ctx.SetSchedule(policy); err != nil {
		return err
	}
	for _, state := range ctx.drivenRunStates() {
		state.scheduler = ctx.newScheduler()
	}
	return nil
}

// drivenRunStates are the states of the runs driven call by call, each once.
func (ctx *Context) drivenRunStates() []*runState {
	var states []*runState
	add := func(state *runState) {
		if state != nil && !slices.Contains(states, state) {
			states = append(states, state)
		}
	}
	add(ctx.clockRun.state)
	for _, behavior := range ctx.objectBehaviors {
		switch {
		case behavior.State != nil:
			add(behavior.State.driven.state)
		case behavior.Action != nil:
			add(behavior.Action.driven.state)
		}
	}
	return states
}

// beginExploration makes the context's runs the given run of an exploration; the
// state installed for a run no bracket began starts over, drawing from it.
func (ctx *Context) beginExploration(policy SchedulePolicy, run *exploreRun) {
	ctx.schedule = policy
	ctx.exploring, ctx.replaying = run, nil
	ctx.run = ctx.newRunState()
}

// newScheduler starts the resolutions of one run under the context's policy.
func (ctx *Context) newScheduler() *scheduler {
	return ctx.schedulerUnder(ctx.schedule)
}

// schedulerUnder starts one run's resolutions under policy, drawing from the
// exploration or the witness the context's runs share.
func (ctx *Context) schedulerUnder(policy SchedulePolicy) *scheduler {
	s := policy.start()
	s.explore = ctx.exploring
	if policy.kind == scheduleReplay && ctx.replaying != nil {
		s.replay = ctx.replaying
	}
	if s.replay != nil {
		s.replay.ctx = ctx
	}
	s.modeled = ctx.modeledUnder(policy, s.replay)
	s.draws = ctx.drawPolicy
	if s.replay != nil {
		s.draws = s.replay.policy
	}
	return s
}

// Schedule returns the policy the next run resolves its choice points under.
func (ctx *Context) Schedule() SchedulePolicy {
	return ctx.schedule
}

// scheduling returns the resolutions the run under way draws, starting them for
// a run no bracket began.
func (ctx *Context) scheduling() *scheduler {
	if ctx.run.scheduler == nil {
		ctx.run.scheduler = ctx.newScheduler()
	}
	return ctx.run.scheduler
}

// Semantics returns the semantic model this context operates over.
func (ctx *Context) Semantics() *semantics.Model {
	return ctx.model.semantics
}

// conforms is the model's conformance across scope trees: the index and a
// document each build a symbol of their own for one declaration, so a symbol
// conforms to another declared by the same node as it or one of its supertypes.
func (ctx *Context) conforms(a, b *symbols.Symbol) bool {
	if ctx.modelConforms(a, b) {
		return true
	}
	if a == nil || b == nil || b.Decl == nil {
		return false
	}
	if a.Decl == b.Decl {
		return true
	}
	for _, sup := range ctx.model.semantics.AllSupertypes(a) {
		if sup != nil && sup.Decl == b.Decl {
			return true
		}
	}
	return false
}

// Resolver returns the name resolver this context resolves references with.
func (ctx *Context) Resolver() *resolve.Resolver {
	return ctx.model.resolver
}

// SourceLocation renders where a span in a file was written, as `file:line:col`,
// falling back to a byte offset for a file whose text was not registered.
func (ctx *Context) SourceLocation(file string, span source.Span) string {
	return ctx.sourceLocation(file, span)
}

// idSequence hands out instance identities, one per object over the contexts
// sharing it. Of each it keeps only its mark, so a context dropped is not kept alive.
type idSequence struct {
	next  int64
	marks []*idMark
}

// idMark is one past the highest identity a context took from its sequence and
// has not rolled back; it outlives the context, so what a dropped one took stays taken.
type idMark struct {
	high int64
}

// newIDSequence starts the identities of one context at 1; 0 is no identity.
func newIDSequence(mark *idMark) *idSequence {
	return &idSequence{next: 1, marks: []*idMark{mark}}
}

// share hands the sequence to ctx as well, raised past what ctx handed out so far.
func (s *idSequence) share(ctx *Context) {
	s.atLeast(ctx.ids.next)
	ctx.ids.marks = slices.DeleteFunc(ctx.ids.marks, func(m *idMark) bool { return m == ctx.took })
	s.marks = append(s.marks, ctx.took)
	ctx.ids = s
}

// take hands out the next identity to the context marked by mark.
func (s *idSequence) take(mark *idMark) int64 {
	id := s.next
	s.next++
	mark.high = s.next
	return id
}

// atLeast raises the sequence to hand out id next, never lowering it.
func (s *idSequence) atLeast(id int64) {
	if id > s.next {
		s.next = id
	}
}

// release hands out id next again once ctx, rolling back, holds no identity from id
// on — but never one another context sharing the sequence took.
func (s *idSequence) release(ctx *Context, id int64) {
	if ctx.holdsIdentityFrom(id) {
		return
	}
	ctx.took.high = min(ctx.took.high, id)
	next := id
	for _, mark := range s.marks {
		next = max(next, mark.high)
	}
	if next < s.next {
		s.next = next
	}
}

// holdsIdentityFrom reports whether an object, or a connector one set aside,
// holds an identity at or past id.
func (ctx *Context) holdsIdentityFrom(id int64) bool {
	ctx.identityScans++
	for _, r := range ctx.required {
		if r.first+r.count > id {
			if _, live := ctx.requiredOf(r.first); live {
				return true
			}
		}
	}
	for held, inst := range ctx.instances {
		if held >= id {
			return true
		}
		for _, kept := range inst.keptConnectors {
			if len(kept) > 0 && slices.Max(kept) >= id {
				return true
			}
		}
		for _, kept := range inst.keptAnonymous {
			if kept.id >= id {
				return true
			}
		}
	}
	return false
}

// heldIdentities are the identities ctx holds: its objects' and those set aside
// for connectors not materialized again.
func (ctx *Context) heldIdentities() map[int64]bool {
	held := make(map[int64]bool, len(ctx.instances))
	for id, inst := range ctx.instances {
		held[id] = true
		for _, kept := range inst.KeptConnectorIDs() {
			held[kept] = true
		}
	}
	return held
}

// allocateID returns the next instance ID and increments the counter.
func (ctx *Context) allocateID() int64 {
	return ctx.ids.take(ctx.took)
}

// claimID counts id as taken by this context: an identity an object was made or
// adopted under rather than handed out here.
func (ctx *Context) claimID(id int64) {
	ctx.ids.atLeast(id + 1)
	ctx.took.high = max(ctx.took.high, id+1)
}

// runState is what one run keeps of itself: the budget it spent, what it noted
// (see note), its scheduler, and the calc usage evaluations of its open activations.
type runState struct {
	steps    int64
	elements int64
	// stepLimit and elementLimit override the context budgets for this run;
	// zero uses the context's configured budgets.
	stepLimit    int64
	elementLimit int64
	// fixedLimit marks an evidence probe's fixed caps: its refusals name no
	// variable that can lift them.
	fixedLimit bool
	// drawing is set while a value is tried for a feature drawing one (beginDraw).
	drawing bool
	// givenBack counts the steps spent trying values that were given up, which steps leaves out.
	givenBack int64
	notes     []RunNote
	// marks is what the run's values stand on (order_marks.go).
	marks orderMarks
	// performers are the objects the run's executors have performed on, kept
	// after an executor leaves the clock so a value of theirs is still matched.
	performers []*Instance
	// scheduler is the resolutions the run's choices draw from (scheduler.go).
	scheduler *scheduler
	// calcUsageRuns holds, per activation under way, each calc usage's one evaluation
	// its outputs answer from (calc_usage.go); nil until the run evaluates one.
	calcUsageRuns map[int64]map[calcUsageKey]*calcRun
	// extentCandidates holds, per type an extent was taken of, the namespace usages
	// that may hold one (extent.go).
	extentCandidates map[*symbols.Symbol]*extentCandidates
}

// notePerformer records the object an executor joining the clock performs on.
func (r *runState) notePerformer(w clockWaiter) {
	if self := executorSelf(w); self != nil && !slices.Contains(r.performers, self) {
		r.performers = append(r.performers, self)
	}
}

// newRunState is the state a run starts with, under the schedule policy set now.
func (ctx *Context) newRunState() *runState {
	return &runState{scheduler: ctx.newScheduler()}
}

// stepBudget is the step limit the current run answers under.
func (ctx *Context) stepBudget() int64 {
	if ctx.run != nil && ctx.run.stepLimit > 0 {
		return ctx.run.stepLimit
	}
	return ctx.maxSteps
}

// elementBudget is the element limit the current run answers under.
func (ctx *Context) elementBudget() int64 {
	if ctx.run != nil && ctx.run.elementLimit > 0 {
		return ctx.run.elementLimit
	}
	return ctx.maxElements
}

// budgetHint is the advice a budget refusal gives: an ordinary run names the
// variable that raises its limit, while a probe's cap is fixed by the runtime.
func (ctx *Context) budgetHint(what string, limit int64, env string) string {
	if ctx.run != nil && ctx.run.fixedLimit {
		return fmt.Sprintf("%d %s; evidence preview budget is fixed", limit, what)
	}
	return fmt.Sprintf("%d %s; raise %s to allow more", limit, what, env)
}

// newEvidenceRunState starts an evidence probe on a fresh bounded budget, so a
// caller that spent its own budget cannot suppress evidence or run without a limit.
func (ctx *Context) newEvidenceRunState() *runState {
	state := ctx.newRunState()
	state.stepLimit = min(ctx.maxSteps, DefaultMaxSteps)
	state.elementLimit = min(ctx.maxElements, DefaultMaxElements)
	state.fixedLimit = true
	// A preview nested in a run continues that run's stream; a top-level one
	// starts under the current settings, as an ordinary lazy read does.
	if ctx.runDepth > 0 && ctx.run != nil {
		state.scheduler = ctx.run.scheduler
	}
	return state
}

// enterRun brackets one call of the run with this state: a top-level call installs
// it, and it stays installed after so callers read that run; a nested one shares the outer's.
func (ctx *Context) enterRun(state *runState) func() {
	if ctx.runDepth == 0 {
		ctx.run = state
	}
	ctx.runDepth++
	return ctx.leaveRun
}

// leaveRun ends one call of the run under way.
func (ctx *Context) leaveRun() {
	ctx.runDepth--
}

// PreserveRun brackets inspection calls with a fresh budget while keeping the
// run's order marks, notes, and performers across lazy materialization.
func (ctx *Context) PreserveRun() func() {
	if ctx.run == nil {
		return ctx.beginRun()
	}
	prev := ctx.run
	if ctx.runDepth == 0 {
		fresh := ctx.newRunState()
		fresh.notes = prev.notes
		fresh.marks = prev.marks
		fresh.performers = prev.performers
		ctx.run = fresh
	}
	ctx.runDepth++
	return func() {
		ctx.runDepth--
		if ctx.runDepth == 0 {
			prev.notes = ctx.run.notes
			prev.marks = ctx.run.marks
			prev.performers = ctx.run.performers
			ctx.run = prev
		}
	}
}

// beginRun starts a run and returns the function that ends it: a top-level run
// starts on a fresh state, so the budget bounds one run, not a whole session.
// An enclosing body does not drive this run; its own token bodies may pause on waits.
func (ctx *Context) beginRun() func() {
	ctx.enterNestedRun()
	outer := ctx.body
	ctx.body = nil
	return func() {
		ctx.body = outer
		ctx.runDepth--
	}
}

// nestRun is beginRun for a run the body on the stack pauses for: a nested action
// performed from a body, whose waits pause the body.
func (ctx *Context) nestRun() func() {
	ctx.enterNestedRun()
	return ctx.leaveRun
}

// enterNestedRun enters the run under way, else a fresh one; leaveRun ends the call.
func (ctx *Context) enterNestedRun() {
	if ctx.runDepth == 0 {
		ctx.run = ctx.newRunState()
	}
	ctx.runDepth++
}

// executorRun is a run driven call by call: its state, nil until its first call
// begins it, which every later call resumes; owned when that state is its own
// rather than an enclosing run's.
type executorRun struct {
	state *runState
	owned bool
	// under is the run the latest call moved the executor in: state, or the
	// run installed over it when the call was nested, as under the clock's advance.
	under *runState
	// exec is the executor the run drives, nil for the clock's; caller is the run
	// a callee's executor was begun under, whose performance encloses it.
	exec   endable
	caller *executorRun
	// serial counts the calls into the executor and into those begun under it;
	// active is how many of them are under way.
	serial uint64
	active int
}

// endable is an executor whose performance an occurrence's end may end.
type endable interface {
	// endsWith reports whether the executor's performance ends with the objects
	// ended: its occurrence or performer, or the performance it is a step of.
	endsWith(ended map[int64]bool) bool
	// endTerminated ends the executor's performance where it is, terminated.
	endTerminated()
	// performerEnded reports whether the executor's occurrence or performer has ended.
	performerEnded() bool
}

// endsWithin reports whether the run's executor ends with the objects ended.
func (run *executorRun) endsWithin(ended map[int64]bool) bool {
	return run != nil && run.exec != nil && run.exec.endsWith(ended)
}

// beginExecutorRun brackets one call into a call-by-call driven executor: the run's
// own state, fresh at its first call, is installed for each, whatever ran in between.
// The run is on the stack of executors under way until the call returns.
func (ctx *Context) beginExecutorRun(run *executorRun) func() {
	if run.state == nil {
		if ctx.runDepth > 0 {
			run.state = ctx.run
		} else {
			run.state, run.owned = ctx.newRunState(), true
		}
	}
	run.stir(1)
	ctx.onStack = append(ctx.onStack, run)
	leave := ctx.enterRun(run.state)
	run.under = ctx.run
	ctx.workChanged()
	// A call into an executor whose performer ended in between finds its performance over.
	if run.exec != nil && run.exec.performerEnded() {
		run.exec.endTerminated()
	}
	return func() {
		leave()
		ctx.onStack = ctx.onStack[:len(ctx.onStack)-1]
		run.stir(-1)
		ctx.workChanged()
	}
}

// stir counts a change of what the run's executor holds, from a call into it or
// into one begun under it (entered +1, left -1) or a restore (0); a memo over the
// executor's state keys on the count and stands only while no call is under way.
func (run *executorRun) stir(entering int) {
	for r := run; r != nil; r = r.caller {
		r.serial++
		r.active += entering
	}
}

// settled reports whether no call into the run's executor, or into one begun
// under it, is under way.
func (run *executorRun) settled() bool { return run.active == 0 }

// innermostRun is the run of the executor whose call is under way, nil outside any.
func (ctx *Context) innermostRun() *executorRun {
	if len(ctx.onStack) == 0 {
		return nil
	}
	return ctx.onStack[len(ctx.onStack)-1]
}

// underWay reports whether a call into run's executor is on the stack.
func (ctx *Context) underWay(run *executorRun) bool {
	return slices.Contains(ctx.onStack, run)
}

// endedWhole is the refusal of a call-by-call run of its own that ended with
// witness moves left over; one sharing an enclosing run, or stepped inside one
// (the clock's advance), leaves them to it.
func (ctx *Context) endedWhole(run *executorRun) error {
	if !run.owned || ctx.run != run.state {
		return nil
	}
	return run.state.scheduler.unfollowed("the run ended")
}

// previewExecutorRun installs, for a preview of a call into a call-by-call driven
// executor, the state that call would run on, restored after; nothing is begun.
func (ctx *Context) previewExecutorRun(run *executorRun) func() {
	if ctx.runDepth > 0 {
		return func() { /* nested: the outer run's state */ }
	}
	saved := ctx.run
	if run.state != nil {
		ctx.run = run.state
	} else {
		ctx.run = ctx.newRunState()
	}
	ctx.workChanged()
	return func() { ctx.run = saved; ctx.workChanged() }
}

// endExecutorRun brackets the release of a call-by-call driven run: its leftovers
// are ended on its own state, nested or not, and the state installed before is restored.
func (ctx *Context) endExecutorRun(run *executorRun) func() {
	if run.state == nil {
		return func() { /* never begun: nothing of its own to end */ }
	}
	saved := ctx.run
	ctx.run = run.state
	return func() { ctx.run = saved }
}

// beginProbe brackets an evaluation previewing what a run would do, restoring the
// budget, trace, bus, variant selections, objects made (identities included),
// behaviors attached, every feature value written (see noteProbeWrite) and every
// other change noted (see noteProbeUndo) after. The writes it makes are not the
// step's (see noteWrite); behaviors it starts are the only ones it runs (see nextRunnableBehavior).
func (ctx *Context) beginProbe() func() {
	run := ctx.run
	steps, elements, trace, writes := run.steps, run.elements, ctx.trace, ctx.stepWrites
	// A nested probe inside an evidence preview keeps its steps charged to the
	// preview's counter, so a dotted read cannot spend the same allowance twice.
	keepCharges := run.fixedLimit && ctx.probes > 0
	ids, nextID, tookHigh := ctx.ids, ctx.ids.next, ctx.took.high
	endBoundary := func() { /* no boundary to close */ }
	if ctx.probes == 0 {
		endBoundary = ctx.beginRunBoundary()
	}
	_, rollback := ctx.beginJournal()
	restoreSchedule := run.scheduler.mark()
	restoreBody := ctx.syncBoundary()
	ctx.trace, ctx.stepWrites = nil, nil
	ctx.runDepth++
	ctx.probes++
	return func() {
		restoreBody()
		rollback()
		endBoundary()
		restoreSchedule()
		// A read that took no identity has nothing to release: scanning every
		// held identity for one would make a population of probes quadratic.
		if ctx.ids == ids && (ctx.ids.next != nextID || ctx.took.high != tookHigh) {
			ids.release(ctx, nextID)
		}
		ctx.probes--
		ctx.leaveRun()
		ctx.trace, ctx.stepWrites = trace, writes
		if !keepCharges {
			run.steps, run.elements = steps, elements
		}
	}
}

// triedPerStep is how many steps the values a run tries and gives up may spend for each step of its limit.
const triedPerStep = 100

// beginDraw brackets trying a feature's values in turn. charge gives back what one given up spent but a step, and fails
// once they spend triedPerStep times the step limit. Within another drawing or an evidence preview it gives none back.
func (ctx *Context) beginDraw() (charge func() error, end func()) {
	run := ctx.run
	if run.drawing || run.fixedLimit {
		return func() error { return nil }, func() { /* what brackets this one ends */ }
	}
	run.drawing = true
	steps := run.steps
	return func() error {
		run.givenBack += run.steps - steps
		if run.givenBack/triedPerStep >= ctx.stepBudget() {
			return ctx.stepLimitExceeded()
		}
		run.steps = steps
		err := ctx.incrementStep()
		steps = run.steps
		return err
	}, func() { run.drawing = false }
}

// runBoundary is where in objectBehaviors and pendingBehaviors the behaviors
// attached since a change began start.
type runBoundary struct {
	behaviors, pending int
}

// beginRunBoundary confines drains to the behaviors attached from now until the
// returned function is called: what an older behavior does cannot be undone.
func (ctx *Context) beginRunBoundary() func() {
	ctx.runBoundaries = append(ctx.runBoundaries, runBoundary{
		behaviors: len(ctx.objectBehaviors),
		pending:   len(ctx.pendingBehaviors),
	})
	return func() { ctx.runBoundaries = ctx.runBoundaries[:len(ctx.runBoundaries)-1] }
}

// beginJournal brackets a change to be kept whole or not at all: the feature
// values written (see noteProbeWrite), the other changes noted (see
// noteProbeUndo — variant selections among them), the bus, and the objects made
// and behaviors attached are journaled until commit keeps them or rollback
// restores them. A commit inside an enclosing journal leaves the entries to it.
func (ctx *Context) beginJournal() (commit, rollback func()) {
	mark := ctx.markJournal()
	ctx.journals++
	commit = func() {
		ctx.journals--
		if ctx.journals == 0 {
			ctx.journalWrites, ctx.journalUndos = dropFrom(ctx.journalWrites, mark.writes), dropFrom(ctx.journalUndos, mark.undos)
		}
	}
	rollback = func() {
		ctx.journals--
		ctx.rollbackJournal(mark)
	}
	return commit, rollback
}

// journalWrite is a feature value a journal changed and what it held before.
type journalWrite struct {
	fv    *FeatureValue
	prior FeatureValue
}

// noteProbeWrite records a feature value about to change, for the probe or
// transaction under way to restore; outside one it records nothing.
func (ctx *Context) noteProbeWrite(fv *FeatureValue) {
	ctx.writes++
	if ctx.journals == 0 {
		return
	}
	ctx.journalWrites = append(ctx.journalWrites, journalWrite{fv: fv, prior: *fv})
}

// noteProbeUndo records how to restore state no feature value holds that is about
// to change, for the probe or transaction under way to run; outside one it
// records nothing.
func (ctx *Context) noteProbeUndo(undo func()) {
	if ctx.journals == 0 {
		return
	}
	ctx.journalUndos = append(ctx.journalUndos, undo)
}

// newActivation begins one activation: the identity of a single execution of a
// body, which the values a calc usage answers within it belong to.
func (ctx *Context) newActivation() int64 {
	ctx.activations++
	return ctx.activations
}

// newRun begins one behavior run: the identity a function closing over it carries,
// which no other run of the same behavior shares.
func (ctx *Context) newRun() int64 {
	ctx.runs++
	return ctx.runs
}

// endActivation forgets what an activation computed, once it has ended, and the
// activations of the calc usage evaluations it held.
func (ctx *Context) endActivation(activation int64) {
	runs, ok := ctx.run.calcUsageRuns[activation]
	if !ok {
		return
	}
	delete(ctx.run.calcUsageRuns, activation)
	for _, run := range runs {
		ctx.endActivation(run.activation)
	}
}

// incrementStep increments the step counter and returns ErrStepLimitExceeded at the
// effective budget, saturating rather than overflowing. The error names that budget.
func (ctx *Context) incrementStep() error {
	if ctx.interrupted() {
		return ErrInterrupted
	}
	if ctx.run.steps >= ctx.stepBudget() {
		if ctx.run.steps < math.MaxInt64 {
			ctx.run.steps++
		}
		return ctx.stepLimitExceeded()
	}
	if ctx.run.steps < math.MaxInt64 {
		ctx.run.steps++
	}
	return nil
}

// SetInterrupt installs the flag that stops this context's runs: once it is
// raised, the next evaluation step, action step or state machine unit fails
// with ErrInterrupted. The flag is shared, and the driver lowers it again.
func (ctx *Context) SetInterrupt(flag *atomic.Bool) { ctx.interrupt = flag }

// interrupted reports whether the driver stopped execution or the trace search ended.
func (ctx *Context) interrupted() bool {
	return (ctx.interrupt != nil && ctx.interrupt.Load()) ||
		(ctx.traceEnded != nil && ctx.traceEnded() != nil)
}

// stepLimitExceeded reports the step budget spent, naming the variable that raises
// it; kept out of line so the step charge on every evaluation inlines.
//
//go:noinline
func (ctx *Context) stepLimitExceeded() error {
	return fmt.Errorf("%w (%s)", ErrStepLimitExceeded, ctx.budgetHint("steps", ctx.stepBudget(), MaxStepsEnvVar))
}

// elementScope brackets one evaluation and returns the function releasing what
// it materialized, so the bound counts elements held at once, not in total.
func (ctx *Context) elementScope() func() {
	run, held := ctx.run, ctx.run.elements
	return func() { run.elements = held }
}

// beginStep brackets one evaluation outside a body: it answers the activation the
// evaluation runs in and the function ending it, releasing what it materialized.
func (ctx *Context) beginStep() (int64, func()) {
	activation := ctx.newActivation()
	release := ctx.elementScope()
	return activation, func() {
		ctx.endActivation(activation)
		release()
	}
}

// chargeElements counts elements an evaluation materializes, which unlike a step
// is memory the collection holding it keeps, against the element budget.
func (ctx *Context) chargeElements(n int64) error {
	ctx.run.elements += n
	// A count that overflowed is past any budget, so it reads as one.
	limit := ctx.elementBudget()
	if ctx.run.elements > limit || ctx.run.elements < 0 {
		return fmt.Errorf("%w (%s)", ErrElementLimitExceeded, ctx.budgetHint("elements", limit, MaxElementsEnvVar))
	}
	return nil
}

// Instance retrieves an instance by ID, so a caller holding a ValInstance can
// reach the object it names.
func (ctx *Context) Instance(id int64) (*Instance, bool) {
	return ctx.getInstance(id)
}

// InstanceIDs lists the identities of every object this context holds, in
// ascending order, so a caller can say which ids an unknown one is not among.
func (ctx *Context) InstanceIDs() []int64 {
	ids := make([]int64, 0, len(ctx.instances))
	for id := range ctx.instances {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// InstanceCount is how many objects this context holds, nested ones counted.
func (ctx *Context) InstanceCount() int {
	return len(ctx.instances)
}

// SetMaxInstances bounds the objects this context holds at once, nested ones
// counted, zero lifting it; the materialization past it is ErrInstanceLimitExceeded.
func (ctx *Context) SetMaxInstances(n int) {
	ctx.maxInstances = max(n, 0)
}

// MaxInstances is the bound SetMaxInstances set, zero when there is none.
func (ctx *Context) MaxInstances() int {
	return ctx.maxInstances
}

// instanceRoom is the refusal of one more object where the bound holds no more.
func (ctx *Context) instanceRoom() error {
	if ctx.maxInstances > 0 && len(ctx.instances) >= ctx.maxInstances {
		return fmt.Errorf("%w (%d objects held)", ErrInstanceLimitExceeded, ctx.maxInstances)
	}
	return nil
}

// getInstance retrieves an instance by ID.
func (ctx *Context) getInstance(id int64) (*Instance, bool) {
	inst, err := ctx.Reach(id)
	return inst, err == nil && inst != nil
}

// Reach is Instance saying why an object its id is reserved for could not be
// made; neither an object nor an error means no object has the id.
func (ctx *Context) Reach(id int64) (*Instance, error) {
	if inst, ok := ctx.instances[id]; ok {
		return inst, nil
	}
	if r, ok := ctx.requiredOf(id); ok {
		return ctx.requiredMember(r, id)
	}
	return nil, nil
}

// registerInstance stores an instance in the registry.
func (ctx *Context) registerInstance(inst *Instance) {
	if inst.ID <= 0 {
		panic(fmt.Sprintf("runtime: invalid instance ID %d (must be > 0)", inst.ID))
	}
	if _, exists := ctx.instances[inst.ID]; exists {
		panic(fmt.Sprintf("runtime: duplicate instance ID %d", inst.ID))
	}
	ctx.instances[inst.ID] = inst
	ctx.created = append(ctx.created, inst.ID)
	ctx.indexInstanceFeatureSlots(inst)
}

// EvaluateConstraint evaluates a constraint definition/usage naming no object:
// against the single object of this runtime carrying it, the declared defaults
// when there is none, ErrAmbiguousSubject when there are several. Checked against
// the defaults, `this` denotes an exemplar of the type made for the check and
// abandoned with it (exemplar.go).
// Returns (satisfied, error). If IsAssert=true, violation is an error.
// If IsAssert=false (assume), always returns (true, nil) but logs assumptions.
func (ctx *Context) EvaluateConstraint(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	return ctx.EvaluateConstraintOn(sym, scope, nil)
}

// RequireConstraint returns an ErrNotAConstraint usage error unless sym
// declares a constraint, so a caller can settle the kind before evaluating.
func RequireConstraint(sym *symbols.Symbol) error {
	if _, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		return nil
	}
	if ast.ConstraintReferenceOf(sym.Decl) != nil {
		return nil
	}
	switch decl := sym.Decl.(type) {
	case *ast.Definition:
		if decl.Kind == ast.DefConstraint {
			return nil
		}
	case *ast.Usage:
		if decl.Kind == ast.UsageConstraint {
			return nil
		}
	}
	return notOfKind(ErrNotAConstraint, sym, "constraint")
}

// RequireRequirement returns an ErrNotARequirement usage error unless sym
// declares a requirement.
func RequireRequirement(sym *symbols.Symbol) error {
	switch decl := sym.Decl.(type) {
	case *ast.Definition:
		if decl.Kind == ast.DefRequirement {
			return nil
		}
	case *ast.Usage:
		if decl.Kind == ast.UsageRequirement {
			return nil
		}
	}
	return notOfKind(ErrNotARequirement, sym, "requirement")
}

// EvaluateConstraintOn evaluates a constraint against a concrete instance: a
// feature the constraint names resolves to that instance's feature value, so the same
// constraint can pass for one instance and fail for another. An instance that
// does not carry the constraint itself is searched for the nested object that
// does; a nil instance leaves the subject to EvaluateConstraint's rule.
func (ctx *Context) EvaluateConstraintOn(sym *symbols.Symbol, scope *symbols.Scope, self *Instance) (bool, error) {
	result, err := ctx.CheckConstraintOn(sym, scope, self)
	return result.Holds, err
}

// CheckConstraintOn evaluates a constraint as EvaluateConstraintOn does and also
// reports the object it turned out to be about, which a caller labelling the
// verdict needs: it is not always the instance supplied.
func (ctx *Context) CheckConstraintOn(sym *symbols.Symbol, scope *symbols.Scope, self *Instance) (CheckResult, error) {
	return ctx.CheckConstraintWith(sym, scope, self, CheckArgs{})
}

// CheckConstraintWith is CheckConstraintOn with arguments bound to the
// constraint's `in` parameters for this check, as a calc's are for an invocation.
func (ctx *Context) CheckConstraintWith(sym *symbols.Symbol, scope *symbols.Scope, self *Instance, args CheckArgs) (CheckResult, error) {
	defer ctx.beginRun()()

	if err := RequireConstraint(sym); err != nil {
		return CheckResult{Subject: self}, err
	}
	return ctx.checkOnWith(sym, "constraint", sym.Name, sym, self, args, func(subject carrier) (CheckResult, error) {
		return ctx.checkConstraintOn(sym, scope, subject, args)
	})
}

// checkConstraintOn is CheckConstraintWith evaluated on the object it resolved to.
func (ctx *Context) checkConstraintOn(sym *symbols.Symbol, scope *symbols.Scope, subject carrier, args CheckArgs) (CheckResult, error) {
	members := ctx.chainMembers(sym, scope)
	bindings := make(map[string]Value)
	if err := ctx.bindCheckArgs(sym, "constraint", sym.Name, members, args, bindings); err != nil {
		return ctx.checkResultOf(false, subject), err
	}
	// Evaluate every condition the constraint states, inherited ones included.
	conds := ctx.conditionsOf(sym, members)
	verdict, err := ctx.judgeVerdict(conditionCheck{
		sym:  sym,
		kind: "constraint",
		what: "assertion",
		self: subject.instance,
		// The check is the constraint's evaluation, which a predicate declared in its body reads.
		bindings: ownedFrame(ctx.predicateShapeOf(sym), bindings),
		negated:  NegatedDecl(sym),
	}, conds)
	return ctx.checkResultOf(verdict.holds, subject), err
}

// CheckResult is the outcome of one check: whether it holds, the object its
// conditions were evaluated against — nil when they were evaluated against the
// declaration because no object carries the checked element — and, for a nested
// subject, the object the search started from plus the features walked from it,
// one name a segment — ending in the declaration the object materializes, as an
// ambiguity names it — which are how a caller names an object holding no name of
// its own.
type CheckResult struct {
	Holds       bool
	Subject     *Instance
	SubjectRoot *Instance
	SubjectPath []string

	// Vacuous says why a holding requirement check judged no required condition:
	// it states none, or an assumption did not hold. Empty for a verdict about conditions.
	Vacuous string
}

// checkResultOf reports a verdict about the object a check resolved to.
func (ctx *Context) checkResultOf(holds bool, subject carrier) CheckResult {
	return CheckResult{
		Holds:       holds,
		Subject:     subject.instance,
		SubjectRoot: subject.root,
		SubjectPath: subject.segments,
	}
}

// memberBindings evaluates the values members bind by name — a subject or actor
// supplied by an expression (`actor operator = limit;`) — so a condition naming
// one reads it. kind and element name the checked element in messages. A non-nil
// subject is the object supplied from outside (the `by` of a satisfaction
// assertion): it binds every subject the members declare, whose own binding is
// then neither evaluated nor used. Values are held to their member's effective
// declaration (holdBound) in one transaction, so a refused binding leaves nothing
// behind. enclosing are the values bound around the element (a case run's, for its
// objective), which the binding expressions read.
func (ctx *Context) memberBindings(sym *symbols.Symbol, kind, element string, members []scopedMember, self, subject *Instance, enclosing frame) (map[string]Value, error) {
	return ctx.memberBindingsBy(sym, kind, element, members, self, subject, enclosing, satisfier{})
}

// memberBindingsBy is memberBindings for a satisfaction whose `by` denotes the data values by names.
func (ctx *Context) memberBindingsBy(sym *symbols.Symbol, kind, element string, members []scopedMember, self, subject *Instance, enclosing frame, by satisfier) (map[string]Value, error) {
	features := ctx.conditionFeatures(sym)
	// The bindings are evaluated as one, so a calc usage two of them read answers
	// from one evaluation, and the next check reads it again.
	activation, endStep := ctx.beginStep()
	defer endStep()
	binder := &memberBinder{
		ctx:        ctx,
		sym:        sym,
		kind:       kind,
		element:    element,
		self:       self,
		subject:    subject,
		by:         by,
		enclosing:  enclosing,
		bindings:   make(map[string]Value),
		features:   features,
		activation: activation,
		superseded: ctx.redefinedAmong(sym, members),
	}
	commit, rollback := ctx.beginJournal()
	if err := binder.bindAll(members); err != nil {
		rollback()
		return nil, err
	}
	commit()
	return binder.bindings, nil
}

// memberBinder evaluates the bindings of one element's members (see memberBindings).
type memberBinder struct {
	ctx           *Context
	sym           *symbols.Symbol
	kind, element string
	self, subject *Instance
	// by is the held feature a satisfy usage's `by` operand is read from, when one is named.
	by         satisfier
	enclosing  frame
	bindings   map[string]Value
	features   map[string]scopedExpr
	activation int64
	// superseded are the members another member redefines, whose declaration holds no value.
	superseded map[*symbols.Symbol]bool
	// suppliedBy records that a satisfy usage's `by` operand bound the subjects.
	suppliedBy bool
}

func (b *memberBinder) evalIn(memberScope *symbols.Scope) *EvalContext {
	ec := NewEvalContextIn(b.ctx, memberScope, b.self)
	ec.activation = b.activation
	ec.features = b.features
	if b.enclosing.vars != nil {
		ec.pushFrame(b.enclosing)
	}
	ec.Push(b.bindings)
	ec.beginCheck()
	return ec
}

// hold holds value to member's effective declaration and binds it under names.
func (b *memberBinder) hold(member scopedMember, what string, names []string, value Value) error {
	if memberSym := memberSymbol(member.scope, member.node); memberSym != nil && !b.superseded[memberSym] {
		if err := b.ctx.holdBound(b.sym, member, fmt.Sprintf("%s %s: %s", b.kind, b.element, what), value); err != nil {
			return err
		}
	}
	for _, name := range names {
		b.bindings[name] = value
	}
	return nil
}

func (b *memberBinder) bindAll(members []scopedMember) error {
	if err := b.bindSatisfiedBy(); err != nil {
		return err
	}
	for _, member := range members {
		if err := b.bind(member); err != nil {
			return err
		}
	}
	return nil
}

// bindSatisfiedBy reads a satisfy usage's `by` as its subject's binding (SysML v2 §7.21.4),
// like a body's `subject = x;`, unless an object is supplied from outside.
func (b *memberBinder) bindSatisfiedBy() error {
	by := satisfiedBy(b.sym)
	if by == nil || b.subject != nil {
		return nil
	}
	value, err := b.satisfiedByValue(by)
	if err != nil {
		return fmt.Errorf("%s %s: subject binding evaluation failed: %w", b.kind, b.element, err)
	}
	for _, name := range b.ctx.subjectParameterNames(b.sym) {
		b.bindings[name] = value
	}
	b.suppliedBy = true
	return nil
}

// satisfiedByValue is what a `by` operand denotes: the values the named holder's
// feature holds, else the operand evaluated in the satisfy usage's scope.
func (b *memberBinder) satisfiedByValue(by ast.Node) (Value, error) {
	if b.by.holder == nil {
		return b.evalIn(b.sym.OwnerScope).Eval(by)
	}
	fv, err := b.by.holder.GetFeatureValue(b.ctx, b.by.feature)
	if err != nil {
		return Value{}, err
	}
	return fv.HeldValue(), nil
}

// boundMember reads a member that may bind a value: what it is called in messages, the names
// it binds, its binding expression and whether it is a subject. ok is false for any other node.
func (b *memberBinder) boundMember(member scopedMember) (what string, names []string, expr ast.Node, isSubject, ok bool) {
	switch rm := member.node.(type) {
	case *ast.SubjectMember:
		return "subject", b.ctx.memberNames(b.sym, member, rm.Ident.Name, rm.Ident.ShortName), rm.BindingExpr, true, true
	case *ast.Usage:
		switch rm.Kind {
		case ast.UsageSubject:
			return "subject", b.ctx.memberNames(b.sym, member, effectiveName(rm), rm.Ident.ShortName), rm.Value, true, true
		case ast.UsageActor:
			return "actor", b.ctx.memberNames(b.sym, member, effectiveName(rm), rm.Ident.ShortName), rm.Value, false, true
		}
		return "", nil, nil, false, true
	}
	return "", nil, nil, false, false
}

func (b *memberBinder) bind(member scopedMember) error {
	what, names, expr, isSubject, ok := b.boundMember(member)
	if !ok {
		return nil
	}
	if isSubject && b.subject != nil {
		return b.hold(member, what, names, Value{Kind: ValInstance, Instance: b.subject.ID})
	}
	// A redeclaration valuing nothing reads the value the feature it redefines binds,
	// under its own names too; so does the subject the `by` operand supersedes (§7.21.4).
	superseded := false
	if isSubject && b.suppliedBy {
		_, superseded = boundUnder(b.bindings, names)
	}
	if expr == nil || superseded {
		if value, ok := boundUnder(b.bindings, names); ok {
			return b.hold(member, what+" binding", names, value)
		}
		return nil
	}
	value, unbound, err := b.evaluate(member, expr, isSubject)
	if err != nil {
		return fmt.Errorf("%s %s: %s binding evaluation failed: %w", b.kind, b.element, what, err)
	}
	if unbound {
		return nil
	}
	return b.hold(member, what+" binding", names, value)
}

// evaluate is the value of member's binding expression; unbound reports a subject left without one.
func (b *memberBinder) evaluate(member scopedMember, expr ast.Node, isSubject bool) (value Value, unbound bool, err error) {
	bound := false
	if isSubject {
		value, bound, err = b.ctx.qualifiedMemberOf(b.self, member.scope, expr)
		// A subject defaulted to a member holding nothing determined stays unbound;
		// a value written with `=` is held, and refused when it is empty.
		if bound && err == nil && valueIsDefault(member.node) && (value.Kind == ValUndetermined || certainlyEmpty(value)) {
			return Value{}, true, nil
		}
	}
	if !bound && err == nil {
		value, err = b.evalIn(member.scope).Eval(expr)
	}
	return value, false, err
}

// redefinedAmong is the set of members of owner another of members redefines: their
// declarations are superseded by the redefining member's, which holds the value.
func (ctx *Context) redefinedAmong(owner *symbols.Symbol, members []scopedMember) map[*symbols.Symbol]bool {
	superseded := make(map[*symbols.Symbol]bool)
	for _, member := range members {
		memberSym := memberSymbol(member.scope, member.node)
		if memberSym == nil {
			continue
		}
		for _, redefined := range ctx.redefinedFeatures(memberSym, owner) {
			superseded[redefined] = true
		}
	}
	return superseded
}

// holdBound holds val as the value of a bound member of owner: itself and the features it
// redefines, checked against their declaration folded together (see holdAs).
func (ctx *Context) holdBound(owner *symbols.Symbol, member scopedMember, what string, val Value) error {
	memberSym := memberSymbol(member.scope, member.node)
	if memberSym == nil {
		return nil
	}
	features := append([]*symbols.Symbol{memberSym}, ctx.redefinedFeatures(memberSym, owner)...)
	return ctx.holdAs(member.scope, what, ctx.boundMemberDecl(owner, features), val, features...)
}

// holdAs checks val against decl's multiplicity and type, then classifies its objects by each of
// features as one transaction, as a declared feature value is held (KerML §7.3.4.1); what names the binding.
func (ctx *Context) holdAs(scope *symbols.Scope, what string, decl calcMemberDecl, val Value, features ...*symbols.Symbol) error {
	if err := decl.admits(ctx, scope, what, val); err != nil {
		return err
	}
	commit, rollback := ctx.beginJournal()
	for _, feature := range features {
		if err := ctx.classifyHeld(feature, val); err != nil {
			rollback()
			return fmt.Errorf("%s: %w", what, err)
		}
	}
	commit()
	return nil
}

// memberNames are the names a condition may read a bound member of owner by: its
// own and those of every feature it redefines, one feature with it (KerML §7.3.4.5).
func (ctx *Context) memberNames(owner *symbols.Symbol, member scopedMember, name, shortName string) []string {
	names := bindingNames(name, shortName)
	memberSym := memberSymbol(member.scope, member.node)
	if memberSym == nil {
		return names
	}
	seen := make(map[string]bool, len(names))
	for _, n := range names {
		seen[n] = true
	}
	for _, redefined := range ctx.redefinedFeatures(memberSym, owner) {
		for _, n := range bindingNames(redefined.Name, redefined.ShortName) {
			if !seen[n] {
				seen[n] = true
				names = append(names, n)
			}
		}
	}
	return names
}

// subjectParameterNames are the names a condition of sym reads its subject parameter
// by: the subject's own and those of the subjects it redefines.
func (ctx *Context) subjectParameterNames(sym *symbols.Symbol) []string {
	subject := ctx.model.semantics.SubjectParameterOf(sym)
	if subject == nil {
		return nil
	}
	// An unnamed subject (a satisfy's `by` subject) is read by the names it takes
	// from the subject it redefines (KerML 8.3.3.3 effectiveName).
	names := bindingNames(ctx.model.semantics.EffectiveNameOf(subject), ctx.model.semantics.EffectiveShortNameOf(subject))
	for _, redefined := range ctx.redefinedFeatures(subject, sym) {
		for _, n := range bindingNames(redefined.Name, redefined.ShortName) {
			if !slices.Contains(names, n) {
				names = append(names, n)
			}
		}
	}
	return names
}

// valueIsDefault reports whether a member's value expression is written as `default`.
func valueIsDefault(node ast.Node) bool {
	switch m := node.(type) {
	case *ast.SubjectMember:
		return m.ValueIsDefault
	case *ast.Usage:
		return m.ValueIsDefault
	}
	return false
}

// boundUnder returns the value bindings hold under any of names.
func boundUnder(bindings map[string]Value, names []string) (Value, bool) {
	for _, name := range names {
		if value, ok := bindings[name]; ok {
			return value, true
		}
	}
	return Value{}, false
}

// bindingNames are the names a condition may read a bound member by: its name
// and its short name, whichever it declares.
func bindingNames(name, shortName string) []string {
	var names []string
	if name != "" {
		names = append(names, name)
	}
	if shortName != "" && shortName != name {
		names = append(names, shortName)
	}
	return names
}

// effectiveName is the name a usage answers to, which for a member written as a
// reference is its reference's rather than a declared one (ast.EffectiveName).
func effectiveName(u *ast.Usage) string {
	name, _ := ast.EffectiveName(u)
	return name
}

// NegatedDecl reports whether sym's declaration asserts that its conditions do
// not hold (`assert not constraint { … }`, `assert not satisfy … by …`).
func NegatedDecl(sym *symbols.Symbol) bool {
	usage, ok := sym.Decl.(*ast.Usage)
	return ok && usage.IsNegated
}

// scopedMember is a declaration member with the scope it was written in, since
// an inherited member's names resolve where its supertype was declared.
type scopedMember struct {
	node  ast.Node
	scope *symbols.Scope
}

// chainMembers returns the members of the types sym takes members from (its
// supertypes and the feature it references), most general first, then sym's own.
// The library's frame states no model conditions and contributes none; a domain
// library's supertype contributes as a model's does.
func (ctx *Context) chainMembers(sym *symbols.Symbol, scope *symbols.Scope) []scopedMember {
	var out []scopedMember
	supers := ctx.model.semantics.MemberSources(sym)
	for i := len(supers) - 1; i >= 0; i-- {
		link := supers[i]
		if link == nil || ctx.frameDeclared(link) {
			continue
		}
		for _, node := range lower.UnwrappedDeclMembers(link.Decl) {
			out = append(out, scopedMember{node: node, scope: bodyScope(link, link.OwnerScope)})
		}
	}
	for _, node := range lower.UnwrappedDeclMembers(sym.Decl) {
		out = append(out, scopedMember{node: node, scope: bodyScope(sym, scope)})
	}
	return out
}

// bodyScope is the scope a member of sym's body was written in: sym's own body,
// where its sibling declarations answer a name before the enclosing namespace
// does (KerML 8.2.3.5.4). fallback covers a declaration that owns no scope.
func bodyScope(sym *symbols.Symbol, fallback *symbols.Scope) *symbols.Scope {
	if sym != nil && sym.Scope != nil {
		return sym.Scope
	}
	return fallback
}

// EvaluateRequirement evaluates a requirement definition/usage naming no object,
// choosing its subject as EvaluateConstraint does.
// Returns (satisfied, error). Validates subject/actor types and evaluates assume/require expressions:
// the requirement holds when its assumptions imply its required conditions (RequirementConstraintCheck::result).
func (ctx *Context) EvaluateRequirement(sym *symbols.Symbol, scope *symbols.Scope) (bool, error) {
	return ctx.EvaluateRequirementOn(sym, scope, nil)
}

// EvaluateRequirementOn evaluates a requirement against a concrete instance,
// binding the features it names to that instance's feature values. The subject is chosen
// as EvaluateConstraintOn chooses it, and the subject/actor bindings are
// evaluated against that same object.
func (ctx *Context) EvaluateRequirementOn(sym *symbols.Symbol, scope *symbols.Scope, self *Instance) (bool, error) {
	result, err := ctx.CheckRequirementOn(sym, scope, self)
	return result.Holds, err
}

// CheckRequirementOn evaluates a requirement as EvaluateRequirementOn does and
// also reports the object it turned out to be about.
func (ctx *Context) CheckRequirementOn(sym *symbols.Symbol, scope *symbols.Scope, self *Instance) (CheckResult, error) {
	return ctx.CheckRequirementWith(sym, scope, self, CheckArgs{})
}

// CheckRequirementWith is CheckRequirementOn with arguments bound to the
// requirement's `in` parameters for this check, as a calc's are for an invocation.
func (ctx *Context) CheckRequirementWith(sym *symbols.Symbol, scope *symbols.Scope, self *Instance, args CheckArgs) (CheckResult, error) {
	defer ctx.beginRun()()

	if err := RequireRequirement(sym); err != nil {
		return CheckResult{Subject: self}, err
	}
	return ctx.checkOnWith(sym, "requirement", sym.Name, sym, self, args, func(subject carrier) (CheckResult, error) {
		return ctx.checkRequirementOn(sym, scope, subject, args)
	})
}

// checkRequirementOn is CheckRequirementWith evaluated on the object it resolved to.
func (ctx *Context) checkRequirementOn(sym *symbols.Symbol, scope *symbols.Scope, subject carrier, args CheckArgs) (CheckResult, error) {
	// Requirement-local bindings are shared by every member, whichever scope it
	// was declared in.
	members := ctx.chainMembers(sym, scope)

	// First pass: process subject/actor bindings, then the arguments.
	// An object supplied for a requirement no type declares is its subject:
	// the declaration has no carrier of its own to read one from.
	var supplied *Instance
	if declaringType(sym) == nil {
		supplied = subject.instance
	}
	reqBindings, err := ctx.memberBindings(sym, "requirement", sym.Name, members, subject.instance, supplied, frame{})
	if err != nil {
		return ctx.checkResultOf(false, subject), err
	}
	if err := ctx.bindCheckArgs(sym, "requirement", sym.Name, members, args, reqBindings); err != nil {
		return ctx.checkResultOf(false, subject), err
	}

	// Second pass: evaluate the assumed and required conditions.
	conds := ctx.conditionsOf(sym, members)
	check := conditionCheck{
		sym:      sym,
		kind:     "requirement",
		what:     "require condition",
		self:     ctx.conditionSelf(sym, subject.instance),
		bindings: mapFrame(reqBindings),
		negated:  NegatedDecl(sym),
	}
	verdict, err := ctx.judgeVerdict(check, conds)
	if err != nil {
		err = unboundSubjectError(err, "requirement", sym.Name, ctx.unboundSubjectNames(sym, members, subject.instance))
	}
	result := ctx.checkResultOf(verdict.holds, subject)
	result.Vacuous = verdict.vacuous
	return result, err
}

// unboundSubjectNames are the subjects the members declare that nothing supplies
// a value for: no binding expression, no object supplied from outside.
func (ctx *Context) unboundSubjectNames(sym *symbols.Symbol, members []scopedMember, subject *Instance) map[string]bool {
	if subject != nil {
		return nil
	}
	names := make(map[string]bool)
	for _, member := range members {
		switch rm := member.node.(type) {
		case *ast.SubjectMember:
			if rm.BindingExpr == nil {
				for _, name := range ctx.memberNames(sym, member, rm.Ident.Name, rm.Ident.ShortName) {
					names[name] = true
				}
			}
		case *ast.Usage:
			if rm.Kind == ast.UsageSubject {
				for _, name := range ctx.memberNames(sym, member, effectiveName(rm), rm.Ident.ShortName) {
					names[name] = true
				}
			}
		}
	}
	return names
}

// unboundSubjectError reports a condition that read an unbound subject as such,
// rather than as a feature that happens to carry no value.
func unboundSubjectError(err error, kind, element string, unbound map[string]bool) error {
	var noValue *NoValueError
	if !errors.As(err, &noValue) || !unbound[noValue.Feature] {
		return err
	}
	return &subjectUnboundError{Kind: kind, Element: element, Subject: noValue.Feature}
}

// ExecuteAction executes an action definition/usage to completion.
// Returns the values the action's features hold when it completed.
func (ctx *Context) ExecuteAction(action *symbols.Symbol) (map[string]Value, error) {
	return ctx.ExecuteActionWithInputs(action, nil)
}

// ExecuteActionWithInputs executes an action, seeding its feature space with the
// provided input parameter bindings (keyed by parameter name). Inputs override
// action attribute defaults of the same name. Returns the final feature values.
func (ctx *Context) ExecuteActionWithInputs(action *symbols.Symbol, inputs map[string]Value) (map[string]Value, error) {
	return ctx.ExecuteActionPerformedBy(action, nil, inputs)
}

// ExecuteActionPerformedBy executes an action performed by self, whose
// connections route what the action sends and whose variant selections decide
// which of them are realized. A nil self performs the action outside any object.
func (ctx *Context) ExecuteActionPerformedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value) (map[string]Value, error) {
	exec, err := ctx.performAction(action, self, inputs)
	if err != nil {
		return nil, err
	}
	// Return the values the action's features hold once it completed
	return exec.ResultsWithError()
}

// ActionOutcomePerformedBy runs an action as ExecuteActionPerformedBy does and reports
// the outcome an exploration compares: its features and, under `this.`, the performer's attributes.
func (ctx *Context) ActionOutcomePerformedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value) (Outcome, error) {
	exec, err := ctx.performAction(action, self, inputs)
	if err != nil {
		return Outcome{}, err
	}
	return (&Invocation{Actions: []*ActionExecutor{exec}}).Outcome(), nil
}

// ExecuteActionReportingPerformer runs an action as ExecuteActionPerformedBy does and
// also reports its performer's attributes, keyed as ActionOutcomePerformedBy keys them.
func (ctx *Context) ExecuteActionReportingPerformer(action *symbols.Symbol, self *Instance, inputs map[string]Value) (outputs, performer map[string]Value, err error) {
	exec, err := ctx.performAction(action, self, inputs)
	if err != nil {
		return nil, nil, err
	}
	outputs, err = exec.ResultsWithError()
	if err != nil {
		return nil, nil, err
	}
	return outputs, (&Invocation{Actions: []*ActionExecutor{exec}}).PerformerAttributes(), nil
}

// ExecuteActionWithEvents runs an action as ExecuteActionReportingPerformer does,
// posting each of events to the run in turn once every token of it waits, as the
// REPL's %send does, and running on; without events it is that call.
func (ctx *Context) ExecuteActionWithEvents(action *symbols.Symbol, self *Instance, inputs map[string]Value, events []Message) (outputs, performer map[string]Value, err error) {
	if len(events) == 0 {
		return ctx.ExecuteActionReportingPerformer(action, self, inputs)
	}
	exec, reused, err := ctx.StartActionPerformedBy(action, self, inputs)
	if err != nil {
		return nil, nil, err
	}
	// A performance started for this call is let go of when it fails; a reused one stays its owner's.
	release := exec.Release
	if reused {
		release = func() {
			// A reused performance stays its owner's to release.
		}
	}
	top := ctx.runDepth == 0
	defer ctx.beginRun()()
	if err := ctx.DeliverEvents(exec, events); err != nil {
		release()
		return nil, nil, err
	}
	if err := ctx.runPerformed(exec, top); err != nil {
		if !paused(err) {
			release()
		}
		return nil, nil, err
	}
	outputs, err = exec.ResultsWithError()
	if err != nil {
		release()
		return nil, nil, err
	}
	return outputs, (&Invocation{Actions: []*ActionExecutor{exec}}).PerformerAttributes(), nil
}

// DeliverEvents posts each of events to exec's run in turn: the run goes until it
// completes or every token waits, the event is posted, and an accept node waiting
// for it takes it on the next step. One no waiting accept takes is an error, as
// is one the run completed before.
func (ctx *Context) DeliverEvents(exec *ActionExecutor, events []Message) error {
	for _, msg := range events {
		if err := exec.RunToQuiescence(); err != nil {
			return fmt.Errorf("execute action: %w", err)
		}
		if exec.State().Ended() {
			return fmt.Errorf("execute action: event %s was posted after the action completed", msg.SignalType)
		}
		ctx.PostMessage(msg)
		if !exec.HasPendingSignal() {
			return fmt.Errorf("execute action: no accept of the action waits for event %s: %s", msg.SignalType, exec.describeWaits(nil))
		}
	}
	return nil
}

// ErrNotCompleted is the typed error an action run for a duration that has not
// completed by its end fails with; the message names where it stopped.
var ErrNotCompleted = errors.New("action did not complete")

// ActionOutcomeAdvancedBy runs action as ActionOutcomePerformedBy does, but for duration of
// simulated time, as `sysml -action X -advance T` does; one still running then is ErrNotCompleted.
func (ctx *Context) ActionOutcomeAdvancedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value, duration float64) (Outcome, error) {
	exec, release, err := ctx.startActionAdvancedBy(action, self, inputs, nil, duration)
	if err != nil {
		return Outcome{}, err
	}
	defer release()
	if _, err := exec.ResultsWithError(); err != nil {
		return Outcome{}, err
	}
	return (&Invocation{Actions: []*ActionExecutor{exec}}).Outcome(), nil
}

// ExecuteActionAdvancedBy runs action as ExecuteActionWithEvents does, but for
// duration of simulated time as ActionOutcomeAdvancedBy does.
func (ctx *Context) ExecuteActionAdvancedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value, events []Message, duration float64) (outputs, performer map[string]Value, err error) {
	exec, release, err := ctx.startActionAdvancedBy(action, self, inputs, events, duration)
	if err != nil {
		return nil, nil, err
	}
	defer release()
	outputs, err = exec.ResultsWithError()
	if err != nil {
		return nil, nil, err
	}
	return outputs, (&Invocation{Actions: []*ActionExecutor{exec}}).PerformerAttributes(), nil
}

// startActionAdvancedBy starts the performance a run to completion would run, posts events as it
// waits and moves the clock by duration; release lets go of one started for the call, not of a reused one.
func (ctx *Context) startActionAdvancedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value, events []Message, duration float64) (*ActionExecutor, func(), error) {
	exec, reused, err := ctx.StartActionPerformedBy(action, self, inputs)
	if err != nil {
		return nil, nil, err
	}
	release := exec.Release
	if reused {
		release = func() {
			// A reused execution is released by whoever first started it.
		}
	}
	if err := ctx.DeliverEvents(exec, events); err != nil {
		release()
		return nil, nil, err
	}
	if _, err := ctx.Advance(duration); err != nil {
		release()
		return nil, nil, err
	}
	if !exec.State().Ended() {
		err := fmt.Errorf("%w: action %s stopped at %s at simulation time %s without completing",
			ErrNotCompleted, ctx.QualifiedName(action), exec.State(), semantics.FormatReal(ctx.Clock().Now()))
		if next, ok := exec.NextWait(); ok {
			err = fmt.Errorf("%w; the clock must reach t=%s for it to go on", err, semantics.FormatReal(next))
		}
		release()
		return nil, nil, err
	}
	return exec, release, nil
}

// performAction runs action to completion, performed by self, and returns the
// executor that ran it, whose root performance holds what it produced. An object
// performing the action runs the performance it already runs rather than a second.
func (ctx *Context) performAction(action *symbols.Symbol, self *Instance, inputs map[string]Value) (*ActionExecutor, error) {
	exec, err := ctx.performanceOf(action, self, inputs)
	if err != nil {
		return nil, err
	}
	if exec == nil {
		return ctx.performActionFrom(action, action, self, inputs, (*ActionExecutor).initialize)
	}
	top := ctx.runDepth == 0
	defer ctx.beginRun()()
	if err := ctx.runPerformance(exec, top); err != nil {
		return nil, err
	}
	return exec, nil
}

// startActionStep starts an action performed as a step of an enclosing behavior:
// one stating a flow is initialized, one stating none takes its inputs, binds its
// computed outputs and ends at once, as an object performing such an action does.
func startActionStep(exec *ActionExecutor) error {
	if !exec.hasFlow() {
		return exec.completeWithoutFlow()
	}
	return exec.initialize()
}

// performActionFrom creates the executor for a performance of performed running
// action, seeds its inputs, starts it with start, and runs it to completion; the
// clock drives it no further, and an enclosing body does not drive its waits.
func (ctx *Context) performActionFrom(performed, action *symbols.Symbol, self *Instance, inputs map[string]Value, start func(*ActionExecutor) error) (*ActionExecutor, error) {
	top := ctx.runDepth == 0
	defer ctx.beginRun()()

	exec, err := ctx.beginPerformed(performed, action, self, nil, inputs, performanceStart{top: top, start: start})
	if err != nil {
		return nil, err
	}
	if err := ctx.runPerformed(exec, top); err != nil {
		return nil, err
	}
	return exec, nil
}

// performanceStart is how a performance begins: as a top-level run or a nested one, the listener
// installed first, and the step that starts it.
type performanceStart struct {
	top      bool
	listener *outputListener
	start    func(*ActionExecutor) error
}

// beginPerformed begins a performance of performed running action with start, on the
// clock until it is run; top marks a top-level run, and listener is installed first.
func (ctx *Context) beginPerformed(performed, action *symbols.Symbol, self, occurrence *Instance, inputs map[string]Value, begin performanceStart) (*ActionExecutor, error) {
	top, listener, start := begin.top, begin.listener, begin.start
	exec, err := newActionExecutorOf(ctx, performed, action, self, occurrence)
	if err != nil {
		err = fmt.Errorf("create action executor: %w", err)
		return nil, rootActionError(nil, err, top)
	}
	exec.beginsRun = top
	if listener != nil {
		exec.listen(listener.perf, listener.take)
	}
	if !top {
		exec.driven.caller = ctx.innermostRun()
	}

	// Bind inputs before initialization so they seed the initial token.
	if len(inputs) > 0 {
		exec.SetInputs(inputs)
	}

	if err := ctx.startAction(exec, start); err != nil {
		ctx.clock.detach(exec)
		return nil, rootActionError(exec, err, top)
	}
	return exec, nil
}

func rootActionError(exec *ActionExecutor, err error, top bool) error {
	if !top || exec != nil && exec.tool != nil {
		return err
	}
	return wrapSetupError(err)
}

// runPerformed runs a performance beginPerformed started to completion, after
// which the clock drives it no further; a body around it pauses where it waits.
func (ctx *Context) runPerformed(exec *ActionExecutor, top bool) error {
	if err := ctx.runPerformance(exec, top); err != nil {
		if !paused(err) {
			ctx.clock.detach(exec)
		}
		return err
	}
	ctx.clock.detach(exec)
	return nil
}

// runPerformance runs a started performance to completion, leaving it on the
// clock; a body around it pauses where it waits.
func (ctx *Context) runPerformance(exec *ActionExecutor, top bool) error {
	if !exec.state.Ended() {
		if err := exec.RunToCompletion(); err != nil {
			if paused(err) {
				return err
			}
			return fmt.Errorf("execute action: %w", err)
		}
	}
	if err := ctx.settledObjects(top); err != nil {
		return fmt.Errorf("execute action: %w", err)
	}
	if err := ctx.followedWhole(top); err != nil {
		return fmt.Errorf("execute action: %w", err)
	}
	return nil
}

// settledObjects runs, once a top-level run's own performance ended, the behaviors
// of the objects it left with work: one it started, or woke with a message it sent.
func (ctx *Context) settledObjects(top bool) error {
	if !top {
		return nil
	}
	return ctx.runAttachedBehaviors()
}

// followedWhole is the refusal of a top-level run that ended with witness moves
// left over; a nested run leaves what is left to the run enclosing it.
func (ctx *Context) followedWhole(top bool) error {
	if !top {
		return nil
	}
	return ctx.Unfollowed()
}

// startAction begins an executor however its action is performed: one a ToolExecution
// annotates, on the action as named or a type of it, is performed by its tool, which
// completes it; any other is begun by begin. Every way of starting an action passes through here.
func (ctx *Context) startAction(exec *ActionExecutor, begin func(*ActionExecutor) error) error {
	if exec.tool != nil {
		if err := exec.performByTool(exec.tool); err != nil {
			return fmt.Errorf("perform action by tool: %w", err)
		}
		return nil
	}
	if err := begin(exec); err != nil {
		return fmt.Errorf("initialize action: %w", err)
	}
	return nil
}

// ExecuteState executes a state machine, processing events until completion or suspension.
// Returns final state data from the state machine's execution.
// Execution stops when:
// - A final state is reached (StateCompleted)
// - Event queue is empty (StateSuspended)
// - Max event processing steps exceeded (error)
func (ctx *Context) ExecuteState(stateMachine *symbols.Symbol) (map[string]Value, error) {
	data, _, err := ctx.ExecuteStateWithEvents(stateMachine, nil)
	return data, err
}

// ExecuteStateWithEvents executes a state machine, first injecting the provided
// signal events (by signal-type name) into the event queue, then processing all
// events until completion or suspension. Returns the final state data and the
// ordered list of visited state names.
func (ctx *Context) ExecuteStateWithEvents(stateMachine *symbols.Symbol, events []string) (map[string]Value, []string, error) {
	return ctx.ExecuteStatePerformedBy(stateMachine, nil, events)
}

// ExecuteStatePerformedBy executes a state machine performed by self, whose
// connections route what the machine sends and whose variant selections decide
// which of them are realized. A nil self performs it outside any object.
func (ctx *Context) ExecuteStatePerformedBy(stateMachine *symbols.Symbol, self *Instance, events []string) (map[string]Value, []string, error) {
	exec, err := ctx.performState(stateMachine, self, events)
	if err != nil {
		return nil, nil, err
	}
	// Return state machine data and the real ordered visit trace
	data, err := exec.StateDataWithError()
	if err != nil {
		return nil, nil, err
	}
	return data, exec.getStateVisits(), nil
}

// StateOutcomeWithEvents runs a state machine as ExecuteStateWithEvents does and
// reports where it came to as the outcome an exploration compares.
func (ctx *Context) StateOutcomeWithEvents(stateMachine *symbols.Symbol, events []string) (Outcome, error) {
	return ctx.StateOutcomePerformedBy(stateMachine, nil, events)
}

// StateOutcomePerformedBy runs a state machine as ExecuteStatePerformedBy does and reports
// the outcome an exploration compares: its own and, under `this.`, the performer's attributes.
func (ctx *Context) StateOutcomePerformedBy(stateMachine *symbols.Symbol, self *Instance, events []string) (Outcome, error) {
	exec, err := ctx.performState(stateMachine, self, events)
	if err != nil {
		return Outcome{}, err
	}
	if _, err := exec.StateDataWithError(); err != nil {
		return Outcome{}, err
	}
	return (&Invocation{States: []*StateExecutor{exec}}).Outcome(), nil
}

// StateOutcomeAdvancedBy runs a state machine as StateOutcomePerformedBy does, but sends the
// events and then moves the clock by duration, as `sysml -state X -advance T` does.
func (ctx *Context) StateOutcomeAdvancedBy(stateMachine *symbols.Symbol, self *Instance, events []string, duration float64) (Outcome, error) {
	exec, reused, err := ctx.StartStatePerformedBy(stateMachine, self)
	if err != nil {
		return Outcome{}, err
	}
	if !reused {
		defer exec.Release()
	}
	for _, event := range events {
		exec.SendSignal(event, nil)
	}
	if _, err := ctx.Advance(duration); err != nil {
		return Outcome{}, err
	}
	if _, err := exec.StateDataWithError(); err != nil {
		return Outcome{}, err
	}
	return (&Invocation{States: []*StateExecutor{exec}}).Outcome(), nil
}

// errAmbiguousMachine is the typed error a machine named on an object exhibiting
// it under several usages wraps.
var errAmbiguousMachine = errors.New("ambiguous state machine")

// errAmbiguousAction is the typed error an action named on an object performing
// it under several usages wraps.
var errAmbiguousAction = errors.New("ambiguous action")

// errPerformedInputs is the typed error inputs given for an action the object
// performs already wrap: its performance took the arguments its declaration binds.
var errPerformedInputs = errors.New("inputs for a performed action")

// performanceOf is the performance self runs of action's declaration, to run in
// place of a second; nil when self performs none. The `in ref` parameters a
// usage binds by redefinition (`in ref :>> context = …`) are the declaration's
// own bindings, not arguments a call supplies, so they do not count against it:
// an input counts only where it is not a reference equal to the binding the
// running performance stored for it — self itself where none was stored.
func (ctx *Context) performanceOf(action *symbols.Symbol, self *Instance, inputs map[string]Value) (*ActionExecutor, error) {
	if self == nil {
		return nil, nil
	}
	switch performed := self.PerformedActionsOf(action); len(performed) {
	case 0:
		return nil, nil
	case 1:
		if err := ctx.refusePerformedInputs(action, performed[0], inputs); err != nil {
			return nil, err
		}
		return ctx.PerformedExecutor(performed[0])
	default:
		if member := sameBehaviorMember(performed); member != nil {
			return nil, fmt.Errorf("%w: the object performs %s %d times, under %s", errAmbiguousAction, SymbolText(action), len(performed), member.Name)
		}
		return nil, fmt.Errorf("%w: the object performs %s as %s", errAmbiguousAction, SymbolText(action), strings.Join(behaviorUsages(performed), " and "))
	}
}

// CheckPerformedInputs is refusePerformedInputs for a caller attaching to the
// performance itself: inputs equal to the bindings the performance stored, or its
// declaration states while it is held, pass; any other is refused.
func (ctx *Context) CheckPerformedInputs(action *symbols.Symbol, behavior *ObjectBehavior, inputs map[string]Value) error {
	return ctx.refusePerformedInputs(action, behavior, inputs)
}

// refusePerformedInputs refuses inputs for a performed action that are not the bindings
// its declaration states, whether the performance has started or is still held.
func (ctx *Context) refusePerformedInputs(action *symbols.Symbol, behavior *ObjectBehavior, inputs map[string]Value) error {
	conflicts := 0
	for name, value := range inputs {
		implicit := false
		for _, param := range ctx.actionParametersOf(action) {
			if param.Name != name || !param.IsReference {
				continue
			}
			implicit = value.Kind == ValInstance && value.Instance == behavior.Object.ID
			bound, held, err := ctx.performedBinding(behavior, name)
			if err != nil {
				return err
			}
			if held {
				// A reference binding is the one-element sequence a bare pin holds.
				implicit = ctx.valueEqual(soleElement(bound), soleElement(value))
			}
			break
		}
		if !implicit {
			conflicts++
		}
	}
	if conflicts > 0 {
		return fmt.Errorf("%w: the object performs %s already, with the arguments its declaration binds", errPerformedInputs, SymbolText(action))
	}
	return nil
}

// performedBinding is the value a performance binds parameter name to: the one its
// frame stores once started, else the one its declaration states while it is held.
func (ctx *Context) performedBinding(behavior *ObjectBehavior, name string) (Value, bool, error) {
	if behavior.Action != nil {
		root := behavior.Action.root
		bound, held := root.data[root.key(name)]
		return bound, held, nil
	}
	if behavior.deferred == nil {
		return Value{}, false, nil
	}
	return ctx.heldBinding(behavior, name)
}

// heldBinding evaluates the argument a held performance's declaration binds parameter
// name with, in the performer's scope, as a probe: nothing the evaluation materializes
// or starts outlives it, so the held performance is neither released nor rescheduled.
// Outside a run it has a run's own budget, as the start it precedes would.
func (ctx *Context) heldBinding(behavior *ObjectBehavior, name string) (Value, bool, error) {
	decl := *behavior.deferred
	scope := ctx.argumentScope(behavior.Object, decl)
	for _, arg := range decl.behavior.Arguments {
		if ctx.argumentParameter(scope, arg) != name {
			continue
		}
		defer ctx.beginRun()()
		defer ctx.beginProbe()()
		value, err := ctx.classifierBehaviorArgument(behavior.Object, decl, scope, arg)
		if err != nil {
			return Value{}, false, err
		}
		return value, true, nil
	}
	return Value{}, false, nil
}

// PerformedExecutor is the executor of an action the object performs; one a succession
// order holds back is started once the order admits it, as stateRunFor starts a held machine.
func (ctx *Context) PerformedExecutor(behavior *ObjectBehavior) (*ActionExecutor, error) {
	if behavior.deferred != nil {
		if err := ctx.checkHeldBehaviorStart(behavior); err != nil {
			return nil, err
		}
		if err := ctx.releaseDeferredBehavior(behavior); err != nil {
			return nil, err
		}
	}
	if behavior.Err != nil {
		return nil, behavior.Err
	}
	if behavior.Action == nil {
		return nil, fmt.Errorf("%s runs no action", behavior.Describe())
	}
	return behavior.Action, nil
}

// sameBehaviorMember is the usage every behavior is bound under when they
// share one: the performances of `perform action run[2]` are ambiguous as
// several of `run`, not as different usages.
func sameBehaviorMember(behaviors []*ObjectBehavior) *symbols.Symbol {
	member := behaviors[0].Member()
	if member == nil {
		return nil
	}
	for _, b := range behaviors[1:] {
		if b.Member() != member {
			return nil
		}
	}
	return member
}

// behaviorUsages names the usages the behaviors are bound under, unnamed ones left out.
func behaviorUsages(behaviors []*ObjectBehavior) []string {
	usages := make([]string, 0, len(behaviors))
	for _, b := range behaviors {
		if member := b.Member(); member != nil && member.Named() {
			usages = append(usages, member.Name)
		}
	}
	return usages
}

// exhibitedBy is the machine self exhibits under stateMachine's declaration, to
// run in place of a second performance of it; nil when self exhibits none.
func exhibitedBy(stateMachine *symbols.Symbol, self *Instance) (*ObjectBehavior, error) {
	if self == nil {
		return nil, nil
	}
	switch exhibited := self.ExhibitedStatesOf(stateMachine); len(exhibited) {
	case 0:
		return exhibitedAs(stateMachine, self), nil
	case 1:
		return exhibited[0], nil
	default:
		return nil, fmt.Errorf("%w: the object exhibits %s as %s", errAmbiguousMachine, SymbolText(stateMachine), strings.Join(behaviorUsages(exhibited), " and "))
	}
}

// exhibitedAs is the exhibited state whose performance self is the occurrence of,
// nil when self is none: `tug.fdir` names the machine tug performs (SysML v2
// §7.18.4, the exhibiting part is the exhibited state's performer), not a second performer.
func exhibitedAs(stateMachine *symbols.Symbol, self *Instance) *ObjectBehavior {
	owner := self.owner
	if owner == nil {
		return nil
	}
	fv, ok := owner.FeatureValues[self.ownerFeature]
	if !ok || fv.Feature == nil {
		return nil
	}
	for _, behavior := range owner.ExhibitedStatesOf(stateMachine) {
		if behavior.member != fv.Feature.Symbol {
			continue
		}
		if behavior.State == nil || behavior.State.occurrence == self {
			return behavior
		}
	}
	return nil
}

func (ctx *Context) checkStateSuccessionOrder(stateMachine *symbols.Symbol, self *Instance, behavior *ObjectBehavior) error {
	if self == nil || ctx.declarative {
		return nil
	}
	member := ctx.classifierBehaviorMemberForState(stateMachine, self)
	if behavior != nil && behavior.member != nil {
		member = behavior.member
	}
	if member == nil {
		return nil
	}
	return ctx.checkSuccessionOrderViolation(self, member)
}

func (ctx *Context) stateRunFor(stateMachine *symbols.Symbol, self *Instance, top bool) (*StateExecutor, bool, error) {
	behavior, err := exhibitedBy(stateMachine, self)
	if err != nil {
		return nil, false, err
	}
	if behavior != nil && behavior.Err != nil {
		return nil, true, behavior.Err
	}
	if behavior != nil && behavior.State != nil {
		return behavior.State, true, nil
	}
	if behavior != nil && behavior.deferred != nil {
		if err := ctx.checkStateSuccessionOrder(stateMachine, behavior.Object, behavior); err != nil {
			return nil, true, err
		}
		if err := ctx.releaseDeferredBehavior(behavior); err != nil {
			return behavior.State, true, err
		}
		return behavior.State, true, nil
	}
	if err := ctx.checkStateSuccessionOrder(stateMachine, self, behavior); err != nil {
		return nil, false, err
	}
	exec, err := ctx.startStateRun(stateMachine, self, top)
	return exec, false, err
}

// performState runs a state machine performed by self to completion or
// suspension, the events injected before it runs, and returns its executor. An
// object exhibiting the machine runs the one it exhibits rather than a second.
func (ctx *Context) performState(stateMachine *symbols.Symbol, self *Instance, events []string) (*StateExecutor, error) {
	top := ctx.runDepth == 0
	defer ctx.beginRun()()

	exec, reused, err := ctx.stateRunFor(stateMachine, self, top)
	if err != nil {
		if exec != nil && !reused {
			ctx.clock.detach(exec)
		}
		return nil, err
	}
	if !reused {
		defer ctx.clock.detach(exec)
	}

	// Inject external signal events. Each event name is treated as a signal type
	// with no arguments; matching accept-triggers consume it in order.
	for _, event := range events {
		exec.SendSignal(event, nil)
	}

	if err := exec.RunToCompletion(); err != nil {
		return nil, err
	}
	if err := ctx.followedWhole(top); err != nil {
		return nil, err
	}
	return exec, nil
}

func (ctx *Context) startStateRun(stateMachine *symbols.Symbol, self *Instance, top bool) (*StateExecutor, error) {
	exec, err := newStateExecutor(ctx, stateMachine, self)
	if err != nil {
		err = fmt.Errorf("create state executor: %w", err)
		if top {
			err = wrapSetupError(err)
		}
		return nil, err
	}
	if err := exec.checkStart(); err != nil {
		err = fmt.Errorf("initialize state machine: %w", err)
		if top {
			err = wrapSetupError(err)
		}
		return exec, err
	}
	if err := exec.initialize(); err != nil {
		return exec, fmt.Errorf("initialize state machine: %w", err)
	}
	// An exploration may observe the machine where its start left it, no unit of its work run.
	if ctx.scheduling().policy.kind == scheduleExplore {
		if err := assertedViolation(exec); err != nil {
			return exec, fmt.Errorf("initialize state machine: %w", err)
		}
	}
	return exec, nil
}

// CreateActionExecutor creates an action executor without starting execution.
// For REPL debugging - allows step-by-step execution control.
func (ctx *Context) CreateActionExecutor(action *symbols.Symbol) (*ActionExecutor, error) {
	return ctx.CreateActionExecutorFor(action, nil)
}

// CreateActionExecutorFor creates an action executor for an action performed by
// self, without starting execution. An action a ToolExecution annotates has no flow to
// step: its tool is invoked once and the executor returned completed with its outputs.
func (ctx *Context) CreateActionExecutorFor(action *symbols.Symbol, self *Instance) (*ActionExecutor, error) {
	return ctx.CreateActionExecutorWithInputs(action, self, nil)
}

// CreateActionExecutorWithInputs creates an action executor for an action
// performed by self with its inputs bound ahead of its defaults, without
// starting execution.
func (ctx *Context) CreateActionExecutorWithInputs(action *symbols.Symbol, self *Instance, inputs map[string]Value) (*ActionExecutor, error) {
	if member := ctx.classifierBehaviorMemberForAction(action, self); member != nil {
		if err := ctx.checkSuccessionOrderViolation(self, member); err != nil {
			return nil, rootActionError(nil, err, true)
		}
	}
	exec, err := newActionExecutor(ctx, action, self)
	if err != nil {
		return nil, rootActionError(nil, fmt.Errorf("create action executor: %w", err), true)
	}
	exec.beginsRun = true
	if len(inputs) > 0 {
		exec.SetInputs(inputs)
	}

	if err := ctx.startAction(exec, (*ActionExecutor).initialize); err != nil {
		exec.Release()
		return nil, rootActionError(exec, err, true)
	}

	return exec, nil
}

// StartActionPerformedBy is CreateActionExecutorWithInputs binding to the performance self
// already runs of the action as performanceOf does; reused marks it, not the caller's to release.
func (ctx *Context) StartActionPerformedBy(action *symbols.Symbol, self *Instance, inputs map[string]Value) (exec *ActionExecutor, reused bool, err error) {
	exec, err = ctx.performanceOf(action, self, inputs)
	if err != nil {
		return nil, false, err
	}
	if exec != nil {
		return exec, true, nil
	}
	exec, err = ctx.CreateActionExecutorWithInputs(action, self, inputs)
	return exec, false, err
}

// CreateStateExecutor creates a state executor without starting execution.
// For REPL debugging - allows step-by-step execution control.
func (ctx *Context) CreateStateExecutor(stateMachine *symbols.Symbol) (*StateExecutor, error) {
	return ctx.CreateStateExecutorFor(stateMachine, nil)
}

// CreateStateExecutorFor creates a state executor for a machine performed by
// self, without starting execution.
func (ctx *Context) CreateStateExecutorFor(stateMachine *symbols.Symbol, self *Instance) (*StateExecutor, error) {
	if self != nil {
		if err := ctx.checkPerformer(self); err != nil {
			return nil, err
		}
	}
	behavior, err := exhibitedBy(stateMachine, self)
	if err != nil {
		return nil, err
	}
	if err := ctx.checkStateSuccessionOrder(stateMachine, self, behavior); err != nil {
		return nil, err
	}
	exec, err := ctx.startStateRun(stateMachine, self, true)
	if err != nil {
		if exec != nil {
			exec.Release()
		}
		return nil, err
	}
	return exec, nil
}

// StartStatePerformedBy is CreateStateExecutorFor binding to the machine self already
// exhibits as stateRunFor does; reused marks it, not the caller's to release.
func (ctx *Context) StartStatePerformedBy(stateMachine *symbols.Symbol, self *Instance) (exec *StateExecutor, reused bool, err error) {
	if self != nil {
		if err := ctx.checkPerformer(self); err != nil {
			return nil, false, err
		}
	}
	exec, reused, err = ctx.stateRunFor(stateMachine, self, true)
	if err != nil {
		if exec != nil && !reused {
			exec.Release()
		}
		return nil, false, err
	}
	return exec, reused, nil
}
