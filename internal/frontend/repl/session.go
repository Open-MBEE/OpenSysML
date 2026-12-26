// Package repl implements an interactive SysML v2 read-eval-print loop as a
// thin frontend over model.Workspace (spec §13).
package repl

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/repl/replext"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/analysis"
	"github.com/Open-MBEE/OpenSysML/internal/exec/engines"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/nsmerge"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/project"
)

// docName is the workspace key of the transcript: the typed submissions, joined,
// with each loaded file masked out — a file is a workspace document of its own.
const docName = "<repl>"

// parseDocName is the document a snippet from origin is parsed and analyzed
// in: the file itself when it was loaded from one, else the transcript.
func parseDocName(origin string) string {
	if origin == "" {
		return docName
	}
	return origin
}

// snippet is one accepted submission source, the top-level names it declares,
// and the file it was loaded from, so a finding about it can be reported where
// its reader would look for it. The key is that file itself, identifying it
// across the ways one path can be written.
type snippet struct {
	src   string
	names []string
	kind  source.Kind
	// origin is the file this snippet was read from, empty for a submission
	// typed at the prompt, and key identifies that file across the ways its path
	// can be written.
	origin string
	key    string
	// of is the key of the file this snippet was read from along with others —
	// a notebook, each of whose cells is a snippet — so that re-reading the
	// file whole drops every snippet of it; empty for a source of its own file.
	of string
	// gen is the submission that appended this snippet, which is what scopes a
	// report to the files just loaded rather than the whole buffer.
	gen int
	// prefix is the bytes of earlier comment lines folded into src, which are
	// not part of what was submitted.
	prefix int
	// own locates, within src, the text a merge added to a namespace already in
	// the buffer. It is empty for a snippet that is wholly its submission's.
	own []source.Span
	// open marks a submission masked out of analysis; diags is its own parse report.
	open  bool
	diags []diag.Diagnostic
	// rejected marks a submission reported once and then dropped.
	rejected bool
	// onDemand marks a file the session loaded for a name a submission left
	// unresolved, which nobody asked for: %save leaves it out, since the file
	// is already beside what is saved.
	onDemand bool
}

// SourceConverter transforms a named source file before the REPL parses it, and names the
// grammar ("sysml" or "kerml") of what it converted; "" is a file it left as it was.
type SourceConverter func(name string, data []byte, warn func(string)) (text []byte, language string, err error)

// Session accumulates submissions: what is typed into the transcript document,
// and each loaded file into a document of its own.
type Session struct {
	// mu serializes commands; state guards the session for readers beside one
	// (Complete answers Tab while a line evaluates). Exported commands take both,
	// readers take state alone, and a plan on its own contexts releases state
	// while it runs (exploreVerdict). Lower-case helpers assume the caller holds both.
	mu    sync.Mutex
	state sync.Mutex
	// usageAnswered is whether the running command answered with its usage.
	usageAnswered bool
	// resultViews makes each document query write its answer as a QVTSView::QueryResult view.
	resultViews bool
	// resultViewNames holds the view names SetResultViews has written, nil when a command asks per query.
	resultViewNames map[string]bool
	// elementIDs is the reader the session's queries share (elementIDReader).
	elementIDs sessionElementIDs
	// properties is the property reader opened over the session documents (propertyReader).
	properties sessionProperties
	// renderedIDs caches the table renderings read element ids from.
	renderedIDs sessionRenderedIDs

	// interrupt is raised by Interrupt to stop the command under way; every
	// runtime context the session builds watches it. command holds the context
	// that command's plans run under, cancelled by Interrupt too, and raises
	// and lowers the flag with the command.
	interrupt *atomic.Bool
	command   commandContext

	ws              *model.Workspace
	sourceConverter SourceConverter
	snippets        []snippet
	// suppress, when set, names the diagnostics kept out of every report, and
	// suppressed counts how many the last report left out.
	suppress   func(file, code, message string) bool
	suppressed int
	version    int
	// libraryRoots are the directories installed projects are looked for
	// under, besides the well-known ones beneath a loaded file's project.
	libraryRoots []string
	// loadScan is what the library roots hold, for the load in progress: its
	// discoveries share one walk of each root. Nil between loads.
	loadScan *project.Scan
	// dependencies are the files loaded from the installed projects the loaded ones use.
	dependencies map[string]bool
	// workspaceRoot is the directory the root namespaces a typed submission
	// leaves unresolved are looked for under, empty to look nowhere; workspace
	// indexes its model files, built on first use.
	workspaceRoot string
	workspace     *project.WorkspaceIndex

	// Runtime execution context
	rtCtx *runtime.Context
	// exhibits indexes the documents' exhibited-state declarations for rtCtx;
	// a different context invalidates it (see exhibitEntries).
	exhibits *exhibitIndex
	// replaced is a context a debugging session still runs against, whose identity
	// sequence the context built next takes over.
	replaced   *runtime.Context
	idx        *symbols.Index               // index over the session documents, shared by lookup and runtime
	libSource  libs.Source                  // the library files idx holds, for their spans' text
	idxVersion int                          // session version idx holds, 0 when it holds none
	idxDocs    []string                     // the session documents idx holds, taken back when they go
	about      *semantics.AboutIndex        // the `about` annotations of idx, renewed with it and shared by every runtime model over it
	names      *nameTable                   // simple names of the documents, rebuilt when their scope trees change
	instances  map[string]*runtime.Instance // FQN -> instance for %instantiate tracking
	unnamed    []unnamedObject              // objects a later %instantiate of their name displaced, still addressed by id
	// given are the declarations -instantiate named, in order: a fresh-run engine
	// creates an object of each in every run, before the behaviors start.
	given []string

	// argMemo and nameMemo hold what command text parsed to, so a repeated
	// invocation is evaluated without being parsed again.
	argMemo  parseMemo[parsedArgs]
	nameMemo parseMemo[parsedName]

	// Active executor sessions for debugging
	actionExec *actionSession
	stateExec  *stateSession

	// Why the debugging sessions and the instances are gone, when a submission
	// ended them. A command that finds nothing active reports this rather than
	// leaving the user to guess.
	endedAction *endedSession
	endedState  *endedSession
	// lost records the objects the session no longer holds, and what took them.
	lost instanceLoss

	// materializeFailures are the feature values a command of this session reported it
	// could not materialize, which a non-interactive run exits on.
	materializeFailures []error

	// notedBlocker identifies the unresolved error the session has already
	// reported as blocking the deeper checks, so it is named once rather than on
	// every submission after it.
	notedBlocker blockerNote

	// trace records execution steps while tracing is on, nil otherwise.
	trace       *runtime.TraceRecorder
	traceSilent bool

	// budgets bounds every runtime context this session creates.
	budgets runtime.Budgets
	// unitSystem is the unit system those contexts report computed quantities in.
	unitSystem semantics.UnitSystem

	// repoURL is the base URL %repo set, empty until it does; repoState is the
	// branch the model was last loaded from or published to.
	repoURL   string
	repoState *replext.ProjectState

	// schedule is the policy runs started from here on resolve choice points under.
	schedule runtime.SchedulePolicy

	// modelSeed is the seed runs started from here on draw their modeled randomness from.
	modelSeed sessionSeed

	// draws is how runs started from here on resolve their RandomFunctions draws.
	draws runtime.DrawPolicy

	// clockStep is the step, in seconds, the clock of runs started from here on ticks by; 0 is continuous.
	clockStep float64

	// jobs is how many runs of one plan go concurrently.
	jobs int

	// engines answers every check, run, exploration, sweep and solve the session
	// makes, dispatching each to the engine that covers it.
	engines *analysis.Registry
	// engine is the selection every question is put to the engines under.
	engine analysis.Selection
	// checker is what the check engine is asked beside an action, and its bounds.
	checker checkSettings
	// progress prints what external engines report while a plan runs; nil prints none.
	progress *progressPrinter

	verbosity Verbosity
	// baseDir is the directory a command's relative paths are taken from, empty
	// for the working directory.
	baseDir string
	// fileGuard, when set, is asked before the session reads or writes a file
	// a command named, so a host can confine the session to a workspace.
	fileGuard func(path string, exempt []string) error
	// fileWriter, when set, writes the files the session saves, so a host can
	// decide where the bytes land; nil writes each path directly.
	fileWriter replext.FileWriter
	// witnessWriter, when set, writes check and SMT witness files so a host can
	// confine witness output to its workspace root.
	witnessWriter func(path, text string) error

	// renderWidth is the width a text rendering's table is written to fit, 0 for
	// as wide as its widest cell.
	renderWidth int

	// toolVersion is what a recorded run's provenance names as its tool.
	toolVersion string
	// now is the clock a recorded run's timestamp is taken from.
	now func() time.Time
	// recordMerge lets a record submission merge into a loaded file's package.
	recordMerge bool
	// recordDrops are the drop reports of the last submission, which a record
	// submission inspects for the loss it must not make.
	recordDrops []dropReport
}

// unnamedObject is an object a later %instantiate of its name displaced.
type unnamedObject struct {
	fqn string
	obj *runtime.Instance
}

// heldObjects counts the objects the session holds, named and displaced alike.
func (s *Session) heldObjects() int {
	return len(s.instances) + len(s.unnamed)
}

// actionSession holds an active action executor debugging session.
type actionSession struct {
	name string
	// fqn is the debugged action's qualified name. Superseding it, or a namespace
	// it lives in, rewrites the graph being run and ends the session.
	fqn string
	// selfFQN names the object performing the behavior, empty when it performs
	// outside any object. Losing that object ends the session with it.
	selfFQN  string
	symbol   *symbols.Symbol
	executor *runtime.ActionExecutor
	// attached marks the session as driving a performance the object performs
	// itself, which runs on after the session rather than being released with it.
	attached bool
	// rtCtx is the context the executor runs in. A submission rebuilds the
	// session's own, so results are read against the one that produced them.
	rtCtx *runtime.Context
}

// contextOf returns the context the executor's values belong to, nil for none.
func (a *actionSession) contextOf() *runtime.Context {
	if a == nil {
		return nil
	}
	return a.rtCtx
}

// fqnOf returns the debugged action's qualified name, or "" when no session runs.
func (a *actionSession) fqnOf() string {
	if a == nil {
		return ""
	}
	return a.fqn
}

// selfOf returns the name of the performing object, or "" for none.
func (a *actionSession) selfOf() string {
	if a == nil {
		return ""
	}
	return a.selfFQN
}

// release lets go of the session's run, ending any work a breakpoint left
// paused; a nil session has none.
func (a *actionSession) release() {
	if a != nil && !a.attached {
		a.executor.Release()
	}
}

// stateSession holds an active state machine executor debugging session.
type stateSession struct {
	name string
	// fqn is the debugged state machine's qualified name; see actionSession.fqn.
	fqn string
	// selfFQN names the performing object; see actionSession.selfFQN.
	selfFQN  string
	symbol   *symbols.Symbol
	executor *runtime.StateExecutor
	// machine names the exhibited machine the session is attached to, and
	// machineAt is its position among the object's exhibited machines, so a
	// restart rebinds to the same one when the object exhibits several.
	machine   string
	machineAt int
	// rtCtx is the context the executor runs in; see actionSession.rtCtx. Its
	// clock is the session's time.
	rtCtx *runtime.Context
}

// release lets go of a detached run the session started, so the clock drives it
// no further; a machine an object exhibits runs on, and a nil session has none.
func (s *stateSession) release() {
	if s != nil && s.machine == "" {
		s.executor.Release()
	}
}

// contextOf returns the context the executor's values belong to, nil for none.
func (s *stateSession) contextOf() *runtime.Context {
	if s == nil {
		return nil
	}
	return s.rtCtx
}

// fqnOf returns the debugged state machine's qualified name, or "" when no
// session runs.
func (s *stateSession) fqnOf() string {
	if s == nil {
		return ""
	}
	return s.fqn
}

// selfOf returns the name of the performing object, or "" for none.
func (s *stateSession) selfOf() string {
	if s == nil {
		return ""
	}
	return s.selfFQN
}

// NewSession returns a session over a fresh workspace.
func NewSession() *Session {
	return newSession(nil)
}

// NewSessionWithSourceConverter returns a fresh session that converts named
// source files before parsing them.
func NewSessionWithSourceConverter(converter SourceConverter) *Session {
	return newSession(converter)
}

func newSession(converter SourceConverter) *Session {
	s := &Session{
		ws:              model.NewWorkspace(),
		sourceConverter: converter,
		libraryRoots:    project.EnvLibraryRoots(),
		instances:       make(map[string]*runtime.Instance),
		budgets:         runtime.DefaultBudgets(),
		engines:         engines.Default(),
		verbosity:       VerbosityNormal,
		toolVersion:     "sysml dev",
		now:             time.Now,
		interrupt:       new(atomic.Bool),
	}
	s.command.flag = s.interrupt
	s.setJobs(analysis.DefaultJobs())
	return s
}

// SetToolVersion names the tool a recorded run's provenance reports.
func (s *Session) SetToolVersion(tool string) {
	s.toolVersion = tool
}

// Text is the session's buffer as it was submitted: what %save writes back.
func (s *Session) Text() string {
	defer s.reading()()
	return s.text()
}

// enter takes the session for one command; the function returned leaves it.
func (s *Session) enter() func() {
	s.command.request()
	s.mu.Lock()
	s.state.Lock()
	end := s.command.begin()
	return func() {
		end()
		s.state.Unlock()
		s.mu.Unlock()
	}
}

// reading takes the session's state to read it beside a running command; the
// function returned lets it go.
func (s *Session) reading() func() {
	s.state.Lock()
	return s.state.Unlock
}

// SetBudgets sets the bounds for runtime contexts created from here on, dropping
// the current one with its objects and the debuggers driving it, which the next
// command reports. It errors on a non-positive bound, which no run could make
// progress under.
func (s *Session) SetBudgets(budgets runtime.Budgets) error {
	if err := budgets.Validate(); err != nil {
		return err
	}
	defer s.enter()()
	s.budgets = budgets
	s.rtCtx, s.replaced = nil, nil
	if n := s.heldObjects(); n > 0 {
		s.lost = lossOnBudgets(n)
	}
	s.instances = make(map[string]*runtime.Instance)
	s.unnamed, s.given = nil, nil
	s.endDebugSessions(boundsChanged)
	return nil
}

// endDebugSessions ends both debuggers for a cause outside any submission,
// recording it for the next debugging command.
func (s *Session) endDebugSessions(cause string) {
	if s.actionExec != nil {
		s.endedAction = &endedSession{kind: "action", name: s.actionExec.name, outside: cause}
		s.actionExec.release()
		s.actionExec = nil
	}
	if s.stateExec != nil {
		s.endedState = &endedSession{kind: "state machine", name: s.stateExec.name, outside: cause}
		s.stateExec.release()
		s.stateExec = nil
	}
}

// Budgets returns the bounds this session gives its runtime contexts.
func (s *Session) Budgets() runtime.Budgets {
	defer s.reading()()
	return s.budgets
}

// Files returns the path of every file loaded into the session, in load order.
func (s *Session) Files() []string {
	defer s.enter()()
	var out []string
	for _, sn := range s.snippets {
		if sn.origin != "" {
			out = append(out, sn.origin)
		}
	}
	return out
}

// List returns a one-line summary per surviving snippet.
func (s *Session) List() []string {
	defer s.enter()()
	return s.list()
}

func (s *Session) list() []string {
	out := make([]string, 0, len(s.snippets))
	for _, sn := range s.snippets {
		// A file read whole that holds no text keeps a snippet, so re-reading it
		// is a refresh; there is nothing of it to list.
		if strings.TrimSpace(sn.src) == "" {
			continue
		}
		out = append(out, sn.src)
	}
	return out
}

// accept accepts src as a submission of its own, from origin when it came from a
// file.
func (s *Session) accept(origin, src string) {
	s.version++
	s.acceptFrom(origin, src)
}

// acceptFrom parses src to compute its declared names, drops any snippet from
// an earlier submission whose names intersect, and appends the new snippet under
// the current submission generation. It does NOT touch the workspace (Submit
// does). It returns the names src declares as written, whether or not the
// snippet recorded for it declares them.
//
// Only earlier submissions are replaced: redeclaring a name supersedes what was
// submitted before it, but two files of one load are both part of the model, so
// a name they share is a conflict for the analysis to report rather than a
// reason to drop one of them.
//
// A submission that declares names takes over the comment lines typed just
// before it. They document what follows, so folding them into the same snippet
// makes a later redeclaration replace the comments along with the declaration
// instead of leaving stale documentation above whatever is current.
//
// A loaded file supersedes only itself and what the prompt said about the same
// names, since several files of one model commonly open the same package.
func (s *Session) acceptFrom(origin, src string) (declared []string, drops []dropReport) {
	return s.acceptParsed(origin, fileKeyOf(origin), "", src, preparse(origin, src), source.KindUnknown)
}

// parsed is what a submission's text parses to, taken before it is accepted so
// the files of one load can be parsed at once.
type parsed struct {
	p      *parser.Parser
	root   *ast.RootNamespace
	closes bool
}

// preparse parses src as the submission from origin, and probes whether it
// closes its own text.
func preparse(origin, src string) parsed {
	return preparseWithKind(origin, src, source.KindUnknown)
}

func preparseWithKind(origin, src string, kind source.Kind) parsed {
	doc := parseDocName(origin)
	data := []byte(src)
	p := parser.New(sourceForKind(doc, data, kind))
	return parsed{p: p, root: p.ParseFile(), closes: closesItsOwnText(doc, src)}
}

func sourceForKind(name string, data []byte, kind source.Kind) *source.SourceFile {
	if kind == source.KindUnknown {
		return source.New(name, data)
	}
	return source.NewWithKind(name, data, kind)
}

// acceptParsed is acceptFrom over a parse already taken; key identifies origin
// across its spellings, and of is the key of the file origin was read from along
// with other sources, empty otherwise.
func (s *Session) acceptParsed(origin, key, of, src string, pre parsed, kind source.Kind) (declared []string, drops []dropReport) {
	p, root := pre.p, pre.root
	names := declaredNames(root)
	declared = names
	text := src
	// A submission that does not close its own text is masked out of the buffer
	// rather than left to absorb the submissions after it, and declares nothing:
	// what the parser recovered from it is not what was meant.
	if !pre.closes {
		if key != "" {
			// Re-reading the file supersedes what it declared before, which it no
			// longer does.
			kept := s.snippets[:0]
			for _, sn := range s.snippets {
				if sn.key == key {
					drops = append(drops, dropReport{gone: sn.names})
					continue
				}
				kept = append(kept, sn)
			}
			s.snippets = kept
		}
		s.snippets = append(s.snippets, snippet{
			src:    src,
			origin: origin,
			key:    key,
			of:     of,
			kind:   kind,
			gen:    s.version,
			open:   true,
			diags:  parser.AsDiagnostics(p.Diagnostics, p.Warnings),
		})
		return declared, drops
	}
	var (
		comments  string
		mergedOwn []source.Span
	)
	if origin != "" {
		set := nameSet(names)
		top := topLevelMembers(root)
		kept := s.snippets[:0]
		for _, sn := range s.snippets {
			switch {
			case sn.key == key:
				// Re-reading the same file is a refresh the load reports
				// itself, so only what it rewrote is recorded.
				drops = append(drops, dropReport{gone: sn.names})
			case sn.origin == "" && intersects(sn.names, set):
				// The file supersedes what was typed about the same names,
				// which is a loss to report like any other.
				drops = append(drops, replacedReport(sn, set, top))
			default:
				kept = append(kept, sn)
			}
		}
		s.snippets = append(kept, snippet{src: src, names: names, origin: origin, key: key, of: of, kind: kind, gen: s.version})
		return declared, append(drops, s.reopenedNamespaces(key, root)...)
	}
	if len(p.Diagnostics) > 0 {
		if ns, ok := nsmerge.SoleNamespace(src, root, nil); ok &&
			slices.ContainsFunc(s.snippets, func(sn snippet) bool {
				return sn.gen != s.version && slices.Contains(sn.names, ns.Name)
			}) {
			s.snippets = append(s.snippets, snippet{
				src: src, kind: kind, gen: s.version, open: true, rejected: true,
				diags: parser.AsDiagnostics(p.Diagnostics, p.Warnings),
			})
			return nil, nil
		}
	}
	if len(names) > 0 {
		set := nameSet(names)
		comments = s.takeLeadingComments()
		// Re-typing a namespace adds to the one already in the buffer. The
		// merged text stands for both — including any other declaration of the
		// snippet it absorbed, so the names it replaces are its own, not just
		// the submitted ones — and is appended like any other submission so a
		// report still scopes to the tail of the buffer.
		if merged, added, drop, ok, inPlace := s.mergeSubmission(src, root, comments); ok {
			drops = append(drops, drop)
			if inPlace {
				return declared, drops
			}
			text, comments, mergedOwn = merged, "", added
			names = declaredNames(parser.New(source.New(docName, []byte(merged))).ParseFile())
		}
		top := topLevelMembers(root)
		kept := s.snippets[:0]
		for _, sn := range s.snippets {
			if sn.gen == s.version || !intersects(sn.names, set) {
				kept = append(kept, sn)
				continue
			}
			drops = append(drops, replacedReport(sn, set, top))
		}
		s.snippets = kept
	}
	// The prefix marks the comments folded in front of what was submitted, so
	// diagnostics keep the line numbers of the submission. A merge folded the
	// comments into the text it rewrote, where own marks what was added.
	s.snippets = append(s.snippets, snippet{
		src:      comments + text,
		names:    names,
		origin:   origin,
		kind:     kind,
		gen:      s.version,
		prefix:   len(comments),
		own:      mergedOwn,
		rejected: len(names) == 0 && len(p.Diagnostics) > 0,
	})
	return declared, drops
}

// origins locates every file of the current submission in the joined buffer, in
// buffer order, so a diagnostic can be reported against the file it came from.
func (s *Session) origins() []Origin {
	var out []Origin
	acc := 0
	for _, sn := range s.snippets {
		if sn.gen == s.version && sn.origin != "" {
			out = append(out, Origin{Name: sn.origin, Offset: acc + sn.prefix})
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	return out
}

// ownSpans locates, in the joined buffer, the text this submission added to a
// namespace a merge folded it into, so its report covers what was typed rather
// than the whole snippet the merge absorbed.
func (s *Session) ownSpans() []source.Span {
	var (
		out    []source.Span
		merged bool
		acc    int
	)
	for _, sn := range s.snippets {
		if sn.gen == s.version {
			if len(sn.own) == 0 {
				// Appended whole, so all of it past the folded comments is this
				// submission's.
				out = append(out, source.Span{Offset: acc + sn.prefix, Len: len(sn.src) - sn.prefix})
			} else {
				merged = true
			}
			for _, sp := range sn.own {
				out = append(out, source.Span{Offset: acc + sp.Offset, Len: sp.Len})
			}
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	if !merged {
		// Nothing was merged, so the tail-of-buffer rule already describes the
		// submission and needs no spans.
		return nil
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	return out
}

// firstText returns the offset of the first span with text in it, which is where
// a submission's own text begins; the zero-length spans only mark a declaration
// a merge folded into.
func firstText(spans []source.Span) (int, bool) {
	for _, sp := range spans {
		if sp.Len > 0 {
			return sp.Offset, true
		}
	}
	return 0, false
}

// genOffset returns the byte offset in the joined buffer where the current
// submission begins: the start of its first surviving snippet, past any comment
// lines folded in front of it, so diagnostics keep the line numbers submitted.
func (s *Session) genOffset(joined string) int {
	acc := 0
	for _, sn := range s.snippets {
		if sn.gen == s.version {
			return acc + sn.prefix
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	return len(joined)
}

// takeLeadingComments removes the trailing run of comment-only snippets typed at
// the prompt and returns their text, ready to prefix the declaration they
// document. A comment-only file is a file in its own right, so it stays.
func (s *Session) takeLeadingComments() string {
	cut := len(s.snippets)
	// An open comment is not documentation to fold in front of a declaration: it
	// would swallow the declaration it was folded in front of.
	for cut > 0 && s.snippets[cut-1].origin == "" && !s.snippets[cut-1].open && isCommentOnly(s.snippets[cut-1].src) {
		cut--
	}
	if cut == len(s.snippets) {
		return ""
	}
	var b strings.Builder
	for _, sn := range s.snippets[cut:] {
		b.WriteString(sn.src)
		b.WriteString("\n")
	}
	s.snippets = s.snippets[:cut]
	return b.String()
}

// isCommentOnly reports whether a submission is nothing but comments, and so
// declares nothing of its own to be replaced by name.
func isCommentOnly(src string) bool {
	lx := lexer.New(source.New(docName, []byte(src)))
	comments := 0
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		switch tok.Kind {
		case lexer.Whitespace:
		case lexer.SLNote, lexer.MLNote, lexer.RegularComment:
			comments++
		default:
			return false
		}
	}
	return comments > 0
}

// sessionOrigin names the accumulated session buffer in diagnostics, which
// belongs to no file on disk.
const sessionOrigin = "<session>"

// SessionOrigin names the accumulated buffer in diagnostics, for callers that
// write the session's text as a document of their own.
const SessionOrigin = sessionOrigin

// joined is the buffer the session presents: every accepted submission, with a
// submission that does not close its own text masked out so it cannot change how
// the others parse. Masking is byte for byte, so every offset still locates the
// snippet and line it came from.
func (s *Session) joined() string {
	parts := make([]string, len(s.snippets))
	for i, sn := range s.snippets {
		if sn.open {
			parts[i] = maskedText(sn.src)
			continue
		}
		parts[i] = sn.src
	}
	return strings.Join(parts, "\n")
}

// transcript is the buffer the transcript document analyzes: joined, with the
// loaded files masked out too; the second result reports whether any typed text remains.
func (s *Session) transcript() (string, bool) {
	parts := make([]string, len(s.snippets))
	found := false
	for i, sn := range s.snippets {
		if sn.open || sn.origin != "" {
			parts[i] = maskedText(sn.src)
			continue
		}
		found = true
		parts[i] = sn.src
	}
	return strings.Join(parts, "\n"), found
}

// openDocuments brings the workspace to the session's documents: the transcript,
// and one document per loaded file that parses, gone when its snippet goes.
func (s *Session) openDocuments() {
	var inputs []model.Input
	if typed, found := s.transcript(); found {
		inputs = append(inputs, model.Input{Name: docName, Content: []byte(typed), Version: s.version, Transient: true})
	} else {
		s.ws.Remove(docName)
	}
	live := make(map[string]bool, len(s.snippets))
	for _, sn := range s.snippets {
		if sn.origin == "" || sn.open {
			continue
		}
		live[sn.origin] = true
		if doc := s.ws.Document(sn.origin); doc == nil || doc.Version != sn.gen {
			inputs = append(inputs, model.Input{Name: sn.origin, Content: []byte(sn.src), Version: sn.gen, Kind: sn.kind})
		}
	}
	for _, name := range s.ws.DocumentNames() {
		if name != docName && !live[name] {
			s.ws.Remove(name)
		}
	}
	// One batch: the documents are parsed at once and the imports expanded once.
	s.ws.OpenAll(inputs)
}

// text is the buffer as it was submitted, masking nothing: what %save writes
// back, so work the parser could not read is not lost.
func (s *Session) text() string {
	parts := make([]string, len(s.snippets))
	for i, sn := range s.snippets {
		parts[i] = sn.src
	}
	return strings.Join(parts, "\n")
}

// savedText is the buffer as %save writes it to dest: text() without the files
// loaded on demand, which stay files of the workspace rather than of the save —
// except one the typed text names that a load of the saved file could not find
// beside or below it, whose declarations the save carries so it loads on its own.
func (s *Session) savedText(dest string) string {
	var (
		parts    []string
		onDemand []snippet
	)
	for _, sn := range s.snippets {
		if sn.onDemand {
			onDemand = append(onDemand, sn)
			continue
		}
		parts = append(parts, sn.src)
	}
	if len(onDemand) == 0 {
		return strings.Join(parts, "\n")
	}
	typed := strings.Join(parts, "\n")
	reach := map[string]bool{}
	for _, dep := range s.discovery().DependenciesOf([]project.Source{{Path: dest, Content: []byte(typed)}}, s.ws.IsLibraryRoot) {
		reach[fileKeyOf(dep)] = true
	}
	// What the typed text names, then what the carried files name in turn,
	// so a carried file's own imports are carried with it.
	named := nameSet(referencedRoots(typed))
	included := map[string]bool{}
	for changed := true; changed; {
		changed = false
		for _, sn := range onDemand {
			if included[sn.key] || reach[sn.key] || !intersects(sn.names, named) {
				continue
			}
			included[sn.key] = true
			changed = true
			parts = append(parts, sn.src)
			for _, name := range referencedRoots(sn.src) {
				named[name] = true
			}
		}
	}
	return strings.Join(parts, "\n")
}

// referencedRoots lists the root namespaces src imports or qualifies and does
// not declare itself.
func referencedRoots(src string) []string {
	return project.ReferencedRoots(parser.New(source.New(docName, []byte(src))).ParseFile())
}

// maskedSpans locates the masked submissions in the buffer, so a finding of
// theirs is not read as having stopped the deeper checks from running.
func (s *Session) maskedSpans() []source.Span {
	var out []source.Span
	acc := 0
	for _, sn := range s.snippets {
		if sn.open {
			out = append(out, source.Span{Offset: acc, Len: len(sn.src)})
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	return out
}

// foreignSpans locates the loaded files in the buffer, each a document of its
// own whose findings gated nothing of the transcript's.
func (s *Session) foreignSpans() []source.Span {
	var out []source.Span
	acc := 0
	for _, sn := range s.snippets {
		if sn.origin != "" {
			out = append(out, source.Span{Offset: acc, Len: len(sn.src)})
		}
		acc += len(sn.src) + 1
	}
	return out
}

// diagnostics reports the analysis of every session document and the syntax errors
// of the masked submissions, each moved to where its text sits in the session buffer.
func (s *Session) diagnostics() []diag.Diagnostic { return s.gather(true) }

// allDiagnostics reports them all, suppression aside: whether an error stopped
// analysis is decided over every error it found, known or not.
func (s *Session) allDiagnostics() []diag.Diagnostic { return s.gather(false) }

// gather collects the diagnostics, leaving out the ones Suppress accepted when
// suppressing and counting them.
func (s *Session) gather(suppressing bool) []diag.Diagnostic {
	names := []string{docName}
	for _, sn := range s.snippets {
		if sn.origin != "" && !sn.open {
			names = append(names, sn.origin)
		}
	}
	// One batch: the documents not analyzed yet are analyzed at once.
	analyzed := s.ws.DiagnosticsAll(names)
	if suppressing {
		s.suppressed = 0
	}
	out := s.keep(nil, analyzed[0], "", suppressing)
	next := 1
	acc := 0
	for _, sn := range s.snippets {
		var own []diag.Diagnostic
		switch {
		case sn.open:
			own = sn.diags
		case sn.origin != "":
			own = analyzed[next]
			next++
			// What the workspace finds wrong with this file against the others
			// loaded, reported in it: a library package another file declares too.
			for _, f := range s.ws.FindingsOn(sn.origin) {
				own = append(own, f.Diagnostic)
			}
		}
		for _, d := range own {
			d.Span.Offset += acc
			d.Fixes = rebasedFixes(d.Fixes, acc)
			out = s.keep(out, []diag.Diagnostic{d}, sn.origin, suppressing)
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Span.Offset < out[j].Span.Offset })
	return out
}

// keep appends to out the diagnostics of file, less the ones the suppression
// accepts when suppressing, counting those.
func (s *Session) keep(out, diags []diag.Diagnostic, file string, suppressing bool) []diag.Diagnostic {
	for _, d := range diags {
		if suppressing && s.suppress != nil && s.suppress(file, d.Code, d.Message) {
			s.suppressed++
			continue
		}
		out = append(out, d)
	}
	return out
}

// fileKeyOf is fileKey for a path that may be absent, typed input having no file.
func fileKeyOf(path string) string {
	if path == "" {
		return ""
	}
	return fileKey(path)
}

// fileKey identifies the file a path is written for, so the same file loaded
// under another spelling supersedes itself instead of accumulating a copy.
func fileKey(path string) string {
	full := expandHome(path)
	if abs, err := filepath.Abs(full); err == nil {
		full = abs
	}
	if resolved, err := filepath.EvalSymlinks(full); err == nil {
		return resolved
	}
	return filepath.Clean(full)
}

func nameSet(names []string) map[string]bool {
	set := make(map[string]bool, len(names))
	for _, n := range names {
		set[n] = true
	}
	return set
}

func intersects(names []string, set map[string]bool) bool {
	for _, n := range names {
		if set[n] {
			return true
		}
	}
	return false
}

// Submit accumulates src into the <repl> document, reindexes and eagerly
// analyzes the whole buffer, and returns a Result. A submission with parse errors
// is still accumulated, so its diagnostics are reported against the live session
// context; one that leaves a brace, comment or quoted name open is masked out of
// the buffer instead, since it would otherwise absorb the next submission. A
// later redeclaration of the same name replaces the prior snippet (see accept);
// one that declares no name to redeclare is dropped once its errors are reported.
func (s *Session) Submit(src string) Result {
	defer s.enter()()
	return s.submitAll([]string{src})
}

// SourceFile is one source of a submission together with the file it was read
// from, which is what diagnostics over a multi-file load are reported against.
type SourceFile struct {
	Name string
	Text string
	Kind source.Kind
	// Of names the file this source was read from along with others — the
	// notebook a cell is one of — empty for a source that is its own file.
	Of string
	// Whole is set when Of was read whole, so that re-reading it drops what an
	// earlier reading declared and this one no longer holds.
	Whole    bool
	Warnings []string
	// Key identifies the source across the spellings of its path where Name is
	// no file's — a notebook cell's is its notebook's key and its position;
	// empty for a source whose Name is its path.
	Key string
}

// key identifies f across the spellings of its path.
func (f SourceFile) key() string {
	if f.Key != "" {
		return f.Key
	}
	return fileKeyOf(f.Name)
}

// SubmitAll accumulates every src as one submission, from no file in particular.
func (s *Session) SubmitAll(srcs []string) Result {
	defer s.enter()()
	return s.submitAll(srcs)
}

func (s *Session) submitAll(srcs []string) Result {
	files := make([]SourceFile, 0, len(srcs))
	for _, src := range srcs {
		files = append(files, SourceFile{Text: src})
	}
	return s.submitFiles(files)
}

// SubmitFiles accumulates every file as one submission: all of them are accepted
// before the buffer is reindexed and analyzed, so a declaration in one resolves
// against the others no matter which order they arrive in. This is what makes
// loading a multi-file project order-independent. A file's Name is its
// workspace document, so a file named as the transcript is refused: nothing is
// accepted and the result carries the *ReservedNameError as Refused.
func (s *Session) SubmitFiles(files []SourceFile) Result {
	defer s.enter()()
	for _, f := range files {
		if err := reservedName(f.Name); err != nil {
			return s.refuse(err)
		}
	}
	return s.submitFiles(files)
}

// refuse is the result of a submission no part of which was accepted: the
// session as it stands, with nothing of its own but the refusal.
func (s *Session) refuse(err error) Result {
	text := s.text()
	return Result{
		Members:     s.sessionMembers(),
		Diagnostics: s.diagnostics(),
		Source:      text,
		Offset:      len(text),
		Refused:     err,
		masked:      s.maskedSpans(),
		foreign:     s.foreignSpans(),
	}
}

func (s *Session) submitFiles(files []SourceFile) Result {
	res, _, _ := s.submitEach(files)
	return res
}

// submitEach is submitFiles with the notices told apart: what accepting each
// file dropped, in file order, and what the submission did to the session as a whole.
func (s *Session) submitEach(files []SourceFile) (res Result, byFile [][]string, whole []string) {
	var (
		declared []string
		drops    []dropReport
	)
	seen := map[string]bool{}
	s.version++
	load := len(files) > 0 && files[0].Name != ""
	byFile = make([][]string, len(files))
	parses := make([]parsed, len(files))
	model.ParallelFor(s.jobs, len(files), func(i int) {
		parses[i] = preparseWithKind(files[i].Name, files[i].Text, files[i].Kind)
	})
	drops = s.dropReadWhole(files)
	for i, f := range files {
		names, dropped := s.acceptParsed(f.Name, f.key(), fileKeyOf(f.Of), f.Text, parses[i], f.Kind)
		for _, name := range names {
			if !seen[name] {
				seen[name] = true
				declared = append(declared, name)
			}
		}
		byFile[i] = dropNotices(dropped)
		drops = append(drops, dropped...)
	}
	s.recordDrops = drops
	var maskedRejections []snippet
	s.snippets = slices.DeleteFunc(s.snippets, func(sn snippet) bool {
		if sn.open && sn.rejected {
			maskedRejections = append(maskedRejections, sn)
			return true
		}
		return false
	})
	result := func(notices []string) Result {
		// Report masked rejections after the live buffer without moving its offsets.
		n := len(s.snippets)
		s.snippets = append(s.snippets, maskedRejections...)
		own := s.ownSpans()
		offset := s.genOffset(s.joined())
		if at, ok := firstText(own); ok {
			offset = at
		}
		r := s.submissionResult(declared, offset, own, notices)
		if len(maskedRejections) > 0 {
			r.buffer = s.bufferParts()
			if len(r.Origins) > 0 {
				r.Origins = append(r.Origins, Origin{Offset: r.buffer[n].start})
			}
			clear(s.snippets[n:])
			s.snippets = s.snippets[:n]
		}
		return r
	}
	whole = s.rebuildOver(drops)
	notices := append(dropNotices(drops), whole...)
	res = result(notices)
	// A root namespace the submission leaves unresolved may be declared by a
	// file beside a loaded one or under the workspace; it joins the submission.
	search := s.searchFor(load, files)
	roots := &submissionRoots{pending: files}
	if ws, more := s.pullReferences(s.resolveReferences(res, roots, search), roots, search); ws.loaded || len(ws.notices) > 0 {
		if ws.loaded {
			whole = append(whole, more...)
			declared = append(declared, ws.declared...)
		}
		notices = append(notices, ws.notices...)
		res = result(notices)
		res.pulled = ws.files
	}
	res.Blocked = s.blockedBy(res, load)
	// A rejected submission was reported against the buffer it was typed into;
	// nothing declared it, so nothing replaces it, and it leaves the buffer now.
	if before := s.dropRejected(); before != nil {
		if res.buffer == nil {
			res.buffer = before
		}
		// The index still holds that buffer: it is rebuilt before the objects
		// the session holds are rebound, so they resolve against the cleaned one.
		s.idxVersion = 0
		more := s.rebuildOver(nil)
		whole = append(whole, more...)
		res.Notices = append(res.Notices, more...)
	}
	return res, byFile, whole
}

// submissionResult is the result of the submission under way over the session
// as it stands: declared is what it declared, offset where its text starts in
// the buffer, own the text a merge added, and notices what it did besides.
func (s *Session) submissionResult(declared []string, offset int, own []source.Span, notices []string) Result {
	return Result{
		Members:  s.sessionMembers(),
		Declared: declared,
		// The diagnostics already carry their own "did you mean" hints.
		Diagnostics: s.diagnostics(),
		// The unmasked buffer: masking is byte for byte, so offsets still land
		// where they did, and a diagnostic echoes the line it is about.
		Source:  s.text(),
		Offset:  offset,
		Origins: s.origins(),
		own:     own,
		masked:  s.maskedSpans(),
		foreign: s.foreignSpans(),
		Notices: notices,
	}
}

// dropRejected removes the snippets this submission rejected, returning the
// buffer their diagnostics were reported over; nil when there was none to drop.
func (s *Session) dropRejected() []bufferPart {
	rejected := func(sn snippet) bool { return sn.rejected }
	if !slices.ContainsFunc(s.snippets, rejected) {
		return nil
	}
	before := s.bufferParts()
	s.snippets = slices.DeleteFunc(s.snippets, rejected)
	return before
}

// dropReadWhole drops every snippet of a file the submission read whole, a
// notebook's cells among them, so what the file no longer holds is gone; the
// cells it still holds are then accepted afresh.
func (s *Session) dropReadWhole(files []SourceFile) []dropReport {
	whole := map[string]bool{}
	for _, f := range files {
		if f.Whole {
			whole[fileKeyOf(f.Of)] = true
		}
	}
	if len(whole) == 0 {
		return nil
	}
	var drops []dropReport
	kept := s.snippets[:0]
	for _, sn := range s.snippets {
		if sn.of != "" && whole[sn.of] {
			drops = append(drops, dropReport{gone: sn.names})
			continue
		}
		kept = append(kept, sn)
	}
	s.snippets = kept
	return drops
}

// rebuildOver replaces the open documents and everything derived from them — the
// runtime context, the resolutions held objects and debugging sessions were
// made against — after the snippets changed, reporting what it carried over.
func (s *Session) rebuildOver(drops []dropReport) []string {
	// What the session holds is recorded against the resolution that produced it
	// before the new text replaces that resolution, so what the new document does
	// not change can be told apart from what it does.
	over := s.recordCarryover()
	s.openDocuments()
	// The documents are new ASTs and scope trees, so the context derived from the
	// previous one is replaced; the objects it holds are carried into the new one
	// where the declarations they were materialized against are unchanged. The
	// index is re-used and brought up to date on the next lookup instead, which is
	// why it records the version it holds.
	s.rtCtx = nil
	gone := goneNames(drops)
	whole := s.carryOverObjects(over)
	whole = append(whole, s.dropStaleDebugSessions(gone, over)...)
	s.rebindRestartedMachine()
	s.keepIdentitiesOf(over.prev)
	return whole
}

// fileSpan is where the current submission's text from the file key identifies
// sits in the joined buffer, through the newline closing it, where a parse that
// ran out of text reports.
func (s *Session) fileSpan(key string) source.Span {
	acc := 0
	for _, sn := range s.snippets {
		if sn.gen == s.version && sn.key == key {
			return source.Span{Offset: acc, Len: len(sn.src) + 1}
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	return source.Span{Offset: acc}
}

// keepIdentitiesOf hands a replaced context's identity sequence to the context
// taking its place while a debugging session still materializes objects through
// it, so the two never name one identity for two objects.
func (s *Session) keepIdentitiesOf(prev *runtime.Context) {
	if prev == nil || (s.actionExec == nil && s.stateExec == nil) {
		s.replaced = nil
		return
	}
	s.replaced = prev
	if s.rtCtx != nil {
		s.rtCtx.AdoptIdentities(prev)
	}
}

// rebindRestartedMachine points a debugging session at the execution the
// carry-over restarted, so %step and %current drive the object's live machine
// rather than the one discarded with the previous analysis.
func (s *Session) rebindRestartedMachine() {
	// Only a session over an object's own exhibited machine follows the restart:
	// a machine the object merely performs is the debugger's own execution, which
	// no restart replaced.
	if s.stateExec == nil || s.stateExec.selfFQN == "" || s.stateExec.fqn != s.stateExec.selfFQN {
		return
	}
	inst, ok := s.heldObject(s.stateExec.selfFQN)
	if !ok {
		return
	}
	behavior, ok := s.stateExec.restartedMachine(inst)
	if !ok || behavior.State == s.stateExec.executor {
		return
	}
	behavior.State.SetTrace(s.trace)
	s.stateExec.symbol = behavior.Symbol
	s.stateExec.executor = behavior.State
	s.stateExec.rtCtx = s.rtCtx
}

// restartedMachine finds, among the machines the rebuilt object exhibits, the
// one this session was attached to: the machine of the same name, or for an
// unnamed one, the machine declared in the same position.
func (st *stateSession) restartedMachine(inst *runtime.Instance) (*runtime.ObjectBehavior, bool) {
	var atPosition *runtime.ObjectBehavior
	position := 0
	for _, b := range inst.Behaviors() {
		if b.Kind != lower.ExhibitedState {
			continue
		}
		if st.machine != "" && b.Name == st.machine {
			return b, true
		}
		if position == st.machineAt {
			atPosition = b
		}
		position++
	}
	if st.machine == "" && atPosition != nil {
		return atPosition, true
	}
	return nil, false
}

// exhibitedPosition is behavior's position among the machines its object
// exhibits, which identifies it when it has no name.
func exhibitedPosition(behavior *runtime.ObjectBehavior) int {
	position := 0
	for _, b := range behavior.Object.Behaviors() {
		if b == behavior {
			return position
		}
		if b.Kind == lower.ExhibitedState {
			position++
		}
	}
	return position
}

// releaseDebuggedName respells the debuggers' object labels rooted at the object
// fqn names by its id, before the name is given to another object, so they keep
// following the object they were started on. It reports each label it respelled.
func (s *Session) releaseDebuggedName(fqn string) []string {
	var notices []string
	if a := s.actionExec; a != nil && a.selfFQN != "" {
		was := a.selfFQN
		a.selfFQN = s.relabelByID(a.selfFQN, fqn)
		if a.selfFQN != was {
			notices = append(notices, debugSessionRelabelled("action", a.name, was, a.selfFQN))
		}
	}
	st := s.stateExec
	if st == nil || st.selfFQN == "" {
		return notices
	}
	// An exhibited machine is held under its object's label as both.
	exhibited := st.fqn == st.selfFQN
	was := st.selfFQN
	st.selfFQN = s.relabelByID(st.selfFQN, fqn)
	if exhibited {
		st.fqn = st.selfFQN
	}
	if st.selfFQN != was {
		notices = append(notices, debugSessionRelabelled("state", st.name, was, st.selfFQN))
	}
	return notices
}

// debugSessionRelabelled reports a debugging session that keeps running over the
// object it was started on, now addressed by the label a displaced name left it.
func debugSessionRelabelled(kind, name, was, now string) string {
	return fmt.Sprintf("note: %s debugging session for %q keeps running over the object %s named, now %s", kind, name, was, now)
}

// dropStaleDebugSessions ends the debugging sessions this submission
// invalidated, and reports each one it ended. A session over a declaration the
// submission left alone survives — including one merged into a namespace that
// only gained an unrelated member: it keeps running against the graph and runtime
// context it started with, so stepping through a behavior does not require
// avoiding the prompt.
func (s *Session) dropStaleDebugSessions(gone []string, over carryover) []string {
	if s.actionExec == nil && s.stateExec == nil {
		return nil
	}
	var notices []string
	if by, objectGone, ok := s.staleDebugState(gone, s.actionExec.fqnOf(), s.actionExec.selfOf(), over.action); ok {
		notices = append(notices, debugSessionEnded("action", s.actionExec.name, by, objectGone))
		s.endedAction = &endedSession{
			kind:       "action",
			name:       s.actionExec.name,
			rootName:   by,
			objectGone: objectGone,
			version:    s.version,
		}
		s.actionExec.release()
		s.actionExec = nil
	}
	if by, objectGone, ok := s.staleDebugState(gone, s.stateExec.fqnOf(), s.stateExec.selfOf(), over.state); ok {
		notices = append(notices, debugSessionEnded("state", s.stateExec.name, by, objectGone))
		s.endedState = &endedSession{
			kind:       "state machine",
			name:       s.stateExec.name,
			rootName:   by,
			objectGone: objectGone,
			version:    s.version,
		}
		s.stateExec.release()
		s.stateExec = nil
	}
	return notices
}

// staleDebugState names the declaration that invalidated a debugging session:
// one this submission superseded, one the session was started against that no
// longer resolves to the same shape, or the one behind an object performing the
// behavior that this submission dropped.
// It reports separately that what went was the performing object, which reads as
// a different loss from a redeclaration.
func (s *Session) staleDebugState(gone []string, fqn, selfFQN string, shapes *runtime.Shapes) (string, bool, bool) {
	if fqn == "" {
		return "", false, false
	}
	if by, ok := supersededBy(gone, fqn); ok {
		return by, false, true
	}
	// The behavior is performed by an object this submission dropped, so what it
	// runs against is no longer part of the session.
	if selfFQN != "" {
		if _, kept := s.heldObject(selfFQN); !kept {
			return selfFQN, true, true
		}
	}
	if shapes == nil {
		return "", false, false
	}
	ctx, err := s.getOrCreateRuntime()
	if err != nil {
		return "", false, false
	}
	by, changed := ctx.Changed(shapes)
	return by, false, changed
}

// debugSessionResetEnded reports a debugging session a reset ended, which no
// redeclaration accounts for.
func debugSessionResetEnded(kind, name string) string {
	return fmt.Sprintf("note: %s debugging session for %q ended (%s)", kind, name, sessionReset)
}

func debugSessionEnded(kind, name, superseded string, objectGone bool) string {
	if objectGone {
		return fmt.Sprintf("note: %s debugging session for %q ended (the object %s performing it was dropped)", kind, name, superseded)
	}
	return fmt.Sprintf("note: %s debugging session for %q ended (%s was redeclared)", kind, name, superseded)
}

// supersededBy reports which superseded name rewrote the declaration fqn names,
// counting the namespaces it lives in: replacing a package replaces its members.
func supersededBy(gone []string, fqn string) (string, bool) {
	if fqn == "" {
		return "", false
	}
	// Names are compared whole, so `'a::b'` going does not take the path `a::b`.
	names := heldSegments(fqn)
	for _, g := range gone {
		if under := heldSegments(g); len(under) <= len(names) && slices.Equal(names[:len(under)], under) {
			return g, true
		}
	}
	return "", false
}

// Clear resets the session, dropping all accumulated declarations. It returns
// the notices for what the reset took with it.
func (s *Session) Clear() []string {
	defer s.enter()()
	return s.clear()
}

// clear drops the document and everything derived from it. A reset replaces no
// declaration, so nothing materialized from the old one can be rebound: what
// goes is reported and recorded rather than silently emptied.
func (s *Session) clear() []string {
	notices, lost := s.resetLoss()
	for _, name := range s.ws.DocumentNames() {
		s.ws.Remove(name)
	}
	s.snippets = nil
	s.version = 0
	s.repoState = nil
	s.rtCtx, s.replaced = nil, nil
	s.dropIndexedDocs()
	s.instances = make(map[string]*runtime.Instance)
	s.unnamed, s.given = nil, nil
	s.lost = lost
	s.endedAction, s.endedState = nil, nil
	s.endDebugSessions(sessionReset)
	s.notedBlocker.record("")
	return notices
}

// resetLoss reports what a reset takes with it and records why, so a later
// %instances, %features or %step explains the loss instead of reading as a session
// that never materialized anything.
func (s *Session) resetLoss() (notices []string, lost instanceLoss) {
	if n := s.heldObjects(); n > 0 {
		notices = append(notices, instancesResetNotice(n))
		lost = lossOnReset(n)
	}
	if s.actionExec != nil {
		notices = append(notices, debugSessionResetEnded("action", s.actionExec.name))
	}
	if s.stateExec != nil {
		notices = append(notices, debugSessionResetEnded("state", s.stateExec.name))
	}
	return notices, lost
}

// getOrCreateRuntime lazily creates runtime context when first needed.
func (s *Session) getOrCreateRuntime() (*runtime.Context, error) {
	if s.rtCtx != nil {
		return s.rtCtx, nil
	}
	ctx, err := s.newRuntime()
	if err != nil {
		return nil, err
	}
	ctx.AdoptIdentities(s.replaced)
	s.rtCtx = ctx
	s.rtCtx.SetTrace(s.trace)
	s.attachTools(s.rtCtx)
	return s.rtCtx, nil
}

// newRuntime builds a context over the session's declarations, under its budgets
// and the policy its own runs are driven by. Nothing the session holds is in it.
func (s *Session) newRuntime() (*runtime.Context, error) {
	model, err := s.runtimeModel()
	if err != nil {
		return nil, err
	}
	return s.newRuntimeOver(model)
}

// runtimeModel is the model-derived part a context over the session's declarations
// runs on; it memoizes, so contexts of one exploration share it.
func (s *Session) runtimeModel() (*runtime.Model, error) {
	// Falls back to the library index so a library symbol can be evaluated or
	// instantiated before the session declares anything.
	idx := s.browseIndex()
	if idx == nil {
		return nil, fmt.Errorf("no document loaded")
	}
	resolver := resolve.New(idx)
	sem := passes.NewTypedModel(resolver)
	sem.SetSourceText(s.sessionSourceText())
	sem.SetSourceFile(s.sessionSourceFile)
	sem.ShareAbout(s.about)
	model := runtime.NewModel(sem, resolver)
	model.SetExpressionParser(lower.ExpressionReader(parser.ParseOneExpression, model.Resolver()))
	// Give the runtime the buffer's text, so an error about a declaration reports
	// the line it was submitted on rather than a byte offset, and the buffer's
	// scope tree, so a carried object is rebound to the symbols the prompt reaches.
	for _, doc := range s.sessionDocs() {
		model.RegisterSource(sourceForKind(doc.Name, doc.Content, doc.Kind()))
		model.RegisterScope(doc.Scope)
	}
	return model, nil
}

// UnitSystem returns the unit system computed quantities are reported in;
// semantics.UnitSystemNone leaves each result in the unit its operation gives.
func (s *Session) UnitSystem() semantics.UnitSystem {
	defer s.reading()()
	return s.unitSystem
}

// SetUnitSystem selects the unit system computed quantities are reported in from here
// on, none leaving each result in the unit its operation gives it. It is a reporting
// setting, so the session keeps what it holds; an unknown name is an error.
func (s *Session) SetUnitSystem(system semantics.UnitSystem) error {
	if _, err := semantics.ParseUnitSystem(string(system)); err != nil {
		return err
	}
	defer s.enter()()
	return s.setUnitSystem(system)
}

func (s *Session) setUnitSystem(system semantics.UnitSystem) error {
	s.unitSystem = system
	if s.rtCtx != nil {
		return s.rtCtx.SetUnitSystem(system)
	}
	return nil
}

// doUnitSystem shows the reporting unit system, or sets it when one is named.
func (s *Session) doUnitSystem(args []string) []string {
	if len(args) > 1 {
		return s.usage("usage: %unit-system [si|us-customary|off]")
	}
	if len(args) > 0 {
		var system semantics.UnitSystem
		if args[0] != "off" {
			parsed, err := semantics.ParseUnitSystem(args[0])
			if err != nil {
				return []string{errPrefix + err.Error()}
			}
			system = parsed
		}
		if err := s.setUnitSystem(system); err != nil {
			return []string{errPrefix + err.Error()}
		}
	}
	if s.unitSystem == semantics.UnitSystemNone {
		return []string{"unit system: off"}
	}
	return []string{fmt.Sprintf("unit system: %s", s.unitSystem)}
}

// newRuntimeOver builds a context over model under the session's budgets and the
// policy its own runs are driven by. Nothing the session holds is in it.
func (s *Session) newRuntimeOver(model *runtime.Model) (*runtime.Context, error) {
	ctx := runtime.NewContext(model, s.budgets.MaxSteps)
	if err := ctx.SetBudgets(s.budgets); err != nil {
		return nil, err
	}
	if err := ctx.SetUnitSystem(s.unitSystem); err != nil {
		return nil, err
	}
	if err := ctx.SetSchedule(s.drivenSchedule()); err != nil {
		return nil, err
	}
	ctx.SetInterrupt(s.interrupt)
	s.applyDraws(ctx)
	return ctx, nil
}

// symbolIndex indexes the session document, returning nil when nothing is
// loaded. Name lookup and the runtime context share it, and it carries the
// standard library too, which the runtime resolves names against — the
// measurement unit of a quantity expression is one.
//
// One index serves the whole session: the library is loaded into it once, and
// re-indexing the document takes back the names the previous submission declared
// and the ones its wildcard imports surfaced, so a submission costs its own
// document rather than a reload of the library.
func (s *Session) symbolIndex() *symbols.Index {
	// The index is built from trees, and the runtime over it evaluates them.
	docs := s.hydratedDocs()
	if !hasScope(docs) {
		s.dropIndexedDocs()
		return nil
	}
	if s.idx == nil {
		s.idx, s.libSource = model.NewIndexWithStdlib()
		s.about = semantics.NewAboutIndex()
	} else if s.idxVersion == s.version {
		return s.idx
	}
	live := make(map[string]bool, len(docs))
	for _, doc := range docs {
		live[doc.Name] = true
	}
	for _, name := range s.idxDocs {
		if !live[name] {
			s.idx.RemoveDocument(name)
		}
	}
	s.idxDocs = s.idxDocs[:0]
	// The index holds each document's own tree rather than one built again from its
	// AST, so a declaration the runtime reaches through either is one symbol.
	for _, doc := range docs {
		s.idx.AddDocumentScopeWithKind(doc.Name, doc.AST, doc.Scope, doc.Kind())
		s.idxDocs = append(s.idxDocs, doc.Name)
	}
	s.idx.ExpandWildcardImports()
	s.idxVersion, s.about = s.version, semantics.NewAboutIndex()
	return s.idx
}

// dropIndexedDocs takes the session's documents back out of the index, keeping
// the library it was built with.
func (s *Session) dropIndexedDocs() {
	if s.idx == nil {
		return
	}
	for _, name := range s.idxDocs {
		s.idx.RemoveDocument(name)
	}
	s.idxDocs = nil
	s.idxVersion, s.about = 0, semantics.NewAboutIndex()
}

// hydratedDocs is sessionDocs with every file held as its record hydrated
// first, for a reader of the session's trees.
func (s *Session) hydratedDocs() []*model.Document {
	docs := s.sessionDocs()
	for _, doc := range docs {
		if doc.Recorded() {
			s.ws.HydrateAll()
			return s.sessionDocs()
		}
	}
	return docs
}

// hasScope reports whether any of the documents built a scope tree.
func hasScope(docs []*model.Document) bool {
	for _, doc := range docs {
		if doc.Scope != nil {
			return true
		}
	}
	return false
}

// hasDeclarations reports whether the session holds a document with a scope tree.
func (s *Session) hasDeclarations() bool {
	return hasScope(s.sessionDocs())
}

// rootScopeOf is the root scope of the session document declaring sym, and for a
// symbol the session declares nowhere that of its first document with one.
func (s *Session) rootScopeOf(sym *symbols.Symbol) *symbols.Scope {
	if doc := s.ws.Document(sym.DocName); doc != nil && doc.Scope != nil {
		return doc.Scope
	}
	for _, doc := range s.sessionDocs() {
		if doc.Scope != nil {
			return doc.Scope
		}
	}
	return nil
}

// locatedDoc is a session document with the buffer offset its text begins at.
type locatedDoc struct {
	doc  *model.Document
	base int
}

// locatedDocs returns the transcript, whose offsets are the buffer's, then each
// loaded file's document at the offset its text sits in the buffer.
func (s *Session) locatedDocs() []locatedDoc {
	var out []locatedDoc
	if doc := s.ws.Document(docName); doc != nil {
		out = append(out, locatedDoc{doc: doc})
	}
	acc := 0
	for _, sn := range s.snippets {
		if sn.origin != "" {
			if doc := s.ws.Document(sn.origin); doc != nil {
				out = append(out, locatedDoc{doc: doc, base: acc})
			}
		}
		acc += len(sn.src) + 1 // the newline joined() writes between snippets
	}
	return out
}

// sessionDocs returns the session's documents, the transcript first and then the
// loaded files in buffer order.
func (s *Session) sessionDocs() []*model.Document {
	located := s.locatedDocs()
	out := make([]*model.Document, len(located))
	for i, l := range located {
		out[i] = l.doc
	}
	return out
}

// sessionMembers returns the top-level members of every session document in
// buffer order, each offset by where its document's text sits.
func (s *Session) sessionMembers() []Member {
	var out []Member
	for _, l := range s.locatedDocs() {
		for _, m := range l.doc.TopMembers() {
			out = append(out, Member{Summary: m, Offset: l.base + m.Span.Offset, scope: l.doc.Scope})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Offset < out[j].Offset })
	return out
}

// qualifiedOr returns the looked-up qualified name, falling back to the name as
// typed when the lookup reported none.
func qualifiedOr(fqn, typed string) string {
	if fqn != "" {
		return fqn
	}
	return typed
}

// rebasedFixes copies fixes with every edit moved by delta into the session
// buffer, leaving the snippet's own diagnostics untouched.
func rebasedFixes(fixes []diag.Fix, delta int) []diag.Fix {
	if len(fixes) == 0 || delta == 0 {
		return fixes
	}
	out := make([]diag.Fix, len(fixes))
	for i, f := range fixes {
		edits := make([]diag.Edit, len(f.Edits))
		for j, e := range f.Edits {
			e.Span.Offset += delta
			edits[j] = e
		}
		f.Edits = edits
		out[i] = f
	}
	return out
}

// SetFileGuard installs a check every file the session is asked to read or
// write must pass: the files %load and %save name, those a directory or glob
// expands to, and the dependencies found beside them. For a file a load may
// take from an installed project, the guard is handed the library roots as
// exempt directories, since those live outside a workspace. A nil guard lifts
// the check.
func (s *Session) SetFileGuard(guard func(path string, exempt []string) error) {
	s.fileGuard = guard
	// The workspace index asks the guard before reading a file, so it is built
	// again under the new one.
	s.workspace = nil
}

// SetFileWriter installs the writer every file the session saves is written
// with, so a host confining the session to a workspace can perform the write
// through the workspace root itself. A nil writer writes each path directly.
func (s *Session) SetFileWriter(write replext.FileWriter) {
	s.fileWriter = write
}

// SetWitnessWriter installs the writer check and SMT engines use to write
// witness files, so a host can confine witness writes to its workspace root.
func (s *Session) SetWitnessWriter(write func(path, text string) error) {
	s.witnessWriter = write
}

// guardFiles asks the file guard about each file; with libraries true, the
// library roots are passed as exempt.
func (s *Session) guardFiles(files []string, libraries bool) error {
	for _, f := range files {
		if err := s.guardFile(f, libraries); err != nil {
			return err
		}
	}
	return nil
}

func (s *Session) guardFile(file string, libraries bool) error {
	if s.fileGuard == nil {
		return nil
	}
	var exempt []string
	if libraries {
		exempt = s.libraryRoots
	}
	return s.fileGuard(file, exempt)
}
