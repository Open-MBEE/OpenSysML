// Package migrate writes a SysML v1 model, read from XMI, as SysML v2 textual
// notation, and reports what each v1 element became.
//
// A diagram's symbols become a view's DiagramLayout annotations. The
// compartments a modeler collapsed on a symbol (its SUPPRESS_* properties, own
// or inherited from its symbol style) become the Layout's show… switches by
// the kind their members take in v2: parts → showParts, references →
// showReferences, properties, values and class attributes → showAttributes,
// constraints → showConstraints, flow properties → showItems, proxy, full and
// class ports → showPorts, operations → showActions (compartmentKinds). A kind
// is hidden when every Cameo compartment the symbol states for it is
// suppressed; a suppressed compartment with no v2 kind is reported as an
// unsupported presentation property.
package migrate

import (
	"context"
	"fmt"
	"math/big"
	"net/url"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/exec/simresults"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/mtip"
	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// The v2 keywords the writer prefixes a declaration or annotation with.
const (
	privatePrefix = "private "
	commentPrefix = "comment "
)

// The subjects the report's notes open with.
const (
	classifierSubject = "the instance's classifier "
	slotValueSubject  = "the slot's value "
	columnSubject     = "the column "
	sortBySubject     = "the sort by "
)

// scalarValuesPrefix qualifies a name from the standard ScalarValues package.
const scalarValuesPrefix = "ScalarValues::"

// The phrases the report's notes repeat.
const (
	fromKeyword      = " from "
	writtenAs        = "written as "
	isWrittenAs      = " is written as "
	isNotWritten     = " is not written"
	constraintYields = "the constraint yields"
	itsEnd           = "its end "
	emptyComment     = "empty comment"
	emptyBodyNote    = "the body is empty"
	thePort          = "the port "
)

// Result is a migration's output: the v2 notation, the report over it, and
// the result snapshots of its run configurations.
type Result struct {
	Notation []byte
	Report   *Report
	Results  *simresults.Results
	// Files are the attached image files the documents' Image blocks show, by
	// the relative path they are written under (images/<name>); a caller
	// writes them beside the notation, empty when none was attached.
	Files map[string][]byte
}

// Options carries the optional inputs of a migration: an MTIP export whose
// diagram records lay out the views the migration writes.
type Options struct {
	// Library is the frozen standard library snapshot; nil uses the process default.
	Library *symbols.Index
	// Layout is the parsed MTIP export; nil migrates without layout.
	Layout *mtip.Export
	// LayoutSource names the file Layout was read from, for the report and
	// diagnostics.
	LayoutSource string
	// ImageBaseURL resolves a comment's relative <img src> to the server
	// serving it; "" leaves such images out.
	ImageBaseURL string
	// Strict writes only notation a pinned SysML v2 production admits and
	// refers to no OpenSysML library: a construct whose only v2 form is one
	// (a history pseudostate, a document) is reported unmapped instead of
	// written, one with a standard approximation (a choice, a probability)
	// written so and reported approximated.
	Strict bool
	// Portable appends the OpenSysML library packages the output refers to,
	// so the one file loads in a tool that ships only the standard library;
	// what is written is otherwise unchanged. The report names the packages.
	Portable bool
	// ProjectID, when set, binds each root to that repository project and writes every
	// v1 element's xmi:id as the identity of its v2 declaration; -strict writes neither.
	ProjectID string
}

func (m *migration) libraryIndex() *symbols.Index {
	if m.library != nil {
		return m.library
	}
	return libs.SharedBase()
}

// Migrate reads a SysML v1 model as UML XMI, or a zip archive (such as a
// .mdzip) holding it, and writes it as SysML v2 notation. name labels the
// source in the report.
func Migrate(name string, data []byte) (*Result, error) {
	return MigrateOptions(name, data, Options{})
}

// MigrateOptions is Migrate with the augments opts carries. A layout export
// whose diagram records match no diagram of the model is an error: the file
// was exported from a different project.
func MigrateOptions(name string, data []byte, opts Options) (*Result, error) {
	return MigrateContext(context.Background(), name, data, opts)
}

// MigrateContext is MigrateOptions stopped between its phases once ctx is
// done: the migration then fails with the context's own error.
func MigrateContext(ctx context.Context, name string, data []byte, opts Options) (*Result, error) {
	if _, err := imageBaseURL(opts.ImageBaseURL); err != nil {
		return nil, err
	}
	if opts.ProjectID != "" {
		if err := CheckProjectID(opts.ProjectID); err != nil {
			return nil, err
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	model, err := sysmlv1.Parse(data)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if opts.Layout != nil && len(opts.Layout.Diagrams) > 0 && layoutJoins(model, opts.Layout) == 0 {
		return nil, fmt.Errorf("%s: none of its %d diagram records matches a diagram of %s; the layout file was exported from a different project",
			opts.LayoutSource, len(opts.Layout.Diagrams), name)
	}
	result := FromModelOptions(name, model, opts)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return result, nil
}

// imageBaseURL parses the server a relative <img src> resolves against; it
// must be an absolute http(s) URL.
func imageBaseURL(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || !u.IsAbs() || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, fmt.Errorf("image base URL %q is not an absolute http(s) URL", raw)
	}
	return u, nil
}

// layoutJoins counts the export's diagram records whose id is a diagram of the
// model.
func layoutJoins(model *sysmlv1.Model, layout *mtip.Export) int {
	ids := map[string]bool{}
	for i := range model.Diagrams {
		ids[model.Diagrams[i].ID] = true
	}
	joined := 0
	for i := range layout.Diagrams {
		if ids[layout.Diagrams[i].ID] {
			joined++
		}
	}
	return joined
}

// FromModelOptions migrates an already-read XMI model with the augments opts carries;
// unlike MigrateOptions it cannot fail, so a layout export joins what it can and reports the rest.
func FromModelOptions(name string, model *sysmlv1.Model, opts Options) *Result {
	m := &migration{
		model:             model,
		library:           opts.Library,
		report:            &Report{Source: name, Exporter: model.Exporter},
		results:           &simresults.Results{Source: name, Configurations: []simresults.ConfigurationResults{}},
		w:                 &writer{},
		names:             map[*sysmlv1.Element]string{},
		synthesized:       map[*sysmlv1.Element]bool{},
		nodeNames:         map[*sysmlv1.Element]string{},
		declared:          map[*sysmlv1.Element]bool{},
		placeholders:      map[*sysmlv1.Element]bool{},
		nodeEnds:          map[*sysmlv1.Element]*placement{},
		extras:            map[*sysmlv1.Element][]func(){},
		viewNames:         map[*sysmlv1.Element]map[string]bool{},
		flows:             map[*sysmlv1.Element][]*sysmlv1.Element{},
		asFlows:           map[*sysmlv1.Element]bool{},
		flowNames:         map[*sysmlv1.Element]map[*sysmlv1.Element]string{},
		outcomes:          map[*sysmlv1.Element]*flowOutcome{},
		unplaced:          map[*sysmlv1.Element]*placement{},
		conformed:         map[*sysmlv1.Element][]viewpointConformance{},
		framed:            map[*sysmlv1.Element]bool{},
		concerns:          map[*sysmlv1.Element]*concernInfo{},
		concernLists:      map[*sysmlv1.Element][]*sysmlv1.Element{},
		taken:             map[*sysmlv1.Element]map[string]bool{},
		regionStates:      map[*sysmlv1.Element]string{},
		takenBy:           map[*sysmlv1.Element]map[string]*sysmlv1.Element{},
		referenced:        map[*sysmlv1.Element]map[string]bool{},
		parallel:          map[*sysmlv1.Element]string{},
		exposed:           map[*sysmlv1.Element]string{},
		methodOf:          map[*sysmlv1.Element]*sysmlv1.Element{},
		endNames:          map[*sysmlv1.Element]string{},
		associationEnds:   map[*sysmlv1.Element]*sysmlv1.Element{},
		realizes:          map[*sysmlv1.Element]*sysmlv1.Element{},
		shadowedParams:    map[*sysmlv1.Element]bool{},
		opUsage:           map[*sysmlv1.Element]string{},
		deciding:          map[*sysmlv1.Element]bool{},
		bounded:           map[*sysmlv1.Element][]*sysmlv1.Element{},
		senders:           senders{sent: map[*sysmlv1.Element]bool{}, buttons: map[*sysmlv1.Element]int{}},
		allocated:         map[*sysmlv1.Element][]*sysmlv1.Element{},
		triggered:         map[*sysmlv1.Element]bool{},
		snapshots:         map[*sysmlv1.Element]snapshotTyping{},
		contexts:          map[*sysmlv1.Element]*behaviorContext{},
		contextNotes:      map[*sysmlv1.Element]string{},
		ownerCtx:          map[*sysmlv1.Element]*behaviorContext{},
		visiting:          map[*sysmlv1.Element]*contextVisit{},
		invokers:          map[*sysmlv1.Element][]*sysmlv1.Element{},
		unvalued:          map[*sysmlv1.Element]bool{},
		dryOut:            map[*sysmlv1.Element]map[*sysmlv1.Element]bool{},
		admitsNone:        map[*sysmlv1.Element]string{},
		rules:             map[*sysmlv1.Element]ruleForm{},
		carrierOf:         map[*sysmlv1.Element]*carrier{},
		carrierNotes:      map[*sysmlv1.Element]string{},
		indexed:           map[string]int{},
		verdicts:          map[*sysmlv1.Element]Verdict{},
		userProfiles:      map[*sysmlv1.Element]bool{},
		libraries:         map[*sysmlv1.Element]bool{},
		defsWritten:       map[*sysmlv1.Element]bool{},
		files:             map[string][]byte{},
		fileContents:      map[string]string{},
		pending:           map[*sysmlv1.Element]*pendingNotes{},
		resolving:         map[string]bool{},
		regionUsed:        map[*sysmlv1.Element]map[string]bool{},
		entries:           map[*sysmlv1.Element]*regionEntry{},
		stateUsed:         map[*sysmlv1.Element]map[string]bool{},
		nestedIn:          map[*sysmlv1.Element][]string{},
		deferralPlans:     map[*sysmlv1.Element]*deferrals{},
		vertexNames:       map[*sysmlv1.Element]string{},
		stateMachinesUsed: map[*sysmlv1.Element]bool{},
		points:            map[*sysmlv1.Element]pointForm{},
		incoming:          map[*sysmlv1.Element][]*sysmlv1.Element{},
		outgoing:          map[*sysmlv1.Element][]*sysmlv1.Element{},
		relocated:         map[*sysmlv1.Element][]*sysmlv1.Element{},
		relocatedTo:       map[*sysmlv1.Element]*sysmlv1.Element{},
		instant:           map[*sysmlv1.Element]map[*sysmlv1.Element]instantValue{},
		self:              "this",
		lanes:             map[*sysmlv1.Element]*lanes{},
		routes:            map[[2]*sysmlv1.Element]partRoute{},
		usageOf:           map[*sysmlv1.Element]string{},
		asUsage:           map[*sysmlv1.Element]bool{},
		pins:              map[*sysmlv1.Element]pinDecl{},
		opaque:            map[*sysmlv1.Element]*opaqueResult{},
		libraryClash:      map[*sysmlv1.Element]string{},
		clashBySource:     map[string]*sysmlv1.Element{},
		viewOf:            map[*sysmlv1.Diagram]*view{},
		hosted:            map[*sysmlv1.Element][]*view{},
		tableOf:           map[*sysmlv1.Table]*tableDoc{},
		pictureOf:         map[*sysmlv1.Diagram]*pictures{},
		buried:            map[*sysmlv1.Element]bool{},
		actors:            map[*sysmlv1.Element]*actorLink{},
		linkedActors:      map[*sysmlv1.Element][]*actorLink{},
		defUsages:         map[*sysmlv1.Element]map[*sysmlv1.Element]*defUsage{},
		conns:             map[*sysmlv1.Element]*defConn{},
		moreConns:         map[*sysmlv1.Element][]*defConn{},
		monteCarlo:        map[*sysmlv1.Element]*monteCarloCase{},
		strict:            opts.Strict,
		identities:        map[string]*sysmlv1.Element{},
		privateLocals:     map[*sysmlv1.Element]bool{},
		statedInline:      map[*sysmlv1.Element]bool{},
		enteredBy:         map[*sysmlv1.Element]bool{},
		identifiedBy:      map[string]*sysmlv1.Element{},
		takenBack:         map[string]string{},
		madeLines:         map[string][]madeLine{},
		identifiedViews:   map[string]*view{},
		besideOwn:         map[string]string{},
		madeBlockIDs:      map[string]int{},
		alsoDeclared:      map[*sysmlv1.Element][]alsoDeclared{},
		givesWay:          map[*sysmlv1.Element]bool{},
		projectID:         identityProject(opts),
		layout:            opts.Layout,
		layoutSource:      opts.LayoutSource,
		layoutByID:        map[string]*mtip.Diagram{},
		diagramIDs:        map[string]bool{},
		layoutJoined:      map[string]bool{},
		shownEdges:        map[*sysmlv1.Element]bool{},
		edgeMembers:       map[*sysmlv1.Element]edgeMember{},
		adjuncts:          map[*sysmlv1.Element]*adjunct{},
		principalPins:     map[*sysmlv1.Element]bool{},
		resolvingAdjunct:  map[*sysmlv1.Element]bool{},
		adjunctExposed:    map[*sysmlv1.Element][]*sysmlv1.Element{},
		sequenceBindings:  map[*sysmlv1.Element][]lifelineBinding{},
		sequenceParams:    map[*sysmlv1.Element]string{},
		objectives:        map[*sysmlv1.Element]string{},
		routeKinds:        routeKinds{},
	}
	m.privateAliases = map[*sysmlv1.Element]*privateLayoutAlias{}
	m.privateAliasesByOwner = map[*sysmlv1.Element][]*privateLayoutAlias{}
	m.privateAliasPlacements = map[privateLayoutPlacement]*privateLayoutAlias{}
	m.privateAliasOwners = map[*sysmlv1.Element]bool{}
	m.privateAliasHoles = map[*sysmlv1.Element]bool{}
	m.w.marker = m.synthesizedNames
	m.w.standInMarker = m.standInNames
	m.imageBase, _ = imageBaseURL(opts.ImageBaseURL)
	if opts.Layout != nil {
		m.layoutSummary = &LayoutSummary{
			Source:       opts.LayoutSource,
			MTIPVersion:  opts.Layout.MTIPVersion,
			CameoVersion: opts.Layout.CameoVersion,
			ExportTime:   opts.Layout.ExportTime,
			Diagrams:     len(opts.Layout.Diagrams),
			Unsupported:  map[string]int{},
		}
		for i := range opts.Layout.Diagrams {
			m.layoutByID[opts.Layout.Diagrams[i].ID] = &opts.Layout.Diagrams[i]
		}
		for i := range model.Diagrams {
			m.diagramIDs[model.Diagrams[i].ID] = true
		}
		m.layoutSummary.Malformed = 0
		for i := range opts.Layout.Diagrams {
			m.layoutSummary.Malformed += len(opts.Layout.Diagrams[i].Malformed)
		}
	} else if drawsAny(model) {
		m.layoutSource = streamsSource
		m.layoutSummary = &LayoutSummary{Source: streamsSource, Unsupported: map[string]int{}}
	}
	if m.layoutSummary != nil {
		m.layoutSummary.Dropped = map[string]int{}
	}
	m.prepare()
	for _, root := range model.Roots {
		m.root(root)
	}
	m.libraryNameNotes()
	for _, extra := range m.extras[nil] {
		extra()
	}
	if !m.strict {
		m.planPrivateLayoutAliases()
	}
	m.views(nil)
	m.flushFlows()
	m.placeholderEnds()
	m.uiOnlyAccepts()
	m.unwrittenEvents()
	m.w.fill()
	m.diagrams()
	m.layoutReport()
	m.extensions()
	m.identityNotes()
	m.report.Images = m.imagesWritten
	notation := []byte(m.w.String())
	if m.projectID != "" {
		notation = m.distinctIdentities(notation)
	}
	if opts.Portable {
		notation, m.report.Libraries = inlineLibraries(notation)
	}
	return &Result{Notation: notation, Report: m.report, Results: m.results, Files: m.files}
}

// unwrittenEvents reports the events whose triggers were never written: those
// belong to behaviors that were not, or to initial transitions, which take none.
func (m *migration) unwrittenEvents() {
	var left []*sysmlv1.Element
	for ev := range m.triggered {
		if !m.reported(ev) && !m.isLibrary(ev) {
			left = append(left, ev)
		}
	}
	sort.Slice(left, func(i, j int) bool { return left[i].ID < left[j].ID })
	for _, ev := range left {
		m.add(ev, Unmapped, "", "every trigger referring to the event is dropped: it belongs to a behavior that is not written, or to an initial transition")
	}
}

// flowOutcome gathers what each realizing connector did for one item flow, so
// the flow is reported once however many connectors realize it.
type flowOutcome struct {
	pending int
	written []string
	notes   []string
	// target is the qualified name of the first flow written under a name.
	target string
}

// extensions accounts for the diagrams and other tool-private content the
// reader skipped, so a report never loses them silently.
func (m *migration) extensions() {
	for _, ext := range m.model.Extensions {
		note := "tool-private xmi:Extension content"
		if ext.Extender != "" {
			note += " written by " + ext.Extender
		}
		for _, el := range ext.Elements {
			name := el.Name
			if name == "" {
				name = "<" + el.Type + ">"
			}
			if ext.Owner != nil && ext.Owner.Parent != nil {
				name = qualifiedName(ext.Owner) + "::" + name
			}
			kind := strings.TrimPrefix(el.Type, "uml:")
			m.report.Entries = append(m.report.Entries, Entry{ID: el.ID, Kind: kind, Name: name, Verdict: Skipped, Note: note})
		}
	}
}

// migration holds the state of one run.
type migration struct {
	// inheritances remembers what each untyped property takes from what it redefines or subsets.
	inheritances     map[*sysmlv1.Element]inheritance
	model            *sysmlv1.Model
	report           *Report
	library          *symbols.Index
	librarySemantics *semantics.Model
	// units and measures memoize the library unit of a v1 unit and how a
	// value type is written as a quantity.
	units map[*sysmlv1.Element]resolvedUnit
	// reductions are the library units reduced over base units, by their spelling.
	reductions map[string]reduction
	measures   map[*sysmlv1.Element]measure
	// strict writes only notation a pinned SysML v2 production admits; see
	// Options.Strict.
	strict bool
	// projectID is the project the roots are bound to, "" when identity is not written;
	// identities is the v1 element identifying each v2 declaration, by qualified name.
	projectID  string
	identities map[string]*sysmlv1.Element
	// privateLocals are the variables and loop variables written private in an action body.
	privateLocals map[*sysmlv1.Element]bool
	// statedInline are the inline actions whose own body states their identities, and stating
	// the one whose body is doing so, which the names written there reach.
	statedInline map[*sysmlv1.Element]bool
	stating      *sysmlv1.Element
	// enteredBy are the effects of initial transitions written as the entry action of a body.
	enteredBy map[*sysmlv1.Element]bool
	// identifiedBy is the element each written identity is the xmi:id of.
	// identityRoots lists, in the order met, the roots whose bodies state an identity.
	identityRoots []string
	identifiedBy  map[string]*sysmlv1.Element
	// madeLines holds the annotations written for each id through identityLineOf, in order.
	madeLines map[string][]madeLine
	// identifiedViews is the view each written identity of a diagram is written for.
	identifiedViews map[string]*view
	// gaveWay are the annotations settleOwn dropped, noted once the identities are distinct;
	// takenBack holds why each identity taken back after that was.
	gaveWay   []gaveWay
	takenBack map[string]string
	// besideOwn holds, for each written made id that stands only beside another, that id:
	// its element's own identity, or the made one it is written within.
	besideOwn map[string]string
	// madeBlockIDs counts the sections and blocks of the Documents that make each id.
	madeBlockIDs map[string]int
	// diagramCount is the number of diagrams of each xmi:id; an archive's documents may share one.
	diagramCount map[string]int
	// sourceIDs are the xmi:ids the document writes, and sourceSpaces the id of each that
	// lands in a derived id space, by that space's owner; both are read once, on first use.
	sourceIDs    map[string]bool
	sourceSpaces map[string]string
	// sourceShared are the xmi:ids the source writes more than once, read with sourceIDs.
	sourceShared map[string]bool
	// givesWay are the elements whose own xmi:id, written as an identity, gives way to an
	// xmi:id of the document that would be an id derived under it.
	givesWay map[*sysmlv1.Element]bool
	// alsoDeclared lists the further named declarations written for a v1 element.
	alsoDeclared map[*sysmlv1.Element][]alsoDeclared
	// results index the run configurations' result snapshots.
	results *simresults.Results
	w       *writer
	// names holds the names synthesized for anonymous elements; nodeNames the names
	// activity nodes are written under, fixed by their writer or ahead of it.
	names     map[*sysmlv1.Element]string
	nodeNames map[*sysmlv1.Element]string
	// adjuncts holds what each «AdjunctProperty» stands for, nil for a property that is
	// none; resolvingAdjunct guards asking whether a principal is written from inside the answer.
	adjuncts map[*sysmlv1.Element]*adjunct
	// principalPins holds the pins that are the principal of an «AdjunctProperty», which
	// alone are named from outside their action.
	principalPins    map[*sysmlv1.Element]bool
	resolvingAdjunct map[*sysmlv1.Element]bool
	// adjunctExposed lists, for a principal, the exposed adjunct properties that stand for it.
	adjunctExposed map[*sysmlv1.Element][]*sysmlv1.Element
	// synthesized marks the elements whose written name the migration made up,
	// their source having left them unnamed; see madeUp.
	synthesized map[*sysmlv1.Element]bool
	// declared marks the activity nodes their graph's writer declared as members.
	declared map[*sysmlv1.Element]bool
	// placeholders are the activity nodes written as inert placeholders, and nodeEnds
	// the placements of the relationships ending at activity nodes, judged once all are written.
	placeholders map[*sysmlv1.Element]bool
	nodeEnds     map[*sysmlv1.Element]*placement
	// extras are members other elements contribute to a body.
	extras map[*sysmlv1.Element][]func()
	// conformed lists the viewpoints placed in each view by Conform dependencies.
	conformed map[*sysmlv1.Element][]viewpointConformance
	// viewNames records the simple names imported into each view by its exposures.
	viewNames map[*sysmlv1.Element]map[string]bool
	// viewOf plans each diagram's view; hosted lists the views each body opens with.
	viewOf map[*sysmlv1.Diagram]*view
	hosted map[*sysmlv1.Element][]*view
	// diagramsOf indexes the diagrams each element owns, built on first use.
	diagramsOf map[*sysmlv1.Element][]*sysmlv1.Diagram
	// tableOf plans each table definition's Document beside its diagram's view.
	tableOf map[*sysmlv1.Table]*tableDoc
	// pictureOf memoizes pastedPictures: the pasted images each diagram's stream carries.
	pictureOf map[*sysmlv1.Diagram]*pictures
	// buried memoizes isBuried: whether an ancestor left out of the document takes e with it.
	buried map[*sysmlv1.Element]bool
	// flows lists the item flows each connector realizes.
	flows map[*sysmlv1.Element][]*sysmlv1.Element
	// asFlows marks the connectors written as the item flows they realize alone.
	asFlows map[*sysmlv1.Element]bool
	// flowNames is the name the flow written for each item flow a connector
	// realizes takes in the connector's owner; absent when it stays anonymous.
	flowNames map[*sysmlv1.Element]map[*sysmlv1.Element]string
	// outcomes accumulates each item flow's result over its realizing connectors.
	outcomes map[*sysmlv1.Element]*flowOutcome
	// unplaced records where each Satisfy or Verify was placed, and why not.
	unplaced map[*sysmlv1.Element]*placement
	// taken holds synthesized names reserved in a body, by owner.
	taken map[*sysmlv1.Element]map[string]bool
	// takenBy is the element each taken name was reserved for; nil for none.
	takenBy map[*sysmlv1.Element]map[string]*sysmlv1.Element
	// referenced holds the names a reference written in a body resolves past
	// it by, by scope: a declaration named so there would capture the reference.
	referenced map[*sysmlv1.Element]map[string]bool
	// privateAliases names private members through aliases in their owners' bodies.
	privateAliases        map[*sysmlv1.Element]*privateLayoutAlias
	privateAliasesByOwner map[*sysmlv1.Element][]*privateLayoutAlias
	// privateAliasPlacements records the aliases used by individual view placements.
	privateAliasPlacements map[privateLayoutPlacement]*privateLayoutAlias
	// privateAliasOwners records owners that may need deferred alias declarations.
	privateAliasOwners map[*sysmlv1.Element]bool
	// privateAliasHoles records owners whose deferred alias hole was added.
	privateAliasHoles map[*sysmlv1.Element]bool
	// opened holds the member names of each synthesized declaration being
	// written, outermost first; a reference written inside them avoids those names.
	opened []columnNames
	// regionStates marks regions written as state usages; orthogonal regions
	// name their parallel host, while a wrapped single region has no host name.
	regionStates map[*sysmlv1.Element]string
	parallel     map[*sysmlv1.Element]string
	// exposed notes, for each feature reached from outside its owner (through
	// a connector path, a slot or a redefinition), what reaches it.
	exposed map[*sysmlv1.Element]string
	// scope is the element whose body is being written; nil at the top level.
	scope *sysmlv1.Element
	// methodOf maps each behavior that is the method of an operation to it.
	methodOf map[*sysmlv1.Element]*sysmlv1.Element
	// endNames holds the name a connection def declares each member end under.
	endNames        map[*sysmlv1.Element]string
	associationEnds map[*sysmlv1.Element]*sysmlv1.Element
	// realizes maps a method's parameter to the operation's it stands for.
	realizes map[*sysmlv1.Element]*sysmlv1.Element
	// shadowedParams lists the method parameters an operation's parameter of
	// the same name already covers, which are written nowhere themselves.
	shadowedParams map[*sysmlv1.Element]bool
	// opUsage names, for each operation, the action usage of its owner that performs it.
	opUsage map[*sysmlv1.Element]string
	// asides, when set, collects the notes a declaration's writer emits, so it
	// can place them where the grammar admits a comment: before the declaration.
	asides *[]string
	// deciding holds each opaque behavior whose body is being checked for names
	// it can see, which is written whichever declaration the check picks.
	deciding map[*sysmlv1.Element]bool
	// bounded lists the duration constraints constraining each element.
	bounded map[*sysmlv1.Element][]*sysmlv1.Element
	// senders indexes what posts each signal.
	senders senders
	// allocated lists the suppliers of the «Allocate» dependencies each element is client of.
	allocated map[*sysmlv1.Element][]*sysmlv1.Element
	// triggered holds each event some trigger refers to, which is reported where it is.
	triggered map[*sysmlv1.Element]bool
	// contexts holds, once asked, the context each activity acts on through a
	// parameter; contextNotes says why an activity naming ports of several gets none.
	contexts     map[*sysmlv1.Element]*behaviorContext
	contextNotes map[*sysmlv1.Element]string
	// marked holds, in order, the context parameters spelling marked
	// used, so a refused body can unmark those it marked; see markUsed.
	marked []*bool
	// ownerCtx holds the context a def declares for the object its owner is,
	// which its `this` does not reach.
	ownerCtx map[*sysmlv1.Element]*behaviorContext
	// visiting is the search settling contexts: each activity it has reached and
	// not settled, and the order it reached them in.
	visiting map[*sysmlv1.Element]*contextVisit
	visits   []*sysmlv1.Element
	// invokers lists, for each behavior, the actions, states, transitions and
	// classifiers that run it without owning it, whose object it then acts on.
	invokers map[*sysmlv1.Element][]*sysmlv1.Element
	// connectors lists the user model's connectors, ports its ports, and portSends its
	// send signal actions going out through a port. arrived indexes, from these, the
	// ports each signal arrives at, once a trigger asks.
	connectors []*sysmlv1.Element
	ports      []*sysmlv1.Element
	portSends  []*sysmlv1.Element
	arrived    *arrivals
	// snapshots types each classifier-less instance under a run configuration's
	// result location by what its slots prove it a snapshot of.
	snapshots map[*sysmlv1.Element]snapshotTyping
	// instanceNames indexes the document's classifiers by the default name of
	// their instances, for namesakes; built on first use.
	instanceNames map[string][]*sysmlv1.Element
	// bound gives, while a transition's effect is written, the expression over
	// the accepted signal each of its parameters is bound to.
	bound map[*sysmlv1.Element]string
	// boundNote says what the expressions in bound are, for the report.
	boundNote string
	// keeping is the statement the effect being written ends with, which keeps
	// the accepted signal for the state the transition enters.
	keeping string
	// carrierOf gives each state the signal its entry and do parameters take
	// their values from; carrierNotes says why a state has none.
	carrierOf    map[*sysmlv1.Element]*carrier
	carrierNotes map[*sysmlv1.Element]string
	// unvalued holds the in parameters nothing passes a value to, so a flow
	// out of one is kept as a comment instead of binding an absent value.
	unvalued map[*sysmlv1.Element]bool
	// dryOut holds, per activity, the out parameters no value reaches; see dryOutputs.
	dryOut map[*sysmlv1.Element]map[*sysmlv1.Element]bool
	// admitsNone says, for each parameter and pin declared admitting no value, why
	// a value may fail to reach it while v1 runs the action; see admitAbsent.
	admitsNone map[*sysmlv1.Element]string
	// indexed locates each element's report entry by id, so an element that
	// several writers account for is reported once.
	indexed map[string]int
	// reportEntries locates ID-less elements by source identity.
	reportEntries map[*sysmlv1.Element]int
	// verdicts is each reported element's verdict, kept per element: indexed
	// cannot hold two elements sharing an id, an empty one included.
	verdicts map[*sysmlv1.Element]Verdict
	// pending holds the notes on elements annotated before their report entry exists.
	pending map[*sysmlv1.Element]*pendingNotes
	// resolving marks the ids whose value or documentation a cross-reference
	// is being resolved to, and the comments being written, so a reference
	// that reaches back to one of them ends.
	resolving map[string]bool
	// files are the images written beside the notation by relative path;
	// fileContents deduplicates them by content, imagesWritten counts them.
	files         map[string][]byte
	fileContents  map[string]string
	imagesWritten int
	// userProfiles memoizes which profiles are a user's own; see userProfile.
	userProfiles map[*sysmlv1.Element]bool
	// libraries memoizes ownership classification for this migration only.
	libraries map[*sysmlv1.Element]bool
	// namespacesOf lists the XML namespaces each profile's stereotypes are applied under.
	namespacesOf map[*sysmlv1.Element][]string
	// defsWritten marks the user stereotypes whose metadata def is written so far.
	defsWritten map[*sysmlv1.Element]bool
	// lanes indexes each activity's partitions by the nodes and edges they hold.
	lanes map[*sysmlv1.Element]*lanes
	// routes memoizes, per classifier and target, the chains of composite parts between them.
	routes map[[2]*sysmlv1.Element]partRoute
	// usageOf names, for each activity a lane's object performs, the action
	// usage of the activity's owner that performs it.
	usageOf map[*sysmlv1.Element]string
	// asUsage marks the block-owned behaviors written as action usages of the
	// block, whose bodies run on its objects; see planUsages.
	asUsage map[*sysmlv1.Element]bool
	// allocations are the Allocate dependencies, placed once usages are planned.
	allocations []*sysmlv1.Element
	// pins records how each declared pin is written, for the bodies that name it.
	pins map[*sysmlv1.Element]pinDecl
	// opaque memoizes what each opaque action's body translates to.
	opaque map[*sysmlv1.Element]*opaqueResult
	// libraryClash holds the source name of a top-level declaration renamed
	// because it collided with a standard library root package.
	libraryClash map[*sysmlv1.Element]string
	// clashBySource finds that declaration by its source name, so text copied
	// verbatim can still resolve through it.
	clashBySource map[string]*sysmlv1.Element
	// monteCarlo memoizes the analysis def written beside each block; nil for one without.
	monteCarlo map[*sysmlv1.Element]*monteCarloCase
	// mcRecorded lazily lists the written instances that record an analysis;
	// mcRecordedDone marks the list computed.
	mcRecorded     []*sysmlv1.Element
	mcRecordedDone bool
	// layout is the MTIP export augmenting the migration, nil without one;
	// layoutByID indexes its diagram records by id, diagramIDs the model's
	// diagrams, layoutJoined the records a written view laid out, and
	// layoutSummary the report's layout account, nil when no diagram is drawn either.
	layout        *mtip.Export
	layoutSource  string
	imageBase     *url.URL
	layoutByID    map[string]*mtip.Diagram
	diagramIDs    map[string]bool
	layoutJoined  map[string]bool
	layoutSummary *LayoutSummary
	// shownEdges marks the edges some diagram draws (named so a view can expose them),
	// edgeMembers the member each was written as, routeKinds the routes by kind and reason.
	shownEdges  map[*sysmlv1.Element]bool
	edgeMembers map[*sysmlv1.Element]edgeMember
	// sequenceBindings gives each interaction the bindings of its lifeline usages to
	// the features of its context, written in the context's occurrence usage of it.
	sequenceBindings map[*sysmlv1.Element][]lifelineBinding
	// sequenceParams names the attribute each interaction's in parameter is written as.
	sequenceParams map[*sysmlv1.Element]string
	routeKinds     routeKinds
	// objectives names a test case's objective when a diagram shows a verify
	// it holds, since a member of an anonymous objective cannot be exposed.
	objectives map[*sysmlv1.Element]string
	// rules memoizes how each constraint block's anonymous rule is written.
	rules map[*sysmlv1.Element]ruleForm
	// actors gives each association linking a use case to an actor the actor
	// usage it is written as in the use case's body.
	actors map[*sysmlv1.Element]*actorLink
	// linkedActors are the links to a use case: the actor parameters its body declares.
	linkedActors map[*sysmlv1.Element][]*actorLink
	// defUsages are the usages written in a package, by definition, for the
	// connections joining them; conns the connection written for an association or «Refine».
	defUsages map[*sysmlv1.Element]map[*sysmlv1.Element]*defUsage
	conns     map[*sysmlv1.Element]*defConn
	moreConns map[*sysmlv1.Element][]*defConn
	// framed marks the comments a viewpoint's concernList names, written as its concerns.
	framed map[*sysmlv1.Element]bool
	// concerns records comments named by viewpoint and stakeholder concern lists.
	concerns map[*sysmlv1.Element]*concernInfo
	// concernLists records each viewpoint or stakeholder's resolved concerns.
	concernLists map[*sysmlv1.Element][]*sysmlv1.Element
	// clocks memoizes the names a simulation configuration gives the clock.
	clocks map[string]string
	// observed memoizes, per observation, the durations and time expressions that read it.
	observed map[*sysmlv1.Element][]*sysmlv1.Element
	// regionUsed holds the vertex names each region's body has taken.
	regionUsed map[*sysmlv1.Element]map[string]bool
	// entries holds what enters each region of the machines named so far.
	entries map[*sysmlv1.Element]*regionEntry
	// stateUsed holds the member names each state's body has taken.
	stateUsed map[*sysmlv1.Element]map[string]bool
	// nestedIn names the generated actions an element is written within, outermost first:
	// a state's behavior the strict deferral encoding nests, a node of a part of a loop.
	nestedIn map[*sysmlv1.Element][]string
	// deferralPlans holds how each state's deferrals are written, planned
	// once so the names the encoding nests a behavior under are known early.
	deferralPlans map[*sysmlv1.Element]*deferrals
	// vertexNames gives the v2 name of every vertex a state machine writes.
	vertexNames map[*sysmlv1.Element]string
	// points says how each connection point of a composite state is written.
	points map[*sysmlv1.Element]pointForm
	// stateMachinesUsed marks the packages a member written through the
	// StateMachines library lies in, for the import hole each keeps.
	stateMachinesUsed map[*sysmlv1.Element]bool
	// incoming and outgoing list the transitions into and out of each vertex
	// of the machines named so far.
	incoming, outgoing map[*sysmlv1.Element][]*sysmlv1.Element
	relocated          map[*sysmlv1.Element][]*sysmlv1.Element // transitions written under their common state scope
	relocatedTo        map[*sysmlv1.Element]*sysmlv1.Element   // each transition's writing scope
	// instant names, per state machine, the TimeInstantValue attribute each
	// absolute time event its transitions accept is written as.
	instant map[*sysmlv1.Element]map[*sysmlv1.Element]instantValue
	// self names the object whose features a behavior body reads: `this`, or the
	// subject of a test case while its scenario is written.
	self string
}

// pendingNotes are the notes on an element annotated before it is reported,
// and whether they make its migration an approximation.
type pendingNotes struct {
	notes       []string
	approximate bool
}

// add records e's verdict. An element reported before keeps one entry: the
// weaker verdict, the target that was written, and every distinct note.
func (m *migration) add(e *sysmlv1.Element, v Verdict, target, note string) {
	if p, ok := m.pending[e]; ok {
		delete(m.pending, e)
		for _, n := range p.notes {
			if !strings.Contains(note, n) {
				note = joinNotes(note, n)
			}
		}
		if p.approximate && v == Mapped {
			v = Approximated
		}
	}
	// renamed notes the name e is written under when a sibling's or the library's
	// hides its own; it is noted once however often e is reported.
	var renamed string
	if n, ok := m.names[e]; ok && e.Name != "" && n != e.Name && m.realizes[e] == nil && !m.asUsage[e] {
		if v == Mapped {
			v = Approximated
		}
		renamed = m.renamedNote(e, n)
	}
	if i, ok := m.indexed[e.ID]; ok && e.ID != "" {
		en := &m.report.Entries[i]
		if weaker(v, en.Verdict) {
			en.Verdict = v
		}
		if en.Target == "" {
			en.Target = target
		}
		for _, n := range []string{note, renamed} {
			if n != "" && !strings.Contains(en.Note, n) {
				en.Note = joinNotes(en.Note, n)
			}
		}
		m.verdicts[e] = en.Verdict
		return
	}
	if m.reportEntries == nil {
		m.reportEntries = map[*sysmlv1.Element]int{}
	}
	m.reportEntries[e] = len(m.report.Entries)
	m.indexed[e.ID] = len(m.report.Entries)
	m.report.Entries = append(m.report.Entries, Entry{
		ID: e.ID, Kind: kindOf(e), Name: qualifiedName(e), Target: target, Verdict: v, Note: joinNotes(note, renamed),
	})
	m.verdicts[e] = v
}

// renamedNote words why e is written as n rather than under its own name.
func (m *migration) renamedNote(e *sysmlv1.Element, n string) string {
	if src, clash := m.libraryClash[e]; clash {
		return writtenAs + n + " since a root package named " + src + " would be hidden by the standard library's " + src
	}
	if e.Parent != nil && e.Parent.Type == "Interaction" && occurrenceNames()[e.Name] {
		return writtenAs + n + " since an occurrence inherits a member named " + e.Name
	}
	return writtenAs + n + " since a sibling is also named " + e.Name
}

// weaker reports whether verdict a says less was migrated than b.
func weaker(a, b Verdict) bool {
	rank := func(v Verdict) int {
		switch v {
		case Unmapped:
			return 3
		case Skipped:
			return 2
		case Approximated:
			return 1
		}
		return 0
	}
	return rank(a) > rank(b)
}

// prepare walks the model once ahead of writing: it indexes the item flows
// by realizing connector, names every anonymous feature that is referred to,
// types the run configurations' result snapshots, and then exposes the
// features the connectors and slots that will be written reach.
func (m *migration) prepare() {
	m.reserveElementImportAliases()
	m.planEdges()
	m.prepareConcerns()
	var reachers, configs, laned, associations, behaviors []*sysmlv1.Element
	var links []*actorLink
	var joined []*sysmlv1.Element
	var walk func(e *sysmlv1.Element)
	walk = func(e *sysmlv1.Element) {
		m.distinguish(e)
		m.recordSender(e)
		if e.Parent == nil {
			m.nameRootModel(e)
			m.avoidLibraryRoots(e)
		}
		if simulationConfig(e) != nil {
			configs = append(configs, e)
		}
		switch e.Type {
		case "InformationFlow":
			if cs := m.model.Refs(e, "realizingConnector"); len(cs) > 0 {
				m.outcomes[e] = &flowOutcome{pending: len(cs)}
				for _, c := range cs {
					m.flows[c] = append(m.flows[c], e)
				}
			}
		case "ConnectorEnd":
			for _, role := range []string{"role", "partWithPort"} {
				if r := m.model.Ref(e, role); r != nil {
					m.nameFor(r)
				}
			}
			if nce := stereo(e, "NestedConnectorEnd"); nce != nil {
				for _, id := range nce.IDs("propertyPath") {
					if p := m.model.Lookup(id); p != nil {
						m.nameFor(p)
					}
				}
			}
		case "Connector":
			reachers = append(reachers, e)
			m.connectors = append(m.connectors, e)
		case "InstanceSpecification":
			reachers = append(reachers, e)
		case "SendSignalAction":
			if m.model.Ref(e, "onPort") != nil && m.model.Ref(e, "signal") != nil {
				m.portSends = append(m.portSends, e)
			}
		case "OpaqueExpression":
			// A default, rule or slot value is read in the scope of its owner's owner.
			if e.Parent != nil && e.Parent.Parent != nil {
				m.exposeNamed(e, e.Parent.Parent)
			}
		case "Property", "Port":
			if e.Type == "Port" {
				m.ports = append(m.ports, e)
			}
			for _, r := range m.model.Refs(e, "redefinedProperty") {
				m.expose(r, qualifiedName(e)+" redefines it")
			}
			for _, r := range m.model.Refs(e, "subsettedProperty") {
				m.expose(r, qualifiedName(e)+" subsets it")
			}
			if r, ok := m.shadowed(e); ok {
				m.expose(r, qualifiedName(e)+" redefines it by name")
			}
		case "Dependency", "Abstraction", "Realization", "Usage":
			for _, role := range []string{"client", "supplier"} {
				if r := m.model.Ref(e, role); r != nil && (r.Type == "Property" || r.Type == "Port") {
					m.nameFor(r)
				}
			}
			if has(e, "Refine") {
				joined = append(joined, e)
			}
			if has(e, "Allocate") {
				for _, c := range m.model.Refs(e, "client") {
					m.allocated[c] = append(m.allocated[c], m.model.Refs(e, "supplier")...)
				}
			}
			if has(e, "Allocate") {
				m.allocations = append(m.allocations, e)
			}
			m.placeDependency(e)
		case "Operation":
			behaviors = append(behaviors, e)
			if method := m.model.Ref(e, "method"); method != nil && method.Parent == e.Parent {
				m.methodOf[method] = e
				m.realizeParameters(e, method)
			}
		case "Activity":
			laned = append(laned, e)
			behaviors = append(behaviors, e)
		case "OpaqueBehavior", "FunctionBehavior", "Interaction":
			behaviors = append(behaviors, e)
		case "DurationConstraint":
			for _, c := range m.model.Refs(e, "constrainedElement") {
				m.bounded[c] = append(m.bounded[c], e)
			}
		case "Trigger":
			if ev := m.model.Ref(e, "event"); ev != nil {
				m.triggered[ev] = true
			}
		case "CallBehaviorAction":
			m.invoke(e, "behavior")
		case "CallOperationAction":
			m.invoke(e, "operation")
		case "State":
			m.invoke(e, "entry", "doActivity", "exit")
		case "Transition":
			m.invoke(e, "effect")
		case "Class", "Component", "Node", "Device", "ExecutionEnvironment", "UseCase":
			m.invoke(e, "classifierBehavior")
		case "Association", "AssociationClass":
			associations = append(associations, e)
			for _, end := range m.model.Refs(e, "memberEnd") {
				m.associationEnds[end] = e
			}
			if e.Type == "Association" {
				if link := m.actorLink(e); link != nil {
					links = append(links, link)
				}
			}
		case "Include", "Extend":
			joined = append(joined, e)
		}
		for _, c := range e.Children {
			walk(c)
		}
	}
	for _, r := range m.model.Roots {
		if !m.isLibrary(r) {
			walk(r)
		}
	}
	m.indexSnapshots(configs)
	m.placeActors(links)
	for _, e := range reachers {
		m.exposeReached(e)
	}
	for _, act := range laned {
		m.prepareLanes(act)
	}
	m.admitAbsent(laned)
	m.planUsages(behaviors)
	for n := range m.opaque {
		// Translated before usages were decided; a usage body spells bare.
		if m.inUsageBody(n) {
			delete(m.opaque, n)
		}
	}
	for b := range m.contexts {
		// Settled before usages were decided; under a usage the object's
		// features resolve on this, so no context parameter is taken.
		if m.inUsageBody(b) {
			delete(m.contexts, b)
		}
	}
	// After the usages are decided: no connection end is typed by a behavior written as one.
	m.planAssociations(associations, links)
	m.planConnections(joined)
	for _, d := range m.allocations {
		m.placeAllocation(d)
	}
	m.planViews()
	for _, a := range associations {
		m.nameEnds(a)
	}
}

// avoidLibraryRoots renames a root declaration named like a standard library
// root package: a qualified name starting with that name resolves to the
// library package, which the standard loads first, so a reference into the
// written one would fail. The source name is kept for the report and for the
// LibraryNameAvoided metadata line. It runs for root r after the top level has
// been distinguished, before anything derives names from the old ones.
func (m *migration) avoidLibraryRoots(r *sysmlv1.Element) {
	if m.isLibrary(r) {
		return
	}
	src := m.nameOf(r)
	if src == "" || !m.libraryPackage(src) {
		return
	}
	base := src + " Model"
	if source.IsIdentifier(src) && !source.IsKeyword(src) {
		base = src + "Model"
	}
	fresh := base
	for i := 2; m.nameTaken(nil, fresh) || m.libraryPackage(fresh); i++ {
		fresh = fmt.Sprintf("%s %d", base, i)
	}
	m.names[r], m.libraryClash[r] = fresh, src
	m.clashBySource[src] = r
}

// nameRootModel names an unnamed root Model after the file it comes from, so
// the package written for it has a name a reader can place.
func (m *migration) nameRootModel(r *sysmlv1.Element) {
	if !isRootModel(r) || r.Name != "" || m.isLibrary(r) {
		return
	}
	src := m.report.Source
	base := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = "Model"
	}
	name := base
	for i := 2; m.nameTaken(nil, name); i++ {
		name = fmt.Sprintf("%s%d", base, i)
	}
	m.names[r] = name
}

// libraryNameNotes writes, at the document's top level, one
// LibraryNameAvoided metadata usage per declaration avoidLibraryRoots renamed,
// naming the written declaration and recording the name its source model gave.
func (m *migration) libraryNameNotes() {
	if len(m.libraryClash) == 0 {
		return
	}
	type renamed struct {
		fresh, src string
	}
	var list []renamed
	for e, src := range m.libraryClash {
		switch v, ok := m.verdicts[e]; {
		case !ok, v == Unmapped, v == Skipped:
			// renamed but never written as a declaration: the fresh
			// name would resolve to nothing.
			continue
		}
		list = append(list, renamed{fresh: m.names[e], src: src})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].fresh < list[j].fresh })
	prefix := ""
	if m.shadowsLibrary("MigrationMetadata", nil) {
		prefix = "$::"
	}
	for _, r := range list {
		if m.strict {
			m.w.line(lineComment(writeName(r.fresh) + " is written for " + source.StandardStringText(r.src) + ", a name of the standard library"))
			continue
		}
		m.w.line("metadata " + prefix + "MigrationMetadata::LibraryNameAvoided about " + writeName(r.fresh) +
			" { sourceName = " + source.StandardStringText(r.src) + "; }")
	}
}

// isActionNode reports whether e is an action node of an activity graph, written as a
// member of its graph's body: an action, or a control, buffer or final node declared as one.
func (m *migration) isActionNode(e *sysmlv1.Element) bool {
	if e.Role != "node" || e.Parent == nil {
		return false
	}
	switch nodeKind(e) {
	case nodeAction:
		return true
	case nodeControl, nodeBuffer, nodeFinal:
		return m.declared[e]
	}
	return false
}

// nodeGraph returns the activity or structured node whose graph n is an action node
// of, and the definition the graph is written as the body of; nil for another element.
func (m *migration) nodeGraph(n *sysmlv1.Element) (act, def *sysmlv1.Element) {
	if !m.isActionNode(n) {
		return nil, nil
	}
	act = n.Parent
	switch {
	case isStructured(act):
		return act, act
	case act.Type == "Activity":
		if op := m.methodOf[act]; op != nil {
			return act, op
		}
		return act, act
	}
	return nil, nil
}

// nameNode returns the v2 name of an action node: the one its graph's writer gave
// it, or one fixed ahead of the write that the writer then keeps. "" for another element.
func (m *migration) nameNode(n *sysmlv1.Element) string {
	act, def := m.nodeGraph(n)
	if act == nil {
		return ""
	}
	if name, ok := m.nodeNames[n]; ok {
		return name
	}
	return m.newActivity(act, def).name(n, baseName(n))
}

// exposeReached exposes the features a resolved connector's ends or instance's
// slots refer to, and names a shown connector ahead of its write for documents to name.
func (m *migration) exposeReached(e *sysmlv1.Element) {
	switch e.Type {
	case "Connector":
		if e.Parent == nil {
			return
		}
		ends, note := m.connectorEnds(e, e.Parent)
		if note != "" {
			return
		}
		for _, segs := range ends {
			for _, s := range segs {
				if s.Parent != e.Parent {
					m.expose(s, "connector "+describe(e)+" in "+qualifiedName(e.Parent)+" reaches it")
				}
			}
		}
		if stat, _, _ := m.monteCarloEnd(e); stat != "" {
			return
		}
		_, _, kw, base, _ := m.connectorForm(e, ends)
		if m.flowsAlone(e, ends, kw) {
			m.asFlows[e] = true
			m.nameFlows(e, ends, base)
			return
		}
		if m.nameOf(e) == "" {
			if base = m.edgeName(e, base); base != "" {
				m.names[e] = m.freshName(e.Parent, base)
			}
		}
		m.nameFlows(e, ends, "")
	case "InstanceSpecification":
		for _, slot := range e.Owned("slot") {
			f := m.model.Ref(slot, "definingFeature")
			if _, _, ok := m.slotForm(e, slot, f); ok {
				m.expose(f, "instance "+describe(e)+" has a slot for it")
			}
		}
	}
}

// expose records the first thing found to reach feature f from outside its
// owner, which its v2 declaration must then not hide.
func (m *migration) expose(f *sysmlv1.Element, by string) {
	if _, ok := m.exposed[f]; !ok && !f.IsProxy() {
		m.exposed[f] = by
		if a := m.adjunctOf(f); a != nil && a.apart == "" {
			m.adjunctExposed[a.principal] = append(m.adjunctExposed[a.principal], f)
		}
	}
}

// hasFeature reports whether f is a feature of classifier c, owned or inherited.
func (m *migration) hasFeature(c, f *sysmlv1.Element) bool {
	return f.Parent != nil && (f.Parent == c || m.inherits(c, f.Parent))
}

// slotClassifier returns the classifier instance e is written to be typed by
// (or to subset) that has feature f, or nil: a slot of a classifier the v2
// form omits (a value type beside a block) has no feature to redefine.
func (m *migration) slotClassifier(e, f *sysmlv1.Element) *sysmlv1.Element {
	_, types, subsets, _ := m.instanceKind(e)
	for _, c := range append(types, subsets...) {
		if m.hasFeature(c, f) {
			return c
		}
	}
	return nil
}

// distinguish renames the later of two members of e that share a name, since
// v2 members of one namespace must be distinct while UML allows the clash.
func (m *migration) distinguish(e *sysmlv1.Element) {
	seen := map[string]bool{}
	for _, c := range namespaceMembers(e) {
		// A collapsed adjunct property declares no name beside its principal's.
		if c.Name == "" || m.principalOf(c) != nil {
			continue
		}
		if !seen[c.Name] {
			seen[c.Name] = true
			continue
		}
		m.names[c] = distinct(seen, func(n string) bool { return m.nameTaken(e, n) }, c.Name)
	}
}

// distinct gives a member named name, which a sibling in seen already bears, the
// first `name 2`, `name 3`, … neither seen nor taken, and marks it seen.
func distinct(seen map[string]bool, taken func(string) bool, name string) string {
	fresh := name
	for i := 2; seen[fresh] || taken(fresh); i++ {
		fresh = fmt.Sprintf("%s %d", name, i)
	}
	seen[fresh] = true
	return fresh
}

// namespaceMembers lists the children of e written as members of its v2 body: its
// own, and the named vertices of its one written region, which v2 puts beside them.
// A state's connection points are left to namePoints, which knows which are written.
func namespaceMembers(e *sysmlv1.Element) []*sysmlv1.Element {
	var members []*sysmlv1.Element
	var inline *sysmlv1.Element
	if written := writtenRegions(e); len(written) == 1 {
		inline = written[0]
	}
	for _, c := range e.Children {
		switch {
		case c.Role == "region":
			if c != inline {
				continue
			}
			for _, v := range c.Owned("subvertex") {
				if vertexBase(v) != "" && memberOwner(v) != e {
					members = append(members, v)
				}
			}
			members = append(members, c.Owned("transition")...)
		case c.Role == "connectionPoint" && e.Type == "State":
		case !ownerWritten(c.Role):
			members = append(members, c)
		}
	}
	return members
}

// ownerWritten reports whether a child in role is written by its owner rather
// than as a member of its body; an action's pins are, and it names them apart.
func ownerWritten(role string) bool {
	switch role {
	case "ownedComment", "generalization", "lowerValue", "upperValue", "defaultValue",
		"end", "specification", "type", "general", "annotatedElement",
		"ownedEnd", "memberEnd", "value", "slot", "ownedLiteral", "ownedParameter", "region",
		"argument", "result", "inputValue", "outputValue", "object", "target", "insertAt", "removeAt":
		return true
	}
	return false
}

// foldedInto reports whether e is written within its owner's declaration, as a
// connector's ends are, so that no v2 element stands for it alone.
func (m *migration) foldedInto(e *sysmlv1.Element) bool {
	return e.Parent != nil && ownerWritten(e.Role) && m.written(e.Parent)
}

// root writes a top-level element as a declaration of its own: a Model as the
// package of its name, as the OMG transformation maps it.
func (m *migration) root(e *sysmlv1.Element) {
	m.member(e)
}

// isRootModel reports whether e is a root Model: the package the document's
// content is written in.
func isRootModel(e *sysmlv1.Element) bool {
	return e.Parent == nil && e.Type == "Model"
}

// body writes the members of e's body, in document order, then what other
// elements contribute to it.
func (m *migration) body(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	m.members(e)
	m.w.markMadeUp()
	m.scope = saved
}

// members writes the owned members of e, the current scope, then what other
// elements contribute to its body, then the views of its diagrams.
func (m *migration) members(e *sysmlv1.Element) {
	for _, c := range e.Children {
		m.member(c)
	}
	for _, extra := range m.extras[e] {
		extra()
	}
	m.views(e)
}

// member writes one owned element of the current scope.
func (m *migration) member(e *sysmlv1.Element) {
	if ownerWritten(e.Role) {
		return
	}
	if e.Role == "qualifier" && m.associationEnds[e.Parent] != nil {
		saved := m.scope
		m.scope = e.Parent
		m.feature(e)
		m.scope = saved
		return
	}
	switch e.Role {
	case "profileApplication", "packageImport", "elementImport", "packageMerge":
		m.imports(e)
		return
	case "ownedAttribute":
		m.feature(e)
		return
	case "ownedConnector":
		m.connector(e)
		return
	case "ownedRule":
		m.rule(e)
		return
	case "ownedReception":
		m.reception(e)
		return
	}
	if op := m.methodOf[e]; op != nil {
		m.methodBehavior(e, op)
		return
	}
	switch e.Type {
	case "Dependency", "Abstraction", "Realization", "Usage":
		m.dependency(e)
		return
	case "InformationFlow":
		m.informationFlow(e)
		return
	case "InterfaceRealization":
		m.interfaceRealization(e)
		return
	case "Include":
		m.include(e)
		return
	case "Extend":
		m.extend(e)
		return
	case "ExtensionPoint":
		m.unmapped(e, "v2 has no extension points; an extending use case is written as a connection to the extended one")
		return
	case "Comment":
		// A comment in a non-ownedComment role is still a comment.
		m.comment(e)
		return
	case "SignalEvent", "TimeEvent", "ChangeEvent", "CallEvent", "AnyReceiveEvent":
		m.event(e)
		return
	}
	m.classifier(e)
}

// imports writes package and element imports; profile applications and package merges have no v2 form.
func (m *migration) imports(e *sysmlv1.Element) {
	if e.Type == "ElementImport" {
		m.elementImport(e)
		return
	}
	if e.Type != "PackageImport" {
		m.add(e, Skipped, "", "profile applications and package merges are not written")
		return
	}
	target := m.model.Ref(e, "importedPackage")
	if target == nil || target.IsProxy() || m.isLibrary(target) {
		m.add(e, Skipped, "", "import of a profile or library package")
		return
	}
	// v1 imports are public by default; a bare v2 import is not.
	vis := "public "
	if e.Attrs["visibility"] == "private" {
		vis = privatePrefix
	}
	m.w.line(vis + "import " + m.ref(target, m.scope) + "::*;")
	m.add(e, Mapped, m.v2Name(target), "")
}

// reserveElementImportAliases takes each element import's alias in its namespace before names are planned.
func (m *migration) reserveElementImportAliases() {
	var walk func(*sysmlv1.Element)
	walk = func(e *sysmlv1.Element) {
		if e.Role == "elementImport" && e.Attrs["alias"] != "" {
			m.take(e.Parent, e.Attrs["alias"])
		}
		for _, child := range e.Children {
			walk(child)
		}
	}
	for _, root := range m.model.Roots {
		walk(root)
	}
}

// elementImport writes an element import as an import, or an alias when it names one.
func (m *migration) elementImport(e *sysmlv1.Element) {
	target := m.model.Ref(e, "importedElement")
	if target == nil || target.IsProxy() || m.isLibrary(target) {
		m.add(e, Skipped, "", "import of a proxy, profile or library element")
		return
	}
	if !m.written(target) {
		m.add(e, Skipped, "", "the imported element is not written")
		return
	}
	if m.writtenName(target) == "" {
		m.add(e, Skipped, "", "the imported element is written without a name, so no import or alias can name it")
		return
	}
	name := e.Attrs["alias"]
	if name == "" {
		name = m.writtenName(target)
	}
	if clash, anotherImport := m.elementImportClash(e, name); clash != nil {
		note := "the imported name " + writeName(name) + " clashes with namespace member " + qualifiedName(clash)
		if anotherImport {
			note = "the imported name " + writeName(name) + " clashes with another import of " + writeName(name)
		}
		m.add(e, Skipped, "", note)
		return
	}
	prefix := ""
	if e.Attrs["visibility"] == "private" {
		prefix = privatePrefix
	}
	targetRef := m.memberRef(target, m.scope)
	if e.Attrs["alias"] != "" {
		decl := "alias " + writeName(name) + " for " + targetRef + ";"
		if prefix != "" {
			decl = prefix + decl
		}
		m.w.line(decl)
	} else {
		if prefix == "" {
			prefix = "public "
		}
		m.w.line(prefix + "import " + targetRef + ";")
	}
	m.add(e, Mapped, m.v2Name(target), "")
}

// elementImportClash finds the member or other import of e's namespace that already holds name.
func (m *migration) elementImportClash(e *sysmlv1.Element, name string) (*sysmlv1.Element, bool) {
	if e.Parent == nil {
		return nil, false
	}
	for _, member := range e.Parent.Children {
		if member == e {
			continue
		}
		if member.Role == "elementImport" {
			target := m.model.Ref(member, "importedElement")
			if target == nil || target.IsProxy() || m.isLibrary(target) || !m.written(target) {
				continue
			}
			memberName := member.Attrs["alias"]
			if memberName == "" {
				memberName = m.writtenName(target)
			}
			if memberName == name {
				return member, true
			}
			continue
		}
		if m.nameOf(member) == name {
			return member, false
		}
	}
	return nil, false
}

// classifier writes a package, classifier or other packaged element.
func (m *migration) classifier(e *sysmlv1.Element) {
	cat, note := m.classify(e)
	switch cat {
	case catNone:
		return
	case catLibrary:
		m.add(e, Skipped, "", note)
		return
	case catUnmapped:
		if standard := m.standardCounterpart(e); standard != "" {
			m.add(e, Mapped, standard, "")
			return
		}
		m.unmapped(e, note)
		return
	}
	name := m.nameOf(e)
	if e.Name == "" {
		if cat == catConnectionDef {
			m.association(e)
			return
		}
		name = m.nameFor(e)
		if note == "" {
			note = "the anonymous " + e.Type + " is named " + name
			if isRootModel(e) {
				note = "the Model has no name; the package is named after the file"
			}
		}
	}
	if vis := e.Attrs["visibility"]; vis == "private" || vis == "package" || vis == "protected" {
		// A v2 private member is out of reach of every other package, which v1 tools do not enforce.
		note = joinNotes(note, vis+" visibility is not written: v2 lets nothing outside the package reach a private member")
	}
	verdict := Mapped
	if note != "" {
		verdict = Approximated
	}
	header, n := m.classifierHeader(e, cat, name)
	if m.asUsage[e] {
		header, n = m.usageHeader(e, cat, name)
		note = joinNotes(note, m.usageNote(e))
	}
	if n != "" {
		verdict = Approximated
		note = joinNotes(note, n)
	}
	m.madeUp(e, writeName(name))
	if cat == catSimConfig {
		m.simulationConfig(e, header, note)
		return
	}
	if isRootModel(e) {
		note = joinNotes("written as package "+writeName(name), note)
	}
	m.add(e, verdict, m.v2Name(e), note)
	m.classifierBody(e, cat, header)
	if cat == catPartDef || cat == catOccurrenceDef {
		m.monteCarloAnalysis(e)
	}
}

// classifierHeader builds a classifier declaration with its keyword, name,
// requirement id, view type and generalizations; n notes what the latter omit.
func (m *migration) classifierHeader(e *sysmlv1.Element, cat category, name string) (header string, n string) {
	if cat == catInstance {
		return m.instanceHeader(e, name)
	}
	var b strings.Builder
	if e.Attrs["isAbstract"] == "true" || m.abstractOperation(e) {
		b.WriteString("abstract ")
	}
	b.WriteString(cat.keyword())
	b.WriteByte(' ')
	if cat == catRequirement {
		if id := m.requirementID(e); id != "" {
			b.WriteString("<" + writeName(id) + "> ")
		}
	}
	b.WriteString(writeName(name))
	if cat == catView {
		if viewpoint := m.conformedViewpoints(e); viewpoint != "" {
			b.WriteString(" : " + viewpoint)
		}
	}
	var gens string
	if cat == catMetadataDef {
		gens, n = m.metadataGenerals(e)
	} else {
		gens, n = m.generals(e, cat)
	}
	if gens != "" {
		b.WriteString(" :> " + gens)
	}
	if cat == catConnectionDef {
		n = joinNotes(n, m.dangling(e, "memberEnd"))
	}
	return b.String(), n
}

// classifierBody writes the member block a classifier category carries.
func (m *migration) classifierBody(e *sysmlv1.Element, cat category, header string) {
	switch cat {
	case catConnectionDef:
		m.association(e)
		return
	case catInstance:
		m.w.block(header, func() { m.instanceBody(e) })
		return
	case catVerificationDef:
		m.w.block(header, func() { m.verificationBody(e) })
		return
	case catConstraintDef:
		m.w.block(header, func() { m.constraintBody(e) })
		return
	case catRequirement:
		m.w.block(header, func() { m.requirementBody(e) })
		return
	case catUseCase:
		m.w.block(header, func() { m.useCaseBody(e) })
		return
	case catView:
		m.w.block(header, func() { m.viewBody(e) })
		return
	case catViewpoint:
		m.w.block(header, func() { m.viewpointBody(e) })
		return
	case catMetadataDef:
		m.w.block(header, func() { m.metadataBody(e) })
		return
	case catEnumDef:
		m.w.block(header, func() {
			m.comments(e)
			for _, lit := range e.Owned("ownedLiteral") {
				m.w.line(writeName(m.nameFor(lit)) + ";")
				m.add(lit, Mapped, m.v2Name(lit), "")
			}
			m.stereotypeAnnotations(e)
		})
		return
	}
	if behaviorCategory(cat) || e.Type == "Interaction" {
		m.w.block(header, func() { m.behaviorBody(e, cat) })
		if c := m.contexts[e]; c != nil {
			// Written now: a context parameter can no longer be declared.
			c.evaluated = true
		}
		if e.Type == "Operation" && !m.asUsage[e] {
			m.operationFeature(e)
		}
		return
	}
	m.w.block(header, func() {
		m.body(e)
		m.classifierBehavior(e)
		m.interactionOccurrences(e)
		m.stereotypeAnnotations(e)
	})
}

// generals writes the specializations of a classifier: its generalizations,
// and for a value type the ScalarValues type it derives from.
func (m *migration) generals(e *sysmlv1.Element, cat category) (string, string) {
	var refs []string
	var notes []string
	var measured measure
	if cat == catAttributeDef {
		measured = m.measureOf(e)
	}
	for _, g := range e.Owned("generalization") {
		if measured.own && m.replacedByQuantity(m.model.Ref(g, "general")) {
			continue
		}
		ref, note := m.general(e, g, cat)
		if ref != "" {
			refs = append(refs, ref)
		}
		if note != "" {
			notes = append(notes, note)
		}
	}
	refs = append(refs, m.realizedGenerals(e, refs)...)
	switch {
	case measured.own:
		refs = append(refs, m.libraryRef(m.quantityValueName(measured.value), m.scope))
	case cat == catAttributeDef && len(refs) == 0 && quantity(e):
		refs = append(refs, m.scalarValueRef("Real", m.scope))
		notes = append(notes, "a value type with a unit or quantity kind and no base type "+writtenAsReal)
	}
	if measured.note != "" {
		notes = append(notes, measured.note)
	}
	return strings.Join(refs, ", "), strings.Join(notes, "; ")
}

// general is the specialization one generalization of e is written as, and
// the note on why it is written as it is or not at all.
func (m *migration) general(e, g *sysmlv1.Element, cat category) (ref, note string) {
	target := m.model.Ref(g, "general")
	if target == nil {
		return "", "a generalization refers to nothing in the document"
	}
	if sv := m.scalarValue(target); sv != "" {
		return m.scalarValueRef(sv, m.scope), ""
	}
	if cat == catAttributeDef && m.quantityValueType(target) {
		measured := m.measureOf(target)
		if measured.value == nil {
			return m.scalarValueRef("Real", m.scope), measured.note
		}
		return m.libraryRef(m.quantityValueName(measured.value), m.scope), ""
	}
	if isMonteCarloAnalysis(target) {
		return "", m.monteCarloGeneralization(e)
	}
	if target.IsProxy() || m.isLibrary(target) {
		return "", "generalization of library type " + qualifiedName(target) + isNotWritten
	}
	if cat == catView && m.conforms(g) {
		// The view's body satisfies the viewpoint instead.
		return "", ""
	}
	tc, _ := m.classify(target)
	if tc != cat && !((cat == catPartDef && tc == catOccurrenceDef) || (cat == catOccurrenceDef && tc == catPartDef)) {
		return "", "generalization of " + qualifiedName(target) + " is not written: it becomes a " + tc.keyword() + ", not a " + cat.keyword()
	}
	if m.asUsage[target] {
		if !m.asUsage[e] {
			return "", "generalization of " + qualifiedName(target) + " is not written: it is written as an action usage, which no definition specializes"
		}
		return "", ""
	}
	return m.ref(target, m.scope), ""
}

// dangling notes the references of e in the given roles that resolve to
// nothing in the document; "" when every reference resolves.
func (m *migration) dangling(e *sysmlv1.Element, roles ...string) string {
	var notes []string
	for _, role := range roles {
		if ids := m.model.Unresolved(e, role); len(ids) > 0 {
			notes = append(notes, fmt.Sprintf("%d %s reference(s) resolve to nothing in the document (%s)", len(ids), role, strings.Join(ids, ", ")))
		}
	}
	return strings.Join(notes, "; ")
}

// downgrade marks e's report entry approximated with a further note.
func (m *migration) downgrade(e *sysmlv1.Element, note string) {
	m.annotate(e, note, true)
}

// note adds a further note to e's report entry without changing its verdict.
func (m *migration) note(e *sysmlv1.Element, note string) {
	m.annotate(e, note, false)
}

// annotate adds a note to the report entry of e, approximating its verdict
// when approximate says so; an element not yet reported keeps the note until add reports it.
func (m *migration) annotate(e *sysmlv1.Element, note string, approximate bool) {
	i, ok := m.indexed[e.ID]
	if e.ID == "" {
		i, ok = m.reportEntries[e]
	}
	if !ok {
		p := m.pending[e]
		if p == nil {
			p = &pendingNotes{}
			m.pending[e] = p
		}
		if !slices.Contains(p.notes, note) {
			p.notes = append(p.notes, note)
		}
		p.approximate = p.approximate || approximate
		return
	}
	en := &m.report.Entries[i]
	if approximate && en.Verdict == Mapped {
		en.Verdict = Approximated
	}
	if !strings.Contains(en.Note, note) {
		en.Note = joinNotes(en.Note, note)
	}
}

func joinNotes(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}

// requirementID reads the requirement's id tag in the profile's spelling or
// the capitalized one some tools write, as one line of plain text.
func (m *migration) requirementID(e *sysmlv1.Element) string {
	return strings.Join(strings.Fields(m.proseText(requirementTag(e, "Id", "id", "ID"), e)), " ")
}

func requirementText(e *sysmlv1.Element) string {
	return requirementTag(e, "Text", "text")
}

// requirementTag reads a tag from the applications carrying a standard requirement
// stereotype's meaning; an unrelated stereotype's same-named tag stays with it.
func requirementTag(e *sysmlv1.Element, tags ...string) string {
	for _, s := range e.Stereotypes {
		if !appliesAny(s, requirementStereotypes...) {
			continue
		}
		for _, tag := range tags {
			if v := s.Tag(tag); v != "" {
				return v
			}
		}
	}
	return ""
}

// requirementProperty is the query property standing for a standard requirement
// stereotype's tag f: the id is written as the short name, the text as the doc.
func requirementProperty(f *sysmlv1.Element) string {
	owner := f.HrefOwnerName()
	switch {
	case f.IsProxy() && !isStandardHref(f.Href):
		return ""
	case !f.IsProxy() && (f.Parent == nil || f.Parent.Type != "Stereotype" || !isStandardDefinition(f.Parent)):
		return ""
	case !f.IsProxy():
		owner = f.Parent.Name
	}
	if !slices.Contains(requirementStereotypes, owner) || !requirementTags[f.Name] {
		return ""
	}
	if strings.EqualFold(f.Name, "text") {
		return "documentation"
	}
	return "shortName"
}

func (m *migration) requirementBody(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	text := requirementText(e)
	if text != "" {
		m.w.lines(prefixFirst("doc ", commentLines(m.proseText(text, e))))
	}
	m.writeComments(e, text == "")
	for _, c := range e.Children {
		m.member(c)
	}
	for _, extra := range m.extras[e] {
		extra()
	}
	m.views(e)
	m.stereotypeAnnotations(e)
	m.scope = saved
}

// ruleForm is how a constraint block's anonymous rule is written: the result
// expression when its specification has a v2 form, else the note saying why not.
type ruleForm struct {
	rule, spec *sysmlv1.Element
	expr, note string
	ok         bool
}

// constraintRule resolves, once, the anonymous rule of constraint block e;
// rule is nil when the block has none.
func (m *migration) constraintRule(e *sysmlv1.Element) ruleForm {
	if f, ok := m.rules[e]; ok {
		return f
	}
	var f ruleForm
	for _, c := range e.Children {
		if c.Role == "ownedRule" && c.Name == "" {
			f.rule = c
			break
		}
	}
	if f.rule != nil {
		f.spec = m.model.Ref(f.rule, "specification")
		if f.spec == nil {
			f.spec = firstOwned(f.rule, "specification")
		}
		if f.spec == nil {
			f.note = "the constraint has no specification"
		} else {
			f.expr, f.ok, f.note = m.valueExprAs(f.spec, e, oneOf("Boolean", constraintYields))
		}
	}
	m.rules[e] = f
	return f
}

// constraintBody writes a constraint block: its parameters, then its
// anonymous rule as the result expression.
func (m *migration) constraintBody(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	// A parameter e owns under a general's name takes that position itself; one that
	// feature skips as tool content leaves the position to the restatement.
	seen := make(map[string]bool)
	for _, c := range e.Children {
		if (c.Type == "Property" || c.Type == "Port") && c.Name != "" && toolContent(c) == "" {
			seen[c.Name] = true
		}
	}
	m.restateInheritedConstraintParameters(e, seen)
	f := m.constraintRule(e)
	for _, c := range e.Children {
		if c != f.rule {
			m.member(c)
		}
	}
	for _, extra := range m.extras[e] {
		extra()
	}
	m.views(e)
	m.stereotypeAnnotations(e)
	switch {
	case f.rule == nil:
	case f.spec == nil:
		m.unmapped(f.rule, f.note)
	case f.ok:
		m.w.line(f.expr)
		m.add(f.rule, verdictFor(f.note), m.v2Name(e), f.note)
	default:
		m.unmappedExpr(f.rule, f.spec, f.note)
	}
	m.scope = saved
}

// restateInheritedConstraintParameters redefines the generals' parameters by clause, in their
// kind and order, before e's own: an own parameter would redefine one by position (KerML 8.4.4.6).
func (m *migration) restateInheritedConstraintParameters(e *sysmlv1.Element, seen map[string]bool) {
	for _, g := range e.Owned("generalization") {
		general := m.model.Ref(g, "general")
		if general == nil {
			continue
		}
		m.restateInheritedConstraintParameters(general, seen)
		for _, p := range general.Children {
			if p.Type != "Property" || p.Name == "" || seen[p.Name] || toolContent(p) != "" {
				continue
			}
			kw, prefix, _ := m.featureKeyword(p, catConstraintDef)
			if kw == "constraint" {
				continue
			}
			seen[p.Name] = true
			m.w.line("in " + prefix + kw + " :>> " + writeName(p.Name) + ";")
		}
	}
}

func verdictFor(note string) Verdict {
	if note != "" {
		return Approximated
	}
	return Mapped
}

func firstOwned(e *sysmlv1.Element, role string) *sysmlv1.Element {
	if o := e.Owned(role); len(o) > 0 {
		return o[0]
	}
	return nil
}

// instanceBody writes an instance specification's slots as redefinitions of
// the classifier's features bound to the slot values; the end slots of a link
// are its connected instances, written in the header.
func (m *migration) instanceBody(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	association := m.instanceAssociation(e)
	slots, recorded := m.monteCarloSlots(e, e.Owned("slot"))
	for _, slot := range slots {
		f := m.model.Ref(slot, "definingFeature")
		if association != nil && m.associationEnds[f] == association {
			m.add(slot, Mapped, m.v2Name(e), "")
			continue
		}
		lines, note, ok := m.slotForm(e, slot, f)
		if !ok {
			m.unmapped(slot, note)
			continue
		}
		for _, l := range lines {
			m.w.line(l)
		}
		m.madeUp(f, writeName(m.nameFor(f)))
		m.add(slot, verdictFor(note), m.v2Name(e)+"::"+writeName(m.nameFor(f)), note)
	}
	recorded()
	for _, extra := range m.extras[e] {
		extra()
	}
	m.views(e)
	m.stereotypeAnnotations(e)
	m.scope = saved
}

// instanceHeader declares an instance specification as a usage of the kind
// its classifiers give it, typed by the definitions among them and subsetting
// the usages; a link, as a connection joining the instances its ends hold.
func (m *migration) instanceHeader(e *sysmlv1.Element, name string) (header, note string) {
	if association := m.instanceAssociation(e); association != nil {
		return m.linkHeader(e, association, name)
	}
	kind, types, subsets, _ := m.instanceKind(e)
	header = kind.usageKeyword() + " " + writeName(name)
	if len(types) > 0 {
		header += " : " + m.refList(types)
	}
	if len(subsets) > 0 {
		header += " :> " + m.refList(subsets)
	}
	return header, m.dangling(e, "classifier")
}

// refList joins references to the elements from the current scope.
func (m *migration) refList(elements []*sysmlv1.Element) string {
	refs := make([]string, len(elements))
	for i, c := range elements {
		refs[i] = m.ref(c, m.scope)
	}
	return strings.Join(refs, ", ")
}

// linkHeader declares a link as a connection joining the instances its end
// slots hold, typed by its association's connection def when there is one.
func (m *migration) linkHeader(e, association *sysmlv1.Element, name string) (header, note string) {
	ends, _, _ := m.linkEnds(e, association)
	header = "connection " + writeName(name)
	if m.associationAsConnectionDef(association) {
		header += " : " + m.ref(association, m.scope)
	}
	header += " connect " + m.ref(ends[0], e) + " to " + m.ref(ends[1], e)
	return header, m.dangling(e, "classifier")
}

// untypedLinkNote says why a link of the association is an untyped
// connection: the association is written as no connection def; "" when it is.
func (m *migration) untypedLinkNote(association *sysmlv1.Element) string {
	switch {
	case m.associationAsConnectionDef(association):
		return ""
	case m.actors[association] != nil:
		return "the link is written as an untyped connection: its association is written as a connection between the actor and the use case, so there is no connection def to type it by"
	}
	return "the link is written as an untyped connection: its association is written as its member-end properties, so there is no connection def to type it by"
}

// linkEnds resolves the two instances a link joins, one per member end of its
// association in order; ok is false, and note says why, when it joins no two.
func (m *migration) linkEnds(e, association *sysmlv1.Element) (ends []*sysmlv1.Element, note string, ok bool) {
	memberEnds := m.model.Refs(association, "memberEnd")
	if len(memberEnds) != 2 {
		return nil, "the link's association has " + strconv.Itoa(len(memberEnds)) + " member ends in the document, and a connection joins two", false
	}
	for _, end := range memberEnds {
		var slot *sysmlv1.Element
		for _, s := range e.Owned("slot") {
			if m.model.Ref(s, "definingFeature") == end {
				slot = s
				break
			}
		}
		if slot == nil {
			return nil, "the link holds no slot of the association end " + describe(end) + ", so it joins nothing there", false
		}
		inst, why, ok := m.linkEnd(slot, end)
		if !ok {
			return nil, why, false
		}
		ends = append(ends, inst)
	}
	return ends, "", true
}

// linkEnd resolves the instance an association-end slot of a link holds, or
// says why the slot holds no instance a connection can join.
func (m *migration) linkEnd(slot, end *sysmlv1.Element) (inst *sysmlv1.Element, note string, ok bool) {
	values := slot.Owned("value")
	if len(values) != 1 || values[0].Type != "InstanceValue" {
		return nil, "the association-end slot must hold one instance value", false
	}
	inst = m.model.Ref(values[0], "instance")
	if inst == nil {
		return nil, "the association-end slot's value names no instance", false
	}
	if inst.Type != "InstanceSpecification" || inst.IsProxy() {
		return nil, "the association-end slot's value is not a migrated instance specification", false
	}
	if cat, why := m.classify(inst); cat != catInstance || !m.written(inst) {
		return nil, "the association-end slot's value " + describe(inst) + " is not written as a usage: " + why, false
	}
	if endType := m.model.Ref(end, "type"); endType != nil {
		_, types, subsets, _ := m.instanceKind(inst)
		if !m.instanceOf(append(types, subsets...), endType) {
			return nil, "the association-end slot's value " + describe(inst) + " is not an instance of " + qualifiedName(endType), false
		}
	}
	return inst, "", true
}

// slotForm resolves a slot of instance e, of defining feature f, into the v2
// lines that write it and the notes on them; ok is false, and note says why,
// when it has no v2 form.
func (m *migration) slotForm(e, slot, f *sysmlv1.Element) (lines []string, note string, ok bool) {
	if f == nil || f.IsProxy() {
		return nil, "the slot's defining feature is not in the document", false
	}
	if m.slotClassifier(e, f) == nil {
		return nil, "the slot's defining feature " + qualifiedName(f) + " is not a feature of any classifier the instance is written to be typed by", false
	}
	owner := m.classifyParent(f)
	kw, prefix, _ := m.featureKeyword(f, owner)
	dir, _ := m.featureDirection(f, owner, kw)
	if kw == "attribute" {
		return m.valueSlot(e, slot, f, dir)
	}
	return m.instanceSlot(e, slot, f, kw, prefix)
}

// valueSlot resolves a slot of a value property into a redefinition bound to
// its values, with the direction the feature has.
func (m *migration) valueSlot(e, slot, f *sysmlv1.Element, dir string) ([]string, string, bool) {
	var vals []string
	var notes []string
	for _, v := range slot.Owned("value") {
		if inst := m.model.Ref(v, "instance"); v.Type == "InstanceValue" && inst != nil && inst.Type == "InstanceSpecification" {
			if kind, _, _, _ := m.instanceKind(inst); kind != catNone && kind.usageKeyword() != "attribute" {
				return nil, slotValueSubject + describe(inst) + isWrittenAs + kwArticle(kind.usageKeyword()) + ", which cannot be the value of an attribute", false
			}
		}
		expr, ok, note := m.featureValue(v, f, e)
		if !ok {
			return nil, note, false
		}
		vals = append(vals, expr)
		if note != "" {
			notes = append(notes, note)
		}
	}
	if conflict := m.slotConflict(f, vals); conflict != "" {
		return nil, conflict + valuesNote(vals), false
	}
	value := ""
	switch len(vals) {
	case 0:
	case 1:
		value = " = " + vals[0]
	default:
		value = " = (" + strings.Join(vals, ", ") + ")"
	}
	line := dir + "attribute :>> " + writeName(m.nameFor(f)) + value + ";"
	return []string{line}, strings.Join(notes, "; "), true
}

// instanceSlot resolves a slot holding instances into a redefinition of the
// feature bound to the usages the instances are written as.
func (m *migration) instanceSlot(e, slot, f *sysmlv1.Element, kw, prefix string) ([]string, string, bool) {
	types := m.effectiveTypes(f)
	var refs []string
	for _, v := range slot.Owned("value") {
		if v.Type != "InstanceValue" {
			return nil, article(kw) + kw + " holds instances; the slot's value is a " + v.Type, false
		}
		inst := m.model.Ref(v, "instance")
		switch {
		case inst == nil:
			return nil, slotValueSubject + "names no instance", false
		case inst.Type == "EnumerationLiteral" && (kw == "constraint" || kw == "requirement"):
			return nil, "the slot of " + kw + " " + f.Name + " holds the literal " + qualifiedName(inst) + ", the run's verdict on the " + kw + " rather than an instance of its type; a usage has no slot for a verdict", false
		case inst.IsProxy():
			return nil, slotValueSubject + qualifiedName(inst) + " is outside the document, so no usage of it can be the value of " + f.Name, false
		}
		if cat, note := m.classify(inst); cat != catInstance || !m.written(inst) {
			return nil, slotValueSubject + describe(inst) + " is not written as a usage: " + note, false
		}
		kind, instTypes, subsets, _ := m.instanceKind(inst)
		if !instanceFits(kind, kw) {
			return nil, slotValueSubject + describe(inst) + isWrittenAs + kwArticle(kind.usageKeyword()) + ", which cannot be the value of " + article(kw) + kw, false
		}
		// A property with no type, its own or inherited, takes any instance of its kind.
		for _, t := range types {
			if !m.instanceOf(append(instTypes, subsets...), t) {
				return nil, slotValueSubject + describe(inst) + " is not an instance of " + qualifiedName(t) + ", the type of " + f.Name, false
			}
		}
		refs = append(refs, m.ref(inst, e))
	}
	if conflict := m.slotConflict(f, refs); conflict != "" {
		return nil, conflict + valuesNote(refs), false
	}
	var value string
	switch len(refs) {
	case 0:
		return nil, "the slot holds no value", false
	case 1:
		value = refs[0]
	default:
		value = "(" + strings.Join(refs, ", ") + ")"
	}
	return []string{prefix + kw + " :>> " + writeName(m.nameFor(f)) + " = " + value + ";"}, "", true
}

// effectiveTypes are the types a property's usage must conform to: its own,
// else those of every written property it redefines, subsets or shadows by name.
func (m *migration) effectiveTypes(f *sysmlv1.Element) []*sysmlv1.Element {
	var types []*sysmlv1.Element
	seen := map[*sysmlv1.Element]bool{}
	var walk func(*sysmlv1.Element)
	walk = func(p *sysmlv1.Element) {
		if p == nil || seen[p] {
			return
		}
		seen[p] = true
		if t := m.model.Ref(p, "type"); t != nil {
			if !seen[t] {
				seen[t] = true
				types = append(types, t)
			}
			return
		}
		for _, role := range []string{"redefinedProperty", "subsettedProperty"} {
			for _, r := range m.model.Refs(p, role) {
				if m.written(r) {
					walk(r)
				}
			}
		}
		if r, redefinable := m.shadowed(p); redefinable {
			walk(r)
		}
	}
	walk(f)
	return types
}

// article is the indefinite article before a word: "an item", "a part".
func article(word string) string {
	return diag.IndefiniteArticle(word) + " "
}

// instanceOf reports whether an instance written to specialize the
// classifiers is an instance of t: one of them is t or specializes it.
func (m *migration) instanceOf(classifiers []*sysmlv1.Element, t *sysmlv1.Element) bool {
	for _, c := range classifiers {
		if c == t || m.inherits(c, t) {
			return true
		}
	}
	return false
}

// slotConflict notes how slot values contradict their feature: a count outside
// its multiplicity or a repeat on a feature written unique. v2 rejects both.
func (m *migration) slotConflict(f *sysmlv1.Element, vals []string) string {
	n := len(vals)
	lower, upper, ok := bounds(f)
	if ok && (n < lower || (upper >= 0 && n > upper)) {
		return fmt.Sprintf("the slot holds %d value(s) for a feature of multiplicity %s", n, boundsText(lower, upper))
	}
	if dup := repeated(vals); dup != "" && m.featureWrittenUnique(f, map[*sysmlv1.Element]bool{}) {
		return "the slot repeats the value " + dup + " on a unique feature"
	}
	return ""
}

// valuesNote lists a slot's values after a conflict note; nothing for none.
func valuesNote(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return "; its values are " + strings.Join(vals, ", ")
}

// bounds returns a property's multiplicity as numbers, upper -1 for unbounded;
// ok is false when a bound is not a literal number.
func bounds(p *sysmlv1.Element) (lower, upper int, ok bool) {
	lower, upper = 1, 1
	var err error
	if lv := firstOwned(p, "lowerValue"); lv != nil {
		if lower, err = strconv.Atoi(boundValue(lv)); err != nil {
			return 0, 0, false
		}
	}
	if uv := firstOwned(p, "upperValue"); uv != nil {
		if uv.Attrs["value"] == "*" {
			upper = -1
		} else if upper, err = strconv.Atoi(boundValue(uv)); err != nil {
			return 0, 0, false
		}
	}
	return lower, upper, true
}

// boundValue reads a multiplicity bound; UML reads an omitted value as 0.
func boundValue(b *sysmlv1.Element) string {
	if v := b.Attrs["value"]; v != "" {
		return v
	}
	return "0"
}

func boundsText(lower, upper int) string {
	if upper < 0 {
		return fmt.Sprintf("%d..*", lower)
	}
	if lower == upper {
		return strconv.Itoa(lower)
	}
	return fmt.Sprintf("%d..%d", lower, upper)
}

// repeated returns the first value written more than once, or "". Numbers
// compare by value, so 1 and 1.0 repeat; anything else by its text.
func repeated(vals []string) string {
	seen := map[string]bool{}
	for _, v := range vals {
		key := v
		if r, ok := new(big.Rat).SetString(v); ok && decimal(v) {
			key = "number " + r.RatString()
		}
		if seen[key] {
			return v
		}
		seen[key] = true
	}
	return ""
}

// verificationBody writes a test case: the requirements it verifies form its
// objective; an interaction's scenario runs on its subject, the interaction's context.
func (m *migration) verificationBody(e *sysmlv1.Element) {
	saved := m.scope
	m.scope = e
	m.comments(e)
	if extras := m.extras[e]; len(extras) > 0 {
		decl := "objective"
		if name := m.objectives[e]; name != "" {
			decl += " " + writeName(name)
			m.w.madeUp(writeName(name))
		}
		m.w.block(decl, func() {
			for _, extra := range extras {
				extra()
			}
		})
	}
	if e.Type == "Interaction" {
		subject := m.subjectName(e)
		if s, note := m.scenario(e, subject); note == "" {
			m.w.line("subject " + writeName(subject) + m.typing(s.context) + m.ref(s.context, e) + ";")
			m.parameters(e, e)
			s.writeSequence()
		}
	}
	m.views(e)
	m.stereotypeAnnotations(e)
	m.w.markMadeUp()
	m.scope = saved
}

// subjectName names the subject of a test case written from an interaction:
// `context`, the interaction's context block, unless a member of the case takes the name.
func (m *migration) subjectName(e *sysmlv1.Element) string {
	used := map[string]bool{"start": true, "done": true}
	for _, c := range e.Children {
		if n := m.nameOf(c); n != "" {
			used[n] = true
		}
	}
	return freshIn(used, "context")
}

// associationAsConnectionDef reports whether e is written as a connection def:
// every association and association block is, except the anonymous association
// of an actor, which is the connection between the actor and what it uses.
func (m *migration) associationAsConnectionDef(e *sysmlv1.Element) bool {
	switch e.Type {
	case "AssociationClass":
		return true
	case "Association":
		if m.backedProperty(e) != nil {
			return false
		}
		return e.Name != "" || m.actors[e] == nil
	}
	return false
}

// backedProperty is the value property or constraint parameter the anonymous
// association e only backs (its other end typed by the owner), or nil.
func (m *migration) backedProperty(e *sysmlv1.Element) *sysmlv1.Element {
	if e.Type != "Association" || e.Name != "" || len(e.Stereotypes) > 0 {
		return nil
	}
	ends := m.model.Refs(e, "memberEnd")
	if len(ends) != 2 {
		return nil
	}
	for _, c := range e.Children {
		if c.Role != "ownedEnd" || !slices.Contains(ends, c) || len(c.Children) > 0 {
			return nil
		}
	}
	for i, prop := range ends {
		own := ends[1-i]
		owner := prop.Parent
		if prop.Role != "ownedAttribute" || owner == nil || own.Parent != e || m.model.Ref(own, "type") != owner ||
			toolContent(prop) != "" || !m.written(prop) {
			continue
		}
		t := m.model.Ref(prop, "type")
		if t == nil || !m.valueType(t) {
			continue
		}
		cat, _ := m.classify(owner)
		if kw, _, _ := m.featureKeyword(prop, cat); kw == "attribute" {
			return prop
		}
	}
	return nil
}

// valueType reports whether t is a type whose instances are values: a library
// scalar, a value type or an enumeration.
func (m *migration) valueType(t *sysmlv1.Element) bool {
	if m.scalarValue(t) != "" {
		return true
	}
	cat, _ := m.classify(t)
	return cat == catAttributeDef || cat == catEnumDef
}

// association writes an association or association block as a connection def
// with its member ends (associationEnd), and reports the connection
// planAssociations wrote as its one usage.
func (m *migration) association(e *sysmlv1.Element) {
	ends := m.model.Refs(e, "memberEnd")
	if prop := m.backedProperty(e); prop != nil {
		backs := "the association only backs " + qualifiedName(prop) + ", which is written as a feature"
		m.add(e, Skipped, "", backs)
		for _, end := range ends {
			if end.Parent == e {
				m.add(end, Skipped, "", "the end types the owner of "+qualifiedName(prop)+"; "+backs)
			}
		}
		return
	}
	name := m.nameOf(e)
	link := m.actors[e]
	if e.Name == "" {
		missing := m.dangling(e, "memberEnd")
		if link != nil {
			if link.conn == nil {
				m.add(e, Unmapped, "", joinNotes("the anonymous association to the actor is in no package a connection between the actor and the use case can be written in", missing))
				return
			}
			m.add(e, Mapped, link.conn.target(m), joinNotes("the anonymous association to the actor is written as a connection between the actor and the use case", missing))
			return
		}
		name = m.nameFor(e)
		m.add(e, Approximated, m.v2Name(e), joinNotes("the anonymous "+e.Type+" is written as connection def "+name, missing))
	}
	if link != nil && link.conn != nil {
		m.add(e, Mapped, m.v2Name(e), "the association's one usage is the connection "+link.conn.name+" joining the actor and the use case "+m.v2Name(link.useCase))
	}
	if link == nil {
		m.reportAssociationUsage(e, ends)
	}
	header := "connection def " + writeName(name)
	if gens, _ := m.generals(e, catConnectionDef); gens != "" {
		header += " :> " + gens
	}
	m.w.block(header, func() {
		saved := m.scope
		m.scope = e
		m.comments(e)
		for _, end := range ends {
			m.associationEnd(e, end)
		}
		for _, c := range e.Children {
			if c.Role != "ownedEnd" {
				m.member(c)
			}
		}
		for _, extra := range m.extras[e] {
			extra()
		}
		m.views(e)
		m.stereotypeAnnotations(e)
		m.w.markMadeUp()
		m.scope = saved
	})
	m.madeUp(e, writeName(name))
}

// nameEnds settles the names the connection def written for association e
// declares its ends under: each past the ends before it, and one a classifier
// owns past the def's members too. An owned end renamed is referred to by the new name.
func (m *migration) nameEnds(e *sysmlv1.Element) {
	if !m.written(e) {
		return
	}
	used := map[string]bool{}
	for _, end := range m.model.Refs(e, "memberEnd") {
		name := m.nameOf(end)
		if name == "" && m.model.Ref(end, "type") != nil {
			name = m.nameFor(end)
		}
		clash := func(n string) bool { return used[n] || (end.Parent != e && m.nameTaken(e, n)) }
		for base, i := name, 2; name != "" && clash(name); i++ {
			name = fmt.Sprintf("%s%d", base, i)
		}
		if was := m.nameOf(end); was != "" && name != was {
			m.downgrade(e, "end "+was+isWrittenAs+name+" so the ends and members stay distinct")
			if end.Parent == e {
				m.names[end] = name
			}
		}
		used[name] = true
		m.endNames[end] = name
		if end.Parent != e && name != "" {
			// The def declares the end, so a reference from inside it to a type
			// named like the end is qualified past it.
			m.take(e, name)
		}
	}
}

// associationEnd writes one member end of a connection def under the name
// nameEnds settled for it.
func (m *migration) associationEnd(e, end *sysmlv1.Element) {
	t := m.model.Ref(end, "type")
	typ, tnote := m.typeRef(t, e)
	if t != nil && m.nestedAction(t) {
		typ, tnote = "", "type "+qualifiedName(t)+" is written as an action usage inside its owner, which no end outside it can be typed by or subset, and is not written"
	}
	endName := m.endNames[end]
	decl := "end"
	opp, crossNote := m.crossedProperty(e, end, typ)
	cross := ""
	if opp != nil {
		cross = writeName(m.endNames[opp]) + "." + writeName(m.nameOf(end))
	}
	mnote := ""
	if cross == "" {
		// The end's multiplicity is the cross multiplicity, how many of its
		// type one of the opposite type is linked to; a crossed end takes it
		// from the property.
		var mult string
		mult, mnote = m.multiplicity(end)
		if ordering := collection(end, false); ordering != "" {
			if mult == "" {
				mult = "[1]"
			}
			mult += ordering
		}
		if mult != "" {
			// A cross multiplicity precedes the end's kind, which it needs spelt.
			decl += " " + mult + " ref"
		}
	}
	if endName != "" {
		decl += " " + writeName(endName)
	}
	if typ != "" {
		decl += m.typing(t) + typ
	}
	if cross != "" {
		decl += " crosses " + cross
	}
	decl += ";"
	tnote = joinNotes(tnote, mnote)
	if crossNote != "" {
		m.downgrade(e, crossNote)
	}
	qualifiers := end.Owned("qualifier")
	if cross != "" {
		// The end inherits them through the property it crosses.
		qualifiers = nil
	}
	if len(qualifiers) == 0 {
		m.w.line(decl)
	} else {
		m.w.block(strings.TrimSuffix(decl, ";"), func() {
			for _, qualifier := range qualifiers {
				m.feature(qualifier)
			}
		})
	}
	m.madeUp(end, writeName(endName))
	if end.Parent != e && endName != "" {
		// The classifier's property takes the xmi:id; the def's end for it is made of it.
		m.declaresBeside(end, e, writeName(endName), "end")
	}
	if end.Parent == e {
		m.add(end, verdictFor(tnote), m.v2Name(e)+"::"+writeName(endName), tnote)
	}
}

// crossedProperty is the opposite end through which the end of a connection
// def crosses its property, or nil and the reason it crosses none. A member end a class owns is written as that
// class's property; the def's end for it crosses the property through the
// opposite end (`end wheels : Wheel crosses car.wheels;`), the mapping's
// end-to-subsetted-feature chain, which is sound only for a binary association
// whose both ends are typed by written definitions and whose property is
// written in the opposite end's type. An end the association owns is no
// property, so it crosses nothing and carries its multiplicity itself.
func (m *migration) crossedProperty(e, end *sysmlv1.Element, typ string) (opp *sysmlv1.Element, note string) {
	if end.Parent == e {
		return nil, ""
	}
	ends := m.model.Refs(e, "memberEnd")
	label := "end " + writeName(m.endNames[end]) + " crosses no property: "
	if len(ends) != 2 {
		return nil, label + "the association has " + strconv.Itoa(len(ends)) + " ends"
	}
	opp = ends[0]
	if opp == end {
		opp = ends[1]
	}
	if typ == "" {
		return nil, label + "the end's type is not written"
	}
	if t := m.model.Ref(end, "type"); strings.TrimSpace(m.typing(t)) != ":" {
		return nil, label + "its type " + qualifiedName(t) + " is written as a usage, not a definition, so the property's type and the end's cannot be the same"
	}
	ot := m.model.Ref(opp, "type")
	if ot == nil {
		return nil, label + "the opposite end is untyped, so the property cannot be reached through it"
	}
	if oref, _ := m.typeRef(ot, e); oref == "" {
		return nil, label + "the opposite end's type " + qualifiedName(ot) + isNotWritten
	}
	if end.Parent != ot {
		return nil, label + "the end property is owned by " + qualifiedName(end.Parent) + ", not by the opposite end's type " + qualifiedName(ot)
	}
	if end.Type != "Property" || !m.written(end) || toolContent(end) != "" {
		return nil, label + "the end property is not written as a feature of " + qualifiedName(ot)
	}
	if within := m.adjunctNestedIn(end); within != nil {
		return nil, label + "the end property is the usage of its «AdjunctProperty» principal, which is nested in " + describe(within) + " of " + qualifiedName(ot) + ", and a cross chains through the opposite end alone"
	}
	return opp, ""
}

// reportAssociationUsage notes on a connection def's entry the connection
// planAssociations wrote as its one usage, or why none could be.
func (m *migration) reportAssociationUsage(e *sysmlv1.Element, ends []*sysmlv1.Element) {
	if c := m.conns[e]; c != nil {
		m.note(e, "its one usage is the connection "+c.name+" joining "+c.from.name+" and "+c.to.name)
		return
	}
	why := "no connection usage joins usages of its end types: "
	switch {
	case len(ends) != 2:
		why += "the association has " + strconv.Itoa(len(ends)) + " ends"
	default:
		for _, end := range ends {
			t := m.model.Ref(end, "type")
			switch {
			case t == nil:
				why += "end " + writeName(m.endNames[end]) + " is untyped"
			case m.usageKeyword(t) == "":
				why += "no usage can be written of " + qualifiedName(t)
			default:
				continue
			}
			m.downgrade(e, why)
			return
		}
		why += "no package holds both ends"
	}
	m.downgrade(e, why)
}

// featureKeyword decides the v2 usage keyword of a v1 property from its type
// and aggregation, given the category of its owner; prefix is `ref ` or empty.
func (m *migration) featureKeyword(p *sysmlv1.Element, owner category) (keyword, prefix, note string) {
	t := m.model.Ref(p, "type")
	if owner == catConstraintDef {
		// A constraint block's properties are its parameters, whichever metaclass
		// a tool stores them as: a value, or a reference to what it constrains.
		if t == nil {
			return "attribute", "", ""
		}
		switch kw, note := m.typeKeyword(t); kw {
		case "part", "occurrence", "item":
			return kw, "ref ", note
		default:
			return kw, "", note
		}
	}
	if p.Type == "Port" {
		return "port", "", ""
	}
	if t == nil {
		return m.untypedKeyword(p)
	}
	if owner == catUseCase && t.Type == "Actor" && m.written(t) {
		return "actor", "", ""
	}
	kw, note := m.typeKeyword(t)
	switch kw {
	case "item":
		switch {
		case owner == catPortDef, p.Attrs["aggregation"] == "composite":
			return "item", "", note
		case p.Attrs["aggregation"] == "shared":
			return "item", "ref ", joinNotes(note, "shared aggregation is written as a reference item")
		}
		return "item", "ref ", note
	case "part":
		if owner == catPortDef {
			return "item", "", note
		}
		switch p.Attrs["aggregation"] {
		case "composite":
			return "part", "", note
		case "shared":
			return "part", "ref ", joinNotes(note, "shared aggregation is written as a reference part")
		}
		return "part", "ref ", note
	case "occurrence":
		if owner == catPortDef || p.Attrs["aggregation"] != "composite" {
			return "occurrence", "ref ", note
		}
		return "occurrence", "", note
	case "action", "state", "calc", "use case":
		// A property typed by a behavior holds a performance; only a perform
		// or exhibit usage runs one, so the property is a reference.
		return kw, "ref ", joinNotes(note, "a property typed by a behavior is written as a reference "+kw+" usage")
	case "view", "viewpoint":
		if p.Attrs["aggregation"] == "composite" {
			return kw, "", note
		}
		return kw, "ref ", note
	}
	return kw, "", note
}

// untypedKeyword is the usage an untyped property is written as: the kind its
// tool's marker gives it, a ref when its default is an instance, else a part
// when composite and an attribute otherwise.
func (m *migration) untypedKeyword(p *sysmlv1.Element) (keyword, prefix, note string) {
	if kind := m.markedPropertyKind(p); kind != "" {
		return kind, "", ""
	}
	if m.defaultInstance(p) != nil {
		return "ref", "", ""
	}
	if p.Attrs["aggregation"] == "composite" {
		return "part", "", "the untyped composite property is written as a part"
	}
	return "attribute", "", "the untyped property is written as an attribute"
}

// typeKeyword is the usage keyword a property takes from its type alone,
// before its owner and aggregation weigh in.
func (m *migration) typeKeyword(t *sysmlv1.Element) (keyword, note string) {
	if m.scalarValue(t) != "" || m.quantityValueType(t) {
		return "attribute", ""
	}
	tc, _ := m.classify(t)
	switch tc {
	case catAttributeDef, catEnumDef:
		return "attribute", ""
	case catOccurrenceDef:
		return "occurrence", ""
	case catItemDef:
		return "item", ""
	case catConstraintDef:
		return "constraint", ""
	case catPortDef:
		// Only a port is typed by a port def, in an interface block as anywhere.
		if t.Type == "Interface" {
			return "port", ""
		}
		return "port", "a property typed by an interface block is written as a port"
	case catRequirement:
		return "requirement", ""
	case catActionDef:
		return "action", ""
	case catStateDef:
		return "state", ""
	case catCalcDef:
		return "calc", ""
	case catUseCase:
		return "use case", ""
	case catActor:
		return "part", ""
	case catView:
		return "view", ""
	case catViewpoint:
		return "view", ""
	case catNone, catLibrary:
		return "attribute", "typed by library element " + t.Name + " with no known v2 counterpart"
	case catUnmapped:
		return "ref", "typed by " + qualifiedName(t) + ", which is not migrated"
	}
	return "part", ""
}

// featureDirection is the direction a feature is written with: a constraint
// parameter is `in`, a port and a flow property carry their own.
func (m *migration) featureDirection(p *sysmlv1.Element, owner category, kw string) (dir, note string) {
	switch {
	case owner == catConstraintDef && kw != "constraint":
		return "in ", ""
	case p.Type == "Port":
		return portDirection(p)
	case owner == catPortDef:
		if fp := stereo(p, "FlowProperty"); fp != nil {
			switch fp.Tag("direction") {
			case "in":
				return "in ", ""
			case "out":
				return "out ", ""
			case "inout":
				return "inout ", ""
			}
		}
	}
	return "", ""
}

// feature writes a property or port of the current scope.
func (m *migration) feature(p *sysmlv1.Element) {
	if reason := toolContent(p); reason != "" {
		m.add(p, Skipped, "", reason)
		return
	}
	if m.adjunctFeature(p) {
		return
	}
	ownerCat, _ := m.classify(m.scope)
	kw, prefix, note := m.featureKeyword(p, ownerCat)
	t := m.model.Ref(p, "type")
	typ, tnote := m.typeRef(t, m.scope)
	note = joinNotes(note, tnote)
	param := ownerCat == catConstraintDef && kw != "constraint"

	var b strings.Builder
	visPrefix, note := m.featureVisibility(p, param, note)
	b.WriteString(visPrefix)
	// The v2 usage prefix orders direction, derived, abstract, constant, ref.
	dir, dnote := m.featureDirection(p, ownerCat, kw)
	note = joinNotes(note, dnote)
	b.WriteString(dir)
	prefix, note = m.featureModifiers(&b, p, ownerCat, kw, dir, prefix, note)
	tm := m.typeModifier(p)
	if tm != nil && tm.ref {
		prefix = "ref "
	}
	b.WriteString(prefix)
	b.WriteString(kw)
	name := m.nameOf(p)
	if p.Name == "" && typ == "" {
		// A usage needs a name or a type; an anonymous one with no written type gets a name.
		name = m.nameFor(p)
		note = joinNotes(note, "the anonymous property is named "+name+" as it has no v2 type")
	}
	target := ""
	if name != "" {
		b.WriteString(" " + writeName(name))
		target = m.v2Name(p)
	}

	// A port typed by anything but an interface block carries its type as one
	// directed feature, since a v2 port is typed by a port def alone.
	payload := m.portPayload(p, kw, typ, t)
	m.featureTyping(&b, p, payload, typ)
	mult, mnote := m.multiplicity(p)
	unique := m.writtenUnique(p, kw, prefix, dir, ownerCat)
	if shape := tm.shape(unique != ""); shape != "" {
		mult, mnote = shape, ""
	} else {
		mult = shaped(mult, p, param || dir != "", unique != "")
	}
	b.WriteString(mult)
	note = joinNotes(joinNotes(note, mnote), tm.note())
	if unique != "" && (p.Attrs["isUnique"] == "false" || tm.shape(false) != "") {
		note = joinNotes(note, "nonunique is not written: "+unique)
	}
	note = m.featureRedefinitions(&b, p, note)
	note = m.featureShadow(&b, p, kw, note)
	note = joinNotes(note, m.dangling(p, "redefinedProperty", "subsettedProperty"))

	var bodyLines []string
	note = m.featureDefault(&b, &bodyLines, p, kw, payload, note)
	if payload != "" {
		line, plnote := m.portPayloadLine(p, payload, typ, t)
		m.declares(p, p, writeName(m.nameFor(p)), "payload")
		bodyLines = append(bodyLines, line)
		note = joinNotes(note, plnote)
	}

	header := b.String()
	m.add(p, verdictFor(note), target, note)
	m.w.block(header, func() {
		saved := m.scope
		m.scope = p
		m.comments(p)
		m.w.lines(bodyLines)
		if payload != "" {
			m.madeUp(p, writeName(m.nameFor(p)))
		}
		for _, c := range p.Children {
			if c.Role != "defaultValue" {
				m.member(c)
			}
		}
		for _, extra := range m.extras[p] {
			extra()
		}
		m.stereotypeAnnotations(p)
		m.w.markMadeUp()
		m.scope = saved
	})
	if name != "" {
		m.madeUp(p, writeName(name))
	}
}

// featureVisibility returns the visibility prefix written for a feature and
// notes a visibility v2 cannot carry.
func (m *migration) featureVisibility(p *sysmlv1.Element, param bool, note string) (string, string) {
	vis := p.Attrs["visibility"]
	switch {
	case vis != "private" && vis != "protected" && vis != "package":
		return "", note
	case param:
		// A parameter is bound from outside the constraint, so it must stay visible.
		return "", joinNotes(note, vis+" visibility is not written on a constraint parameter")
	case !m.writtenHidden(p):
		// v2 neither inherits a private feature nor lets a path reach one.
		return "", joinNotes(note, vis+" visibility is not written: "+m.exposed[p])
	case vis == "protected":
		return "protected ", note
	case vis == "package":
		return privatePrefix, joinNotes(note, "package visibility is written as private")
	default:
		return privatePrefix, note
	}
}

func (m *migration) writtenHidden(p *sysmlv1.Element) bool {
	vis := p.Attrs["visibility"]
	return m.exposed[p] == "" && (vis == "private" || vis == "protected" || vis == "package")
}

// portPayload is the feature kind a port typed by other than a port def holds
// as its one directed feature, or "".
func (m *migration) portPayload(p *sysmlv1.Element, kw, typ string, t *sysmlv1.Element) string {
	if kw != "port" || p.Type != "Port" || typ == "" {
		return ""
	}
	switch tc, _ := m.classify(t); {
	case m.scalarValue(t) != "", tc == catAttributeDef, tc == catEnumDef:
		return "attribute"
	case tc == catOccurrenceDef:
		return "occurrence"
	case tc == catPartDef, tc == catItemDef:
		return "item"
	case tc == catActor:
		// An actor is written as a part usage, which a port's own kind does not take.
		return "part"
	}
	return ""
}

// holdsPayload reports whether port p is written holding its type as one directed
// feature of its own name, so a path through the port reaches the type's features there.
func (m *migration) holdsPayload(p *sysmlv1.Element) bool {
	t := m.model.Ref(p, "type")
	if p.Type != "Port" || t == nil {
		return false
	}
	kw, _, _ := m.featureKeyword(p, m.classifyParent(p))
	typ, _ := m.typeRef(t, p.Parent)
	return m.portPayload(p, kw, typ, t) != ""
}

// featureRedefinitions writes the redefinition and subsetting targets into b,
// noting the targets with no v2 declaration.
func (m *migration) featureRedefinitions(b *strings.Builder, p *sysmlv1.Element, note string) string {
	for _, role := range []string{"redefinedProperty", "subsettedProperty"} {
		op := " :>> "
		if role == "subsettedProperty" {
			op = " :> "
		}
		for _, r := range m.model.Refs(p, role) {
			if !m.written(r) {
				note = joinNotes(note, role+" "+describe(r)+" is not written: it has no v2 declaration in the document")
				continue
			}
			if role == "redefinedProperty" && r.Parent == p.Parent {
				// v2 redefines only a feature of another type: the owner declares this one itself.
				note = joinNotes(note, "the redefinition of "+redefinedOwn(p, r)+" is not written: "+describe(p.Parent)+" declares it itself, and a feature redefines only an inherited one")
				continue
			}
			b.WriteString(op + m.featureRef(r))
		}
	}
	return note
}

// redefinedOwn names the feature r of p's own owner that p redefines: itself, or a sibling.
func redefinedOwn(p, r *sysmlv1.Element) string {
	if r == p {
		return "itself"
	}
	return describe(r)
}

// featureDefault writes a feature's default value into b, or keeps it as a
// body comment, noting what became of it.
func (m *migration) featureDefault(b *strings.Builder, bodyLines *[]string, p *sysmlv1.Element, kw, payload, note string) string {
	dv := firstOwned(p, "defaultValue")
	if dv == nil {
		return note
	}
	expr, ok, vnote := m.featureValue(dv, p, m.scope)
	if why := m.defaultInstanceNote(p, kw); why != "" {
		ok, vnote = false, why
	}
	switch {
	case ok:
		b.WriteString(" default = " + expr)
		return joinNotes(note, vnote)
	default:
		*bodyLines = append(*bodyLines, commentLines("default value not migrated: "+describeValue(dv)+" — "+vnote)...)
		return joinNotes(note, "default value not migrated: "+vnote)
	}
}

// featureModifiers writes the derived/abstract/constant prefixes and forces
// the reference prefix an interface block's usages take; returns the prefix.
func (m *migration) featureModifiers(b *strings.Builder, p *sysmlv1.Element, ownerCat category, kw, dir, prefix, note string) (string, string) {
	if p.Attrs["isDerived"] == "true" {
		b.WriteString("derived ")
	}
	if p.Attrs["isAbstract"] == "true" {
		b.WriteString("abstract ")
	}
	if p.Attrs["isReadOnly"] == "true" {
		// A value type's features cannot vary, so `constant` is not allowed there.
		if ownerCat == catAttributeDef {
			note = joinNotes(note, "read-only is not written: the features of an attribute definition cannot vary")
		} else {
			b.WriteString("constant ")
		}
	}
	if interfaceReference(ownerCat, kw, dir, prefix) {
		prefix = "ref "
		note = joinNotes(note, "the undirected "+kw+" of an interface block is written as a reference")
	}
	return prefix, note
}

// featureTyping writes a feature's type into b, conjugating a conjugated port.
func (m *migration) featureTyping(b *strings.Builder, p *sysmlv1.Element, payload, typ string) {
	if typ != "" && payload == "" {
		if p.Type == "Port" && p.Attrs["isConjugated"] == "true" {
			typ = "~" + typ
		}
		b.WriteString(m.typing(m.model.Ref(p, "type")) + typ)
	}
}

// typing is the specialization a feature's type is written with: subsetting
// when the type becomes a usage, as a view does, else typing.
func (m *migration) typing(t *sysmlv1.Element) string {
	if t != nil {
		if cat, _ := m.classify(t); cat == catView || cat == catUseCase || cat == catActor || cat == catRequirement {
			return " :> "
		}
	}
	return " : "
}

// featureShadow writes the redefinition an inherited member of the same name
// forces, or notes why the member cannot be redefined.
func (m *migration) featureShadow(b *strings.Builder, p *sysmlv1.Element, kw, note string) string {
	r, redefinable := m.shadowed(p)
	if redefinable {
		b.WriteString(" :>> " + m.featureRef(r))
		return joinNotes(note, "written as a redefinition of the inherited "+qualifiedName(r)+": v2 does not let a member share an inherited member's name")
	}
	if r != nil {
		rkw, _, _ := m.featureKeyword(r, m.classifyParent(r))
		return joinNotes(note, "shares the name of the inherited "+qualifiedName(r)+", which is written as "+rkw+" and so cannot be redefined by this "+kw+": v2 does not let a member share an inherited member's name")
	}
	return note
}

// portPayloadLine is the directed feature a typed port's body holds, with its note.
func (m *migration) portPayloadLine(p *sysmlv1.Element, payload, typ string, t *sysmlv1.Element) (string, string) {
	dir, _ := portDirection(p)
	if payload == "item" && dir == "" {
		// An undirected item in a port must still not be composite.
		payload = "ref item"
	}
	if payload == "occurrence" || payload == "part" {
		payload = "ref " + payload
	}
	return dir + payload + " " + writeName(m.nameFor(p)) + m.typing(t) + typ + ";",
		"a port typed by a " + t.Type + " is written as a port holding one directed " + payload
}

// portDirection writes the direction prefix of a flow port.
func portDirection(p *sysmlv1.Element) (string, string) {
	fp := stereo(p, "FlowPort")
	if fp == nil {
		return "", ""
	}
	switch fp.Tag("direction") {
	case "in":
		return "in ", ""
	case "out":
		return "out ", ""
	case "inout":
		return "inout ", ""
	}
	return "", ""
}

// shadowed returns the written inherited property or port that p, declaring
// no redefinition, would hide by sharing its name, or nil when there is none;
// redefinable says whether both are the same kind of usage, so p can redefine it.
func (m *migration) shadowed(p *sysmlv1.Element) (f *sysmlv1.Element, redefinable bool) {
	if p.Parent == nil || p.Name == "" || len(m.model.Refs(p, "redefinedProperty")) > 0 {
		return nil, false
	}
	ownerCat := m.classifyParent(p)
	if ownerCat.keyword() == "" {
		return nil, false
	}
	seen := map[*sysmlv1.Element]bool{p.Parent: true}
	var walk func(*sysmlv1.Element) *sysmlv1.Element
	walk = func(c *sysmlv1.Element) *sysmlv1.Element {
		for _, g := range c.Owned("generalization") {
			t := m.model.Ref(g, "general")
			if t == nil || seen[t] {
				continue
			}
			seen[t] = true
			for _, f := range t.Children {
				if (f.Type == "Property" || f.Type == "Port") && m.nameOf(f) == m.nameOf(p) && m.written(f) {
					return f
				}
			}
			if f := walk(t); f != nil {
				return f
			}
		}
		return nil
	}
	f = walk(p.Parent)
	if f == nil {
		return nil, false
	}
	pkw, _, _ := m.featureKeyword(p, ownerCat)
	fkw, _, _ := m.featureKeyword(f, m.classifyParent(f))
	return f, pkw == fkw
}

// classifyParent is the category of the element that owns e.
func (m *migration) classifyParent(e *sysmlv1.Element) category {
	if e.Parent == nil {
		return catNone
	}
	cat, _ := m.classify(e.Parent)
	return cat
}

// written reports whether e becomes a v2 element that can be referred to.
func (m *migration) written(e *sysmlv1.Element) bool {
	if e == nil || e.IsProxy() {
		return false
	}
	e = m.surviving(e)
	if e.Type == "InteractionUse" {
		// An interaction use is the occurrence usage its interaction's sequence declares.
		p := e.Parent
		return p != nil && p.Type == "Interaction" && m.written(p) && m.interactionNote(p) == ""
	}
	if em, ok := m.edgeMembers[e]; ok {
		return em.name != "" && m.reaches(em.owner)
	}
	if vertexBase(e) != "" {
		return m.vertexWritten(e)
	}
	if e.Type == "Region" && e.Role == "region" {
		return m.regionWritten(e)
	}
	if p := e.Parent; p != nil && isBehavior(p) && !m.behaviorWritesMember(p, e) {
		return false
	}
	if m.isBuried(e) {
		return false
	}
	if e.Type == "Lifeline" {
		// A lifeline is its usage once the interaction's sequence is written.
		v, ok := m.verdicts[e]
		return ok && v != Unmapped
	}
	if written, decided := m.memberWritten(e); decided {
		return written
	}
	if act, _ := m.nodeGraph(e); act != nil {
		return m.reaches(act)
	}
	if op := m.methodOf[e]; op != nil {
		return m.written(op)
	}
	if inlinedBehavior(e) {
		return false
	}
	cat, _ := m.classify(e)
	return cat.keyword() != ""
}

// memberWritten decides whether a feature, parameter, variable, association or
// connector becomes a v2 element that can be referred to; decided is false
// for any other element.
func (m *migration) memberWritten(e *sysmlv1.Element) (written, decided bool) {
	switch e.Type {
	case "Property", "Port", "EnumerationLiteral":
		return m.written(e.Parent), true
	case "Parameter":
		p := e.Parent
		if p == nil || (p.Type != "Operation" && !isBehavior(p)) {
			return false, true
		}
		return m.written(p) || inlinedBehavior(p) && hasActionForm(p), true
	case "Association":
		return m.associationAsConnectionDef(e), true
	case "Variable":
		// Written when the owner's body declares it: a structured node inside a
		// written graph, else an activity or hosted behavior itself written.
		p := e.Parent
		if e.Role != "variable" || p == nil || !m.declaresVariable(p) {
			return false, true
		}
		if isStructured(p) {
			act, _ := m.nodeGraph(p)
			return act != nil && m.reaches(act), true
		}
		return m.written(p), true
	case "InputPin", "OutputPin", "ValuePin", "ActionInputPin":
		return m.pinWritten(e), true
	case "Connector":
		return m.connectorWritten(e), true
	}
	return false, false
}

// connectorWritten reports a connector that is a member of its owner: named,
// with ends that resolve; an anonymous `connect a to b;` and one bound into a
// MonteCarlo analysis def name nothing a view can expose.
func (m *migration) connectorWritten(e *sysmlv1.Element) bool {
	if m.nameOf(e) == "" {
		return false
	}
	if stat, _, _ := m.monteCarloEnd(e); stat != "" {
		return false
	}
	_, note := m.connectorEnds(e, e.Parent)
	return note == ""
}

// isBuried reports whether a package or classifier above e is left out of the
// document, so nothing under it is written either.
func (m *migration) isBuried(e *sysmlv1.Element) bool {
	p := e.Parent
	if p == nil {
		return false
	}
	if b, ok := m.buried[e]; ok {
		return b
	}
	b := m.isBuried(p)
	if !b && declaresNamespace(p) {
		cat, _ := m.classify(p)
		b = cat == catLibrary || cat == catUnmapped
	}
	m.buried[e] = b
	return b
}

// declaresNamespace reports whether e is a package or classifier whose
// classification decides if its members reach the document.
func declaresNamespace(e *sysmlv1.Element) bool {
	switch e.Type {
	case "Model", "Package", "Profile", "Class", "Component", "Actor", "AssociationClass",
		"Association", "DataType", "PrimitiveType", "Enumeration", "Signal", "Interface",
		"InstanceSpecification", "Operation", "UseCase", "Collaboration", "Node", "Device",
		"ExecutionEnvironment", "Artifact":
		return true
	}
	return isBehavior(e)
}

// inlinedBehavior reports whether e is a behavior a state or transition owns, written
// as its owner's entry, do, exit or effect action, which nothing can type by.
func inlinedBehavior(e *sysmlv1.Element) bool {
	return isBehavior(e) && e.Parent != nil && (e.Parent.Type == "State" || e.Parent.Type == "Transition")
}

// nestedAction reports whether t is written as an action usage in its owner's body rather
// than a definition: a behavior or operation its block performs, or a state's own behavior.
func (m *migration) nestedAction(t *sysmlv1.Element) bool {
	return m.asUsage[t] || inlinedBehavior(t)
}

// inlineWritten reports whether e is an inlined behavior written as a named action of a
// written state or transition, so a qualified name reaches the members of its body.
func (m *migration) inlineWritten(e *sysmlv1.Element) bool {
	if !inlinedBehavior(e) || !hasActionForm(e) || m.nameOf(e) == "" {
		return false
	}
	// An initial transition's effect is the entry action beside it, which its name does not hold.
	return e == m.stating || m.written(e.Parent) && !m.enteredBy[e]
}

// hasActionForm reports whether behavior b is written inline as an action
// body, parameters included, when a state or transition owns it.
func hasActionForm(b *sysmlv1.Element) bool {
	switch b.Type {
	case "Activity", "OpaqueBehavior", "FunctionBehavior":
		return true
	}
	return false
}

// featureRef writes a reference to a property from a feature that redefines or
// subsets it: the simple name when it is inherited into the current scope.
func (m *migration) featureRef(r *sysmlv1.Element) string {
	if r.Parent != nil && m.inherits(m.scope, r.Parent) && r.Name != "" {
		return writeName(m.nameOf(r))
	}
	return m.ref(r, m.scope)
}

// conform reports whether types a and b may be bound as v2 judges a binding: one
// specializes the other, or both are numbers; an unknown type is trusted.
func (m *migration) conform(a, b *sysmlv1.Element) bool {
	if a == nil || b == nil || a == b || m.inherits(a, b) || m.inherits(b, a) {
		return true
	}
	sa, sb := m.scalarBase(a), m.scalarBase(b)
	switch {
	case sa != "" && sb != "":
		return sa == sb || (numericScalar[sa] && numericScalar[sb])
	case sa != "" || sb != "":
		other := b
		if sb != "" {
			other = a
		}
		return !m.structuredValueType(other) && !m.written(other)
	}
	return !m.written(a) || !m.written(b)
}

// numericScalar lists the ScalarValues types that specialize Number, which
// conform to one another for a binding as far as migration can tell.
var numericScalar = map[string]bool{
	"Natural": true, "Integer": true, "Rational": true, "Real": true, "Complex": true, "Number": true,
}

// inherits reports whether classifier e specializes general, transitively.
func (m *migration) inherits(e, general *sysmlv1.Element) bool {
	seen := map[*sysmlv1.Element]bool{}
	var walk func(*sysmlv1.Element) bool
	walk = func(c *sysmlv1.Element) bool {
		if c == nil || seen[c] {
			return false
		}
		seen[c] = true
		for _, g := range c.Owned("generalization") {
			t := m.model.Ref(g, "general")
			if t == general || walk(t) {
				return true
			}
		}
		return false
	}
	return walk(e)
}

// signalAttributes lists the attributes a signal's constructor binds by position:
// its own, then the inherited ones no attribute nearer the signal redefines or shadows.
func (m *migration) signalAttributes(sig *sysmlv1.Element) []*sysmlv1.Element {
	var attrs []*sysmlv1.Element
	seen := map[*sysmlv1.Element]bool{}
	redefined := map[*sysmlv1.Element]bool{}
	names := map[string]bool{}
	var walk func(*sysmlv1.Element)
	walk = func(c *sysmlv1.Element) {
		if c == nil || seen[c] {
			return
		}
		seen[c] = true
		for _, p := range c.Owned("ownedAttribute") {
			name := m.nameOf(p)
			if redefined[p] || name != "" && names[name] {
				continue
			}
			attrs = append(attrs, p)
			names[name] = true
			for _, r := range m.model.Refs(p, "redefinedProperty") {
				redefined[r] = true
			}
		}
		for _, g := range c.Owned("generalization") {
			walk(m.model.Ref(g, "general"))
		}
	}
	walk(sig)
	return attrs
}

// scalarValueRef names the ScalarValues type sv from scope, from the global
// namespace when a member on the way shadows the library package.
func (m *migration) scalarValueRef(sv string, scope *sysmlv1.Element) string {
	if m.shadowsLibrary("ScalarValues", scope) {
		return "$::" + scalarValuesPrefix + sv
	}
	return scalarValuesPrefix + sv
}

// typeRef writes the type of a feature: a ScalarValues type, a reference to a
// migrated classifier, or nothing with a note when the type is not migrated.
func (m *migration) typeRef(t, scope *sysmlv1.Element) (string, string) {
	if t == nil {
		return "", ""
	}
	if sv := m.scalarValue(t); sv != "" {
		if _, std := scalarValues[t.Name]; !std {
			return m.scalarValueRef(sv, scope), "the tool's " + t.Name + " datatype is written as " + scalarValuesPrefix + sv
		}
		return m.scalarValueRef(sv, scope), ""
	}
	if m.quantityValueType(t) {
		measured := m.measureOf(t)
		if measured.value == nil {
			return m.scalarValueRef("Real", scope), measured.note
		}
		return m.libraryRef(m.quantityValueName(measured.value), scope), ""
	}
	if t.IsProxy() {
		return "", "type " + qualifiedName(t) + " lives outside the document and is not written"
	}
	cat, _ := m.classify(t)
	switch cat {
	case catLibrary:
		return "", "library type " + qualifiedName(t) + " has no known v2 counterpart and is not written"
	case catUnmapped, catNone:
		return "", "type " + qualifiedName(t) + " is not migrated and is not written"
	case catView:
		if note := m.featuredNote(t, scope); note != "" {
			return "", note + "; the usage is not subset"
		}
	}
	return m.ref(t, scope), ""
}

// multiplicity writes a parameter's or pin's [lower..upper] multiplicity, with
// the lower bound at 0 for one declared admitting no value; see admitAbsent.
func (m *migration) multiplicity(p *sysmlv1.Element) (string, string) {
	mult, note := m.declaredMultiplicity(p)
	why, ok := m.admitsNone[p]
	if !ok || note != "" {
		return mult, note
	}
	upper := "1"
	if uv := firstOwned(p, "upperValue"); uv != nil && boundValue(uv) != "" {
		upper = boundValue(uv)
	}
	return "[0.." + upper + "]", "it is declared admitting no value: " + why
}

// declaredMultiplicity writes the [lower..upper] multiplicity v1 declares, or nothing
// for 1..1. A bound that is not a natural number (or * above) is dropped with a note.
func (m *migration) declaredMultiplicity(p *sysmlv1.Element) (string, string) {
	lower, upper := "", ""
	if lv := firstOwned(p, "lowerValue"); lv != nil {
		lower = boundValue(lv)
	}
	if uv := firstOwned(p, "upperValue"); uv != nil {
		upper = boundValue(uv)
	}
	// UML defaults an omitted bound to 1, and a bound's omitted value to 0.
	switch {
	case lower == "" && upper == "":
		return "", ""
	case lower == "":
		lower = "1"
	case upper == "":
		upper = "1"
	}
	if !isNatural(lower) || (!isNatural(upper) && upper != "*") {
		return "", "multiplicity " + lower + ".." + upper + " is not a range of natural numbers and is not written"
	}
	if lower == upper {
		if lower == "1" {
			return "", ""
		}
		return "[" + lower + "]", ""
	}
	return "[" + lower + ".." + upper + "]", ""
}

// shaped writes the multiplicity mult declares for p and the collection
// modifiers after it. A v1 parameter writing no multiplicity means a single
// value, where §7.6.3 gives a bare v2 parameter [0..*], so a parameter states
// the one it meant before any modifier.
func shaped(mult string, p *sysmlv1.Element, parameter, unique bool) string {
	if mult == "" && parameter {
		mult = "[1]"
	}
	return mult + collection(p, unique)
}

// parameterShape is the multiplicity a redeclaration of parameter p writes:
// the one p's own declaration does, so the callee's range carries over rather
// than a bare parameter's [0..*].
func (m *migration) parameterShape(p *sysmlv1.Element) string {
	if shape := m.typeModifier(p).shape(false); shape != "" {
		return shape
	}
	mult, _ := m.multiplicity(p)
	return shaped(mult, p, true, false)
}

// collection writes the ordered and nonunique modifiers of a property; UML and
// v2 share the defaults (unordered, unique), so only a departure is written.
// A usage that must be unique (writtenUnique) is written without nonunique.
func collection(p *sysmlv1.Element, unique bool) string {
	s := ""
	if p.Attrs["isOrdered"] == "true" {
		s += " ordered"
	}
	if p.Attrs["isUnique"] == "false" && !unique {
		s += " nonunique"
	}
	return s
}

// isNatural reports whether s spells a natural number.
func isNatural(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// connector writes a connector: a binding or delegation connector as `bind`,
// an assembly connector as `connect`, and an item flow it realizes as `flow`.
func (m *migration) connector(c *sysmlv1.Element) {
	if m.monteCarloConnector(c) {
		return
	}
	segs, note := m.connectorEnds(c, m.scope)
	if note != "" {
		m.unmappedConnector(c, note)
		return
	}
	paths, decl, kw, _, note := m.connectorForm(c, segs)
	m.reportEndpointConflicts(c, paths)
	if m.asFlows[c] {
		m.connectorAsFlows(c, segs, paths)
		return
	}
	target := ""
	if name := m.nameOf(c); name != "" {
		decl = kw + " " + writeName(name) + " " + decl
		target = m.v2Name(c)
	}
	m.wroteEdge(c, m.scope, kw, m.nameOf(c))
	m.w.block(decl, func() {
		saved := m.scope
		m.scope = c
		m.comments(c)
		m.scope = saved
		m.stereotypeAnnotations(c)
	})
	m.madeUp(c, writeName(m.nameOf(c)))
	m.add(c, Mapped, target, note)
	for _, f := range m.flows[c] {
		m.itemFlow(f, c, segs, paths)
	}
}

// reportEndpointConflicts records contradictory single-part receivers without
// changing the resolved path or treating a longer nested path as a contradiction.
func (m *migration) reportEndpointConflicts(c *sysmlv1.Element, paths []string) {
	for i, end := range c.Owned("end") {
		nested := stereo(end, "NestedConnectorEnd")
		if nested == nil || len(nested.IDs("propertyPath")) != 1 {
			continue
		}
		part := m.model.Ref(end, "partWithPort")
		path := m.model.Lookup(nested.IDs("propertyPath")[0])
		if part == nil || path == nil || part.IsProxy() || path.IsProxy() || part == path {
			continue
		}
		m.downgrade(c, fmt.Sprintf("conflicting connector end %s: partWithPort %s differs from propertyPath %s; emitted path %s",
			end.ID, part.ID, path.ID, paths[i]))
	}
}

// connectorForm spells connector c from its resolved end segments: the end paths,
// the declaration, its keyword, the name base a shown anonymous one takes, and a note.
func (m *migration) connectorForm(c *sysmlv1.Element, segs [][]*sysmlv1.Element) (paths []string, decl, kw, base, note string) {
	paths = make([]string, len(segs))
	for i, end := range segs {
		parts := make([]string, len(end))
		for j, s := range end {
			if parts[j] = strings.Join(m.adjunctChain(s), "."); parts[j] == "" {
				parts[j] = writeName(m.nameFor(s))
			}
			if j < len(end)-1 && m.holdsPayload(s) {
				// The features of the port's type are those of the payload the port holds.
				parts[j] += "." + writeName(m.nameFor(s))
			}
		}
		paths[i] = strings.Join(parts, ".")
	}
	decl, kw, base = "connect "+paths[0]+" to "+paths[1], "connection", spoken(paths[0])+" to "+spoken(paths[1])
	switch {
	case has(c, "BindingConnector"):
		decl, kw, base = "bind "+paths[0]+" = "+paths[1], "binding", spoken(paths[0])+" = "+spoken(paths[1])
	case delegates(segs):
		decl, kw, base = "bind "+paths[0]+" = "+paths[1], "binding", spoken(paths[0])+" = "+spoken(paths[1])
		note = "the connector delegates the owner's port to the part's, so it is written as a binding, which relays a message either way"
	}
	return paths, decl, kw, base, note
}

// delegates reports whether the connector ends make a UML delegation connector:
// one end is a port of the connector's owner itself, the other a nested part's.
func delegates(segs [][]*sysmlv1.Element) bool {
	own := func(end []*sysmlv1.Element) bool { return len(end) == 1 && end[0].Type == "Port" }
	return own(segs[0]) && len(segs[1]) > 1 || own(segs[1]) && len(segs[0]) > 1
}

// unmappedConnector records a connector with no v2 form and settles the item
// flows it realizes.
func (m *migration) unmappedConnector(c *sysmlv1.Element, note string) {
	m.unmapped(c, note)
	for _, f := range m.flows[c] {
		m.flowDone(f, nil, []string{"realizing connector " + describe(c) + " is not migrated: " + note})
	}
}

// connectorEnds resolves the feature paths the two ends of connector c, owned
// by owner, name; a note says why the connector has no v2 form.
func (m *migration) connectorEnds(c, owner *sysmlv1.Element) ([][]*sysmlv1.Element, string) {
	ends := c.Owned("end")
	if len(ends) != 2 {
		return nil, fmt.Sprintf("a connector with %d ends is not migrated", len(ends))
	}
	segs := make([][]*sysmlv1.Element, len(ends))
	for i, end := range ends {
		var note string
		if segs[i], note = m.endSegments(end, owner); note != "" {
			return nil, note
		}
	}
	return segs, ""
}

// endSegments resolves the features a connector end of owner names, in path
// order, checking each is a feature of the owner or of the preceding segment's
// type where the document knows it; a note says which is not.
func (m *migration) endSegments(end, owner *sysmlv1.Element) ([]*sysmlv1.Element, string) {
	role := m.model.Ref(end, "role")
	if role == nil {
		return nil, "a connector end names no role in the document"
	}
	var segs []*sysmlv1.Element
	if nce := stereo(end, "NestedConnectorEnd"); nce != nil {
		for _, id := range nce.IDs("propertyPath") {
			p := m.model.Lookup(id)
			if p == nil {
				return nil, "the nested connector end's property path names " + id + ", which is not in the document"
			}
			segs = append(segs, p)
		}
	} else if pwp := m.model.Ref(end, "partWithPort"); pwp != nil {
		segs = append(segs, pwp)
	}
	segs = append(segs, role)
	holder := owner
	for i, s := range segs {
		if s.IsProxy() {
			return nil, "the connector end's path names " + qualifiedName(s) + ", which lives outside the document"
		}
		if holder != nil && !m.hasFeature(holder, s) {
			return nil, "the connector end's " + segmentWord(i, len(segs)) + " " + qualifiedName(s) + " is not a feature of " + qualifiedName(holder)
		}
		holder = m.model.Ref(s, "type")
		if holder != nil && holder.IsProxy() {
			holder = nil
		}
	}
	return segs, ""
}

// segmentWord names position i of a connector end's path of n segments.
func segmentWord(i, n int) string {
	if i == n-1 {
		return "role"
	}
	return "path segment"
}

// flowsAlone reports whether connector c is written as the item flows it
// realizes alone, with no connection of its own: an assembly connector with no
// name, type, comment or stereotype of its own, whose every item flow is
// writable, since a flow is itself the connection between the two ports.
func (m *migration) flowsAlone(c *sysmlv1.Element, segs [][]*sysmlv1.Element, kw string) bool {
	if kw != "connection" || c.Name != "" || m.model.Ref(c, "type") != nil || len(m.flows[c]) == 0 ||
		len(c.Owned("ownedComment")) > 0 || len(m.annotated(c)) > 0 {
		return false
	}
	for _, f := range m.flows[c] {
		if !m.flowWritable(f, c, segs) {
			return false
		}
	}
	return true
}

// flowWritable reports whether itemFlow writes every conveyed classifier of f
// over connector c with nothing to note: the flow's ends tell its direction, both
// carry a flow property for each conveyed classifier, and each classifier is written.
func (m *migration) flowWritable(f, c *sysmlv1.Element, segs [][]*sysmlv1.Element) bool {
	conveyed := m.model.Refs(f, "conveyed")
	if len(conveyed) == 0 || m.dangling(f, "conveyed") != "" {
		return false
	}
	reversed, note := m.flowDirection(f, c, segs)
	if note != "" {
		return false
	}
	src, dst := flowEnds(segs, reversed)
	for _, item := range conveyed {
		if m.flowProperty(src, item) == nil || m.flowProperty(dst, item) == nil {
			return false
		}
		if typ, _ := m.typeRef(item, c.Parent); typ == "" {
			return false
		}
	}
	return true
}

// nameFlows names, in c's owner, the flows written for the item flows connector
// c realizes: each after its item flow, made distinct among the owner's members;
// an anonymous one after the connector's ends, as a connection shown by a
// diagram is named, when base gives that spelling and a diagram shows c. An
// item flow that is not written takes no name.
func (m *migration) nameFlows(c *sysmlv1.Element, segs [][]*sysmlv1.Element, base string) {
	for _, f := range m.flows[c] {
		if !m.flowWritable(f, c, segs) {
			continue
		}
		name := f.Name
		if name == "" {
			if base == "" || !m.shownEdges[c] {
				continue
			}
			name = base
			m.synthesized[f] = true
		}
		if m.flowNames[c] == nil {
			m.flowNames[c] = map[*sysmlv1.Element]string{}
		}
		m.flowNames[c][f] = m.freshName(c.Parent, name)
	}
}

// connectorAsFlows writes a connector carrying nothing of its own as the item
// flows it realizes alone, each the connection between the two ports.
func (m *migration) connectorAsFlows(c *sysmlv1.Element, segs [][]*sysmlv1.Element, paths []string) {
	var names []string
	for _, f := range m.flows[c] {
		names = append(names, m.itemFlow(f, c, segs, paths)...)
	}
	note := "the connector carries nothing of its own, so it is written as its flow"
	if len(names) > 1 {
		note += "s"
	}
	for i, n := range names {
		if names[i] = writeName(n); n == "" {
			names[i] = "(anonymous)"
		}
	}
	m.add(c, Mapped, m.edgeTarget(c), note+" "+strings.Join(names, ", ")+" alone")
}

// flowEnds are the features at the source and target ends of a flow over the
// connector ends segs, the second end its source when reversed.
func flowEnds(segs [][]*sysmlv1.Element, reversed bool) (src, dst *sysmlv1.Element) {
	if reversed {
		segs = [][]*sysmlv1.Element{segs[1], segs[0]}
	}
	return segs[0][len(segs[0])-1], segs[1][len(segs[1])-1]
}

// flowDirection tells which end of connector c stands for item flow f's source:
// the end whose role is it, or, as a tool writes a flow between parts or
// blocks, whose path names it or a part typed by it; reversed when the second
// does, a note when neither or both do.
func (m *migration) flowDirection(f, c *sysmlv1.Element, segs [][]*sysmlv1.Element) (reversed bool, note string) {
	src := m.model.Ref(f, "informationSource")
	dst := m.model.Ref(f, "informationTarget")
	if src == nil || dst == nil {
		return false, "the item flow's source or target is not in the document"
	}
	owner := c.Parent
	forward := m.endStandsFor(segs[0], owner, src) && m.endStandsFor(segs[1], owner, dst)
	reverse := m.endStandsFor(segs[1], owner, src) && m.endStandsFor(segs[0], owner, dst)
	ambiguous := forward && reverse
	if ambiguous {
		// Both ends stand for both; only the ends' own roles can still tell them apart.
		ends := c.Owned("end")
		forward = m.model.Ref(ends[0], "role") == src && m.model.Ref(ends[1], "role") == dst
		reverse = m.model.Ref(ends[1], "role") == src && m.model.Ref(ends[0], "role") == dst
	}
	switch {
	case forward && !reverse:
		return false, ""
	case reverse && !forward:
		return true, ""
	case ambiguous:
		return false, "the item flow's source and target each stand for both ends of realizing connector " + describe(c) + ", so its direction cannot be told"
	}
	return false, "the item flow's source and target are not the ends of realizing connector " + describe(c) + ", nor the parts or blocks on its ends' paths"
}

// itemFlow writes an item flow realized by a connector as a flow between the
// flow properties its ends carry for each conveyed classifier, from the end
// standing for the flow's source to the end standing for its target, under the
// name nameFlows gave it; it returns the names the flows were written under.
// A connector written as its flows alone has each flow as a member of its own.
func (m *migration) itemFlow(f, c *sysmlv1.Element, segs [][]*sysmlv1.Element, paths []string) []string {
	conveyed := m.model.Refs(f, "conveyed")
	missing := m.dangling(f, "conveyed")
	if len(conveyed) == 0 {
		m.flowDone(f, nil, []string{joinNotes("the item flow conveys nothing", missing)})
		return nil
	}
	reversed, note := m.flowDirection(f, c, segs)
	if note != "" {
		m.flowDone(f, nil, []string{note})
		return nil
	}
	from, to := paths[0], paths[1]
	if reversed {
		from, to = to, from
	}
	src, dst := flowEnds(segs, reversed)
	name := m.flowNames[c][f]
	var written, names, notes []string
	if missing != "" {
		notes = append(notes, missing)
	}
	if name != "" && f.Name != "" && name != f.Name {
		notes = append(notes, writtenAs+name+" since a member of "+qualifiedName(c.Parent)+" is also named "+f.Name)
	}
	for _, item := range conveyed {
		sp := m.flowProperty(src, item)
		dp := m.flowProperty(dst, item)
		if sp == nil || dp == nil {
			if typ, tnote := m.typeRef(item, m.scope); typ == "" {
				notes = append(notes, joinNotes("the conveyed classifier "+item.Name+isNotWritten, tnote))
			} else {
				notes = append(notes, "no flow property typed by "+item.Name+" on both ends of the realizing connector")
			}
			m.w.lines(commentLines("item flow of " + item.Name + fromKeyword + from + " to " + to + " not migrated: " + notes[len(notes)-1]))
			continue
		}
		decl := "flow"
		if name != "" {
			if len(written) > 0 {
				// A further conveyed classifier is a further flow, named apart.
				name = m.freshName(c.Parent, name)
			}
			decl += " " + writeName(name)
			m.madeUp(f, writeName(name))
		}
		m.w.line(decl + " of " + m.ref(item, m.scope) + " from " + from + "." + writeName(m.nameOf(sp)) + " to " + to + "." + writeName(m.nameOf(dp)) + ";")
		if o := m.outcomes[f]; name != "" && o.target == "" {
			o.target = m.placeTarget(m.edgePlaceIn(m.scope, nil, name))
		}
		if m.asFlows[c] {
			place := m.edgePlaceIn(m.scope, nil, name)
			place.keyword, place.reversed = "flow", reversed
			m.wroteEdgePlace(c, place)
			m.wroteEdgePlace(f, place)
		}
		written = append(written, item.Name)
		names = append(names, name)
	}
	m.flowDone(f, written, notes)
	return names
}

// endStandsFor reports whether a connector end's path stands for el: its role,
// a part on its path, or the block typing one of them, which is how a tool
// writes an item flow between parts or between the blocks typing them; an end
// at a port of the connector's owner stands for the owner itself.
func (m *migration) endStandsFor(segs []*sysmlv1.Element, owner, el *sysmlv1.Element) bool {
	if len(segs) == 1 && segs[0].Type == "Port" && owner != nil && owner == el {
		return true
	}
	for _, s := range segs {
		if s == el || m.model.Ref(s, "type") == el {
			return true
		}
	}
	return false
}

// flowDone records one realizing connector's result for f and reports the flow
// once the last of them is in.
func (m *migration) flowDone(f *sysmlv1.Element, written, notes []string) {
	o := m.outcomes[f]
	o.written = append(o.written, written...)
	o.notes = append(o.notes, notes...)
	o.pending--
	if o.pending == 0 {
		m.reportFlow(f, o)
	}
}

// reportFlow adds f's single report entry from what its connectors did.
func (m *migration) reportFlow(f *sysmlv1.Element, o *flowOutcome) {
	delete(m.outcomes, f)
	note := strings.Join(o.notes, "; ")
	switch {
	case len(o.written) == 0:
		m.unmapped(f, note)
	case note != "":
		m.add(f, Approximated, o.target, "only the flow of "+strings.Join(o.written, ", ")+" is written; "+note)
	default:
		m.add(f, Mapped, o.target, "")
	}
}

// flushFlows reports the item flows still waiting on a realizing connector
// that was never written because its owner is not migrated.
func (m *migration) flushFlows() {
	var rest []*sysmlv1.Element
	for f := range m.outcomes {
		rest = append(rest, f)
	}
	sort.Slice(rest, func(i, j int) bool { return rest[i].ID < rest[j].ID })
	for _, f := range rest {
		o := m.outcomes[f]
		o.notes = append(o.notes, fmt.Sprintf("%d realizing connector(s) are owned by elements that are not migrated", o.pending))
		m.reportFlow(f, o)
	}
}

// placeholderEnds reports the relationships with activity-node ends once every node
// is written: a pair ending at a placeholder is migrated no better than its end.
func (m *migration) placeholderEnds() {
	var rels []*sysmlv1.Element
	for d := range m.nodeEnds {
		rels = append(rels, d)
	}
	sort.Slice(rels, func(i, j int) bool { return rels[i].ID < rels[j].ID })
	for _, d := range rels {
		pl := m.nodeEnds[d]
		for _, p := range pl.nodePairs {
			for _, end := range p.ends {
				if !m.placeholders[end] {
					continue
				}
				if m.verdictOf(end) == Unmapped {
					pl.fail(p.target)
				}
				pl.notes = append(pl.notes, itsEnd+qualifiedName(end)+" is written only as a placeholder of a node that is not migrated")
				break
			}
		}
		v, target, note := pl.verdict()
		m.add(d, v, target, note)
	}
}

// verdictOf is the verdict e was reported with; Unmapped for an element not reported.
func (m *migration) verdictOf(e *sysmlv1.Element) Verdict {
	if i, ok := m.indexed[e.ID]; ok {
		return m.report.Entries[i].Verdict
	}
	return Unmapped
}

// flowProperty finds the flow property of a port's type carrying item.
func (m *migration) flowProperty(port, item *sysmlv1.Element) *sysmlv1.Element {
	t := m.model.Ref(port, "type")
	if t == nil {
		return nil
	}
	for _, p := range t.Owned("ownedAttribute") {
		if has(p, "FlowProperty") && m.model.Ref(p, "type") == item && p.Name != "" {
			return p
		}
	}
	return nil
}

// informationFlow writes an item flow with no realizing connector as a flow
// between its source and target when both are features of the scope.
func (m *migration) informationFlow(f *sysmlv1.Element) {
	if len(m.model.Refs(f, "realizingConnector")) > 0 {
		return
	}
	m.unmapped(f, "an information flow with no realizing connector is not migrated")
}

// rule writes an owned constraint as the OMG mapping does: a constraint def
// whose result is the specification, asserted by a usage typed by it. A
// behavior's or operation's rule reads the behavior's own parameters, which no
// def nested in it reaches, so it stays an asserted usage holding the
// expression; so does a rule of a classifier written as a usage or a value
// type, whose features no context parameter can reach.
func (m *migration) rule(r *sysmlv1.Element) {
	spec := firstOwned(r, "specification")
	if spec == nil {
		m.unmapped(r, "the constraint has no specification")
		return
	}
	if !m.ruleAsDef(r) {
		m.assertedRule(r, spec)
		return
	}
	expr, ok, note := m.valueExprAs(spec, r, oneOf("Boolean", constraintYields))
	if !ok {
		m.unmappedExpr(r, spec, note)
		return
	}
	owner := r.Parent
	name := m.nameOf(r)
	var def string
	if name == "" {
		def = m.freshName(owner, "Constraint")
	} else if def = m.freshNameBut(r, owner, upperFirst(name)); def == name {
		name = m.freshName(owner, lowerFirst(name))
		m.names[r] = name
	}
	var parameter string
	m.w.block("constraint def "+writeName(def), func() {
		parameter = m.bodyWithContext(r, func() { m.w.line(expr) })
	})
	ins, _ := m.contextIns(m.contextOf(r), owner)
	decl := "assert constraint"
	if name != "" {
		decl += " " + writeName(name)
	}
	decl += " : " + writeName(def)
	if ins != "" {
		m.w.line(decl + " { " + ins + "; }")
	} else {
		m.w.line(decl + ";")
	}
	// The usage holds the rule's own name, so it takes its identity where it has one.
	if name != "" {
		m.declares(r, owner, writeName(name), "")
		m.declares(r, owner, writeName(def), "def")
	} else {
		m.declares(r, owner, writeName(def), "")
	}
	if parameter != "" {
		m.declares(r, owner, writeName(def)+"::"+writeName(parameter), "context")
	}
	m.add(r, verdictFor(note), m.v2Name(r), joinNotes("the constraint def "+def+" holds the specification as its result, asserted by the usage typed by it", note))
}

// ruleAsDef reports whether owned rule r is written as a constraint def with an
// asserted usage typed by it: a rule of a package, or of a classifier written as
// a definition a context parameter can be typed by. A constraint def's own rule
// reads its parameters, which no context parameter reaches, so it stays inline.
func (m *migration) ruleAsDef(r *sysmlv1.Element) bool {
	if !ruleDef(r) {
		return false
	}
	switch r.Parent.Type {
	case "Package", "Model", "Profile":
		return true
	}
	if cat, _ := m.classify(r.Parent); cat == catConstraintDef {
		return false
	}
	return m.definitionEnd(r.Parent)
}

// assertedRule writes an owned rule as an asserted constraint usage holding
// the specification as its body.
func (m *migration) assertedRule(r, spec *sysmlv1.Element) {
	expr, ok, note := m.valueExprAs(spec, m.scope, oneOf("Boolean", constraintYields))
	if !ok {
		m.unmappedExpr(r, spec, note)
		return
	}
	decl := "assert constraint"
	if m.nameOf(r) != "" {
		decl += " " + writeName(m.nameOf(r))
	}
	m.w.line(decl + " { " + expr + " }")
	m.add(r, verdictFor(note), m.v2Name(r), note)
}

// pair is one client–supplier pair of a dependency; a dependency with several
// clients or suppliers stands for every pair.
type pair struct{ client, supplier *sysmlv1.Element }

// dependencyPairs expands a dependency into the client–supplier pairs that can
// be written and the number that cannot; the note says why, for those.
func (m *migration) dependencyPairs(d *sysmlv1.Element) (pairs []pair, failed int, note string) {
	clients := m.model.Refs(d, "client")
	suppliers := m.model.Refs(d, "supplier")
	missing := m.dangling(d, "client", "supplier")
	if len(clients) == 0 || len(suppliers) == 0 {
		return nil, 1, joinNotes("the dependency's client or supplier is not in the document", missing)
	}
	external := 0
	for _, c := range clients {
		for _, s := range suppliers {
			if c.IsProxy() || s.IsProxy() {
				external++
				continue
			}
			pairs = append(pairs, pair{c, s})
		}
	}
	if external > 0 {
		missing = joinNotes(missing, fmt.Sprintf("%d pair(s) reach outside the document and are not written", external))
	}
	// Every pair with a dangling end fails too.
	total := (len(clients) + len(m.model.Unresolved(d, "client"))) * (len(suppliers) + len(m.model.Unresolved(d, "supplier")))
	return pairs, total - len(pairs), missing
}

// placement is the outcome of placing a relationship: the v2 target of each pair
// written, how many pairs could not be and why, and the pairs ending at activity nodes.
type placement struct {
	targets   []string
	failed    int
	notes     []string
	nodePairs []nodePair
	// pending are the pairs placed nowhere ahead of writing, written where
	// the relationship stands.
	pending []pair
}

// nodePair is a written pair with the activity nodes among its ends.
type nodePair struct {
	ends   []*sysmlv1.Element
	target string
}

// write counts a pair written at target; fail retracts one written at target.
func (pl *placement) write(target string) { pl.targets = append(pl.targets, target) }

func (pl *placement) fail(target string) {
	for i, t := range pl.targets {
		if t == target {
			pl.targets = append(pl.targets[:i], pl.targets[i+1:]...)
			break
		}
	}
	pl.failed++
}

// placeDependency registers, ahead of writing, a Satisfy, Verify, Expose or
// Conform in the body of the element each pair is written in, which may precede
// the dependency itself; the dependency's report entry is written where it stands.
func (m *migration) placeDependency(d *sysmlv1.Element) {
	switch {
	case has(d, "Expose"):
		m.placeExpose(d)
		return
	case has(d, "Conform"):
		m.placeConform(d)
		return
	case !has(d, "Satisfy", "Verify"):
		return
	}
	pl := &placement{}
	m.unplaced[d] = pl
	pairs, failed, note := m.dependencyPairs(d)
	pl.failed += failed
	if note != "" {
		pl.notes = append(pl.notes, note)
	}
	name := m.nameOf(d)
	for _, p := range pairs {
		var target, note string
		var ok bool
		if has(d, "Satisfy") {
			target, note, ok = m.satisfy(d, p.client, p.supplier, name)
		} else {
			target, note, ok = m.verify(d, p.client, p.supplier, name)
		}
		if ok {
			pl.write(target)
		} else {
			pl.failed++
		}
		if note != "" {
			pl.notes = append(pl.notes, note)
		}
	}
}

// placedName reserves name in scope's body for a Satisfy or Verify written
// there, distinct from the members and from any earlier pair of the same name;
// the note says when the name had to change.
func (m *migration) placedName(scope *sysmlv1.Element, name string) (string, string) {
	if name == "" {
		return "", ""
	}
	fresh := m.freshName(scope, name)
	if fresh != name {
		return fresh, "the pair in " + m.v2Name(scope) + " is named " + fresh + " so it stays distinct"
	}
	return fresh, ""
}

// dependency writes a dependency by the SysML stereotype it carries, one
// relationship per client–supplier pair.
func (m *migration) dependency(d *sysmlv1.Element) {
	if has(d, "Satisfy", "Verify", "Expose", "Conform") {
		m.relationship(d, m.unplaced[d])
		return
	}
	pl, pairs := m.unplaced[d], []pair(nil)
	if pl != nil {
		pairs = pl.pending
	} else {
		var failed int
		var note string
		pairs, failed, note = m.dependencyPairs(d)
		pl = &placement{failed: failed}
		if note != "" {
			pl.notes = append(pl.notes, note)
		}
	}
	if len(pairs) == 0 && len(pl.targets) == 0 {
		m.relationship(d, pl)
		return
	}
	placed := len(pl.targets)
	for i, p := range pairs {
		name := m.nameOf(d)
		if c := m.pairConn(d, p.client, p.supplier); c != nil && name != "" && !has(d, "DeriveReqt", "Allocate") {
			// The pair is written as its connection alone, named when it was planned.
			if c.name != name {
				pl.notes = append(pl.notes, fmt.Sprintf("pair %d is named %s so the pairs stay distinct", i+placed+1, c.name))
			}
		} else if name != "" {
			name = m.reservePairName(d, name)
			if i+placed > 0 || (name != m.nameOf(d) && len(m.connsOf(d)) > 0) {
				pl.notes = append(pl.notes, fmt.Sprintf("pair %d is named %s so the pairs stay distinct", i+placed+1, name))
			}
		}
		target, written, note := m.dependencyPair(d, pl, name, p.client, p.supplier)
		if written {
			pl.write(target)
		} else {
			pl.failed++
		}
		if note != "" {
			pl.notes = append(pl.notes, note)
		}
	}
	if len(pl.nodePairs) > 0 {
		m.nodeEnds[d] = pl
	} else {
		m.relationship(d, pl)
	}
}

// reservePairName reserves for a pair of d the name, or name with a numeric suffix, that
// neither is taken in the scope nor hides there what a reference may name.
func (m *migration) reservePairName(d *sysmlv1.Element, name string) string {
	seen := m.namesSeenFrom(m.scope)
	base := name
	for i := 2; m.nameTakenBut(d, m.scope, name) || seen[name] || m.referredPast(m.scope, name); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	m.takeFor(d, m.scope, name)
	return name
}

// namesSeenFrom is the names a reference written in scope's body or below it may resolve
// outside scope's own members, which a new member of scope so named would hide: the members
// of the enclosing scopes and what they, scope and the namespaces nested in it import.
func (m *migration) namesSeenFrom(scope *sysmlv1.Element) map[string]bool {
	seen := map[string]bool{}
	for _, r := range m.model.Roots {
		if !m.isLibrary(r) {
			seen[m.nameOf(r)] = true
		}
	}
	for _, s := range scopeChain(scope) {
		if s != scope {
			for _, c := range s.Children {
				seen[m.nameOf(c)] = true
			}
			for n := range m.taken[s] {
				seen[n] = true
			}
		}
		m.importedNames(s, seen)
	}
	if scope != nil {
		var walk func(*sysmlv1.Element)
		walk = func(e *sysmlv1.Element) {
			for _, c := range e.Children {
				m.importedNames(c, seen)
				walk(c)
			}
		}
		walk(scope)
	}
	delete(seen, "")
	return seen
}

// importedNames adds to seen the names ns imports: the written members of the packages
// it imports and the elements it imports, under their aliases.
func (m *migration) importedNames(ns *sysmlv1.Element, seen map[string]bool) {
	for _, p := range m.importedPackages(ns) {
		for _, c := range p.Children {
			if m.written(c) {
				seen[m.nameOf(c)] = true
			}
		}
	}
	for _, imp := range ns.Owned("elementImport") {
		if alias := imp.Attrs["alias"]; alias != "" {
			seen[alias] = true
		} else if t := m.model.Ref(imp, "importedElement"); t != nil && !t.IsProxy() && m.written(t) {
			seen[m.writtenName(t)] = true
		}
	}
}

// freshName returns name, or name with a numeric suffix, not yet taken in owner,
// and reserves it.
func (m *migration) freshName(owner *sysmlv1.Element, name string) string {
	return m.freshNameBut(nil, owner, name)
}

// freshNameBut is freshName for the declaration written for e, which may keep e's own name.
func (m *migration) freshNameBut(e, owner *sysmlv1.Element, name string) string {
	base := name
	for i := 2; m.nameTakenBut(e, owner, name); i++ {
		name = fmt.Sprintf("%s %d", base, i)
	}
	m.take(owner, name)
	return name
}

// relationship appends the one report entry of a relationship, leaving a trace
// comment where it stands when no pair was written.
func (m *migration) relationship(d *sysmlv1.Element, pl *placement) {
	v, target, note := pl.verdict()
	if v == Unmapped {
		m.unmapped(d, note)
		return
	}
	m.add(d, v, target, note)
}

// verdict derives a relationship's report entry from its placement: mapped when
// every pair was written, approximated when some were, unmapped when none.
func (pl *placement) verdict() (v Verdict, target, note string) {
	note = strings.Join(uniqueStrings(pl.notes), "; ")
	written := len(pl.targets)
	if written == 1 {
		target = pl.targets[0]
	}
	switch {
	case written == 0:
		return Unmapped, "", note
	case pl.failed > 0:
		return Approximated, target, fmt.Sprintf("%d of %d relationships written; %s", written, written+pl.failed, note)
	case written > 1:
		return Approximated, "", joinNotes(fmt.Sprintf("written as %d relationships, one per client–supplier pair", written), note)
	default:
		return verdictFor(note), target, note
	}
}

func uniqueStrings(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// dependencyPair writes one client–supplier pair of a dependency, returning the v2
// target written, if any, whether it was written, and a note; pl keeps its node ends.
func (m *migration) dependencyPair(d *sysmlv1.Element, pl *placement, name string, client, supplier *sysmlv1.Element) (string, bool, string) {
	if has(d, "DeriveReqt") {
		target, note := m.derive(d, name, client, supplier)
		return target, target != "", note
	}
	var nodes []*sysmlv1.Element
	for _, end := range []*sysmlv1.Element{client, supplier} {
		if !m.written(end) {
			return "", false, itsEnd + qualifiedName(end) + " is not migrated"
		}
		if act, _ := m.nodeGraph(end); act != nil {
			nodes = append(nodes, end)
		}
	}
	from, to := m.ref(client, m.scope), m.ref(supplier, m.scope)
	qualifiedFrom, qualifiedTo := m.qualifiedRef(client, m.scope), m.qualifiedRef(supplier, m.scope)
	allocationNote := ""
	if has(d, "Allocate") {
		if target, ok := m.allocationDef(d, name, client, supplier); ok {
			if len(nodes) > 0 {
				pl.nodePairs = append(pl.nodePairs, nodePair{nodes, target})
			}
			return target, true, ""
		}
		allocationNote = m.allocationFallbackNote(client, supplier)
	}
	if has(d, "Refine") {
		conn := m.pairConn(d, client, supplier)
		if conn == nil {
			conn = m.kindConnection(d, name, client, supplier, "refines")
		}
		if conn != nil {
			m.wroteEdgeAlso(d, conn.host, "connection", nil, conn.name)
			if len(nodes) > 0 {
				pl.nodePairs = append(pl.nodePairs, nodePair{nodes, conn.target(m)})
			}
			return conn.target(m), true, refineConnectionNote
		}
	}
	kw, kind, verb := "dependency", "", ""
	if has(d, "Allocate") && allocationNote == "" {
		kw = "allocation"
	} else {
		// The dependency's kind is in its name, which a diagram shows, not in a comment.
		kind, verb = dependencyKind(d)
	}
	if name == "" {
		if kind != "" {
			name = m.freshName(m.scope, spoken(from)+" "+verb+" "+spoken(to))
			m.synthesized[d] = true
		} else if base := m.edgeName(d, spoken(from)+" to "+spoken(to)); base != "" {
			name = m.freshName(m.scope, base)
		}
	}
	target := ""
	if name != "" {
		target = m.qualified(append(m.segments(m.scope), name))
	}
	m.wroteEdgeAlso(d, m.scope, kw, nil, name)
	if len(nodes) > 0 {
		pl.nodePairs = append(pl.nodePairs, nodePair{nodes, target})
	}
	decl := "dependency "
	if name != "" {
		decl += writeName(name) + fromKeyword
		m.madeUp(d, writeName(name))
	}
	decl += qualifiedFrom + " to " + qualifiedTo
	kept := func() { m.stereotypeAnnotationsKept(d, kind) }
	switch {
	case has(d, "Refine"):
		m.w.block(decl, func() {
			m.w.line("@ModelingMetadata::Refinement;")
			m.stereotypeAnnotations(d)
		})
		return target, true, ""
	case has(d, "Allocate") && allocationNote != "":
		m.w.block(decl, kept)
		return target, true, allocationNote
	case has(d, "Allocate"):
		alloc := "allocate " + from + " to " + to
		if name != "" {
			alloc = "allocation " + writeName(name) + " " + alloc
		}
		m.w.block(alloc, func() { m.stereotypeAnnotations(d) })
		return target, true, ""
	case has(d, "Trace"):
		m.w.block(decl, kept)
		return target, true, "a trace is written as a plain dependency named by its kind"
	case has(d, "Copy"):
		m.w.block(decl, kept)
		return target, true, "a copy is written as a plain dependency named by its kind; the text is not kept in step"
	}
	m.w.block(decl, kept)
	var names []string
	for _, s := range d.Stereotypes {
		if m.userStereotype(s.Definition) && !isStandard(s) {
			continue
		}
		names = append(names, "«"+s.Name+"»")
	}
	if len(names) > 0 {
		return target, true, strings.Join(names, " ") + " is written as a plain dependency"
	}
	return target, true, ""
}

// satisfy places `satisfy requirement` in the body of the satisfying block, or
// of the block owning the satisfying property, returning the v2 name written,
// a note, and whether it was written.
func (m *migration) satisfy(d, client, req *sysmlv1.Element, name string) (string, string, bool) {
	if rc, _ := m.classify(req); rc != catRequirement {
		return "", "the supplier " + qualifiedName(req) + " is not a requirement", false
	}
	scope, by := m.usageContext(client)
	if scope == nil {
		return "", "a satisfy whose client is a " + kindOf(client) + " has no v2 form", false
	}
	name, note := m.placedName(scope, name)
	if name == "" {
		if base := m.edgeName(d, "satisfy "+spoken(m.ref(req, scope))); base != "" {
			name = m.freshName(scope, base)
		}
	}
	m.extras[scope] = append(m.extras[scope], func() {
		m.wroteEdgeAlso(d, scope, "satisfy", nil, name)
		decl := "satisfy "
		if name != "" {
			decl += "requirement " + writeName(name) + " :> "
			m.madeUp(d, writeName(name))
		}
		decl += m.ref(req, scope)
		if by != "" {
			decl += " by " + by
		}
		m.w.block(decl, func() { m.stereotypeAnnotations(d) })
	})
	return m.placedTarget(scope, name), note, true
}

// placedTarget is the report target of a Satisfy or Verify written in scope:
// the usage itself when named, else the body it was written in.
func (m *migration) placedTarget(scope *sysmlv1.Element, name string) string {
	if name == "" {
		return m.v2Name(scope)
	}
	return m.qualified(append(m.segments(scope), name))
}

// usageContext finds the body a client's satisfy is written in: the
// classifier itself, or the classifier owning a property, satisfied `by` it.
func (m *migration) usageContext(client *sysmlv1.Element) (*sysmlv1.Element, string) {
	if client.Type == "Property" || client.Type == "Port" {
		if client.Parent == nil {
			return nil, ""
		}
		if cat, _ := m.classify(client.Parent); cat == catPartDef || cat == catOccurrenceDef || cat == catPortDef || cat == catConnectionDef {
			return client.Parent, writeName(m.nameFor(client))
		}
		return nil, ""
	}
	switch cat, _ := m.classify(client); cat {
	case catPartDef, catOccurrenceDef, catPortDef, catConnectionDef, catInstance, catConstraintDef:
		return client, ""
	}
	return nil, ""
}

// verify places `verify requirement` in the objective of the test case.
func (m *migration) verify(d, client, req *sysmlv1.Element, name string) (string, string, bool) {
	if rc, _ := m.classify(req); rc != catRequirement {
		return "", "the supplier " + qualifiedName(req) + " is not a requirement", false
	}
	if cc, _ := m.classify(client); cc != catVerificationDef {
		return "", "a verify whose client is not a test case has no v2 form", false
	}
	name, note := m.placedName(client, name)
	if name == "" {
		if base := m.edgeName(d, "verify "+spoken(m.ref(req, client))); base != "" {
			name = m.freshName(client, base)
		}
	}
	if m.shownEdges[d] && m.objectives[client] == "" {
		m.objectives[client] = m.freshName(client, "objective")
	}
	var nest []string
	if objective := m.objectives[client]; objective != "" {
		nest = []string{objective}
	}
	m.extras[client] = append(m.extras[client], func() {
		m.wroteEdgeAlso(d, client, "verify", nest, name)
		decl := "verify "
		if name != "" {
			decl += "requirement " + writeName(name) + " :> "
			m.madeUp(d, writeName(name))
		}
		m.w.block(decl+m.ref(req, client), func() { m.stereotypeAnnotations(d) })
	})
	if name == "" {
		return m.v2Name(client), note, true
	}
	return m.qualified(append(append(m.segments(client), nest...), name)), note, true
}

// definitionEnd reports whether e is written as a v2 definition, which an
// allocation usage cannot take as an end: only a feature is a usage end.
func (m *migration) definitionEnd(e *sysmlv1.Element) bool {
	if m.asUsage[e] || m.selfUsage(e) {
		return false
	}
	if op := m.methodOf[e]; op != nil && m.asUsage[op] {
		return false
	}
	return m.isDefinition(e)
}

// allocationFallbackNote explains which feature cannot type an allocation end.
func (m *migration) allocationFallbackNote(client, supplier *sysmlv1.Element) string {
	if m.packageFeature(client) && m.packageFeature(supplier) {
		return ""
	}
	var notes []string
	for _, e := range []*sysmlv1.Element{client, supplier} {
		owner, _, _, ok := m.allocationEnd(e)
		if ok {
			continue
		}
		if m.packageFeature(e) {
			notes = append(notes, itsEnd+qualifiedName(e)+" is a feature of a package, which no allocation end can be typed by, so a plain dependency stands for it")
		} else if owner != nil {
			notes = append(notes, itsEnd+qualifiedName(e)+" has no feature path relative to its enclosing written definition, so a plain dependency stands for it")
		} else {
			notes = append(notes, itsEnd+qualifiedName(e)+" has no enclosing written definition to type an allocation end, so a plain dependency stands for it")
		}
	}
	return strings.Join(notes, "; ")
}

// allocationEnd returns the written definition that types an allocation end,
// its feature chain from that definition, and whether e is the definition.
func (m *migration) allocationEnd(e *sysmlv1.Element) (owner *sysmlv1.Element, chain string, definition, ok bool) {
	if m.definitionEnd(e) {
		return e, "", true, true
	}
	for p := e.Parent; p != nil; p = p.Parent {
		if m.definitionEnd(p) && m.written(p) {
			segments, owner := m.segments(e), m.segments(p)
			if len(segments) <= len(owner) || !slices.Equal(segments[:len(owner)], owner) {
				return p, "", false, false
			}
			chain := make([]string, len(segments)-len(owner))
			for i, name := range segments[len(owner):] {
				chain[i] = writeName(name)
			}
			return p, strings.Join(chain, "."), false, true
		}
	}
	return nil, "", false, false
}

// allocationDef writes an allocation between definitions and their features,
// returning its qualified name and whether both ends can be typed.
func (m *migration) allocationDef(d *sysmlv1.Element, name string, client, supplier *sysmlv1.Element) (string, bool) {
	clientType, clientPath, clientDefinition, clientOK := m.allocationEnd(client)
	supplierType, supplierPath, supplierDefinition, supplierOK := m.allocationEnd(supplier)
	if !clientOK || !supplierOK {
		return "", false
	}
	from, to := m.ref(client, m.scope), m.ref(supplier, m.scope)
	if name == "" {
		base := spoken(from) + " to " + spoken(to)
		if edge := m.edgeName(d, base); edge != "" {
			base = edge
		}
		name = m.freshName(m.scope, base)
		m.synthesized[d] = true
	} else {
		m.take(m.scope, name)
	}
	m.wroteEdgeAlso(d, m.scope, "allocation def", nil, name)
	m.madeUp(d, writeName(name))
	m.w.block("allocation def "+writeName(name), func() {
		m.w.line("end :>> source : " + m.ref(clientType, m.scope) + ";")
		m.w.line("end :>> target : " + m.ref(supplierType, m.scope) + ";")
		if !clientDefinition || !supplierDefinition {
			fromEnd, toEnd := "source", "target"
			if !clientDefinition {
				fromEnd += "." + clientPath
			}
			if !supplierDefinition {
				toEnd += "." + supplierPath
			}
			m.w.line("allocate " + fromEnd + " to " + toEnd + ";")
		}
		m.stereotypeAnnotations(d)
	})
	segs := append(m.segments(m.scope), name)
	if m.scope == nil {
		segs = []string{name}
	}
	return m.qualified(segs), true
}

// derive writes a requirement derivation as a connection def specializing the
// library's Derivation, with the original and derived requirements as ends.
func (m *migration) derive(d *sysmlv1.Element, name string, derived, original *sysmlv1.Element) (string, string) {
	dc, _ := m.classify(derived)
	oc, _ := m.classify(original)
	if dc != catRequirement || oc != catRequirement {
		return "", "both ends of a derive must be requirements"
	}
	if name == "" {
		name = m.freshName(m.scope, "Derive "+derived.Name)
		m.synthesized[d], m.givesWay[d] = true, true
	} else {
		m.take(m.scope, name)
	}
	if _, ok := m.names[d]; !ok && d.Name == "" {
		m.names[d] = name
	}
	m.w.block("connection def "+writeName(name)+" :> RequirementDerivation::Derivation", func() {
		m.w.line("end #RequirementDerivation::original originalRequirement" + m.typing(original) + m.ref(original, d) + ";")
		m.w.line("end #RequirementDerivation::derive derivedRequirement" + m.typing(derived) + m.ref(derived, d) + ";")
		m.stereotypeAnnotations(d)
	})
	m.wroteEdgeAlso(d, m.scope, "derivation", nil, name)
	m.declaresBeside(d, d, "originalRequirement", "original")
	m.declaresBeside(d, d, "derivedRequirement", "derived")
	segs := append(m.segments(m.scope), name)
	if m.scope == nil {
		segs = []string{name}
	}
	return m.qualified(segs), ""
}

// comments writes the comments documenting e: the first as doc, the rest as
// comments, and a comment annotating other elements as `comment about`.
func (m *migration) comments(e *sysmlv1.Element) { m.writeComments(e, true) }

// writeComments writes e's comments; the first becomes doc only when e has no
// doc yet.
func (m *migration) writeComments(e *sysmlv1.Element, first bool) {
	var doc *sysmlv1.Element
	if first {
		doc = m.docComment(e)
	}
	for _, c := range e.Owned("ownedComment") {
		if m.framed[c] {
			if info := m.concerns[c]; info != nil && info.homed && c.Parent == e {
				m.writeConcern(c)
			}
			continue
		}
		about := m.model.Refs(c, "annotatedElement")
		missing := m.dangling(c, "annotatedElement")
		text := m.commentBody(c)
		if text == "" {
			m.add(c, Skipped, "", emptyComment)
			continue
		}
		if note := m.concernCommentFallback(c); note != "" {
			m.downgrade(c, note)
		}
		if m.annotatesOthers(c, e) {
			scope := m.scope
			m.w.hole(func() { m.commentAbout(c, about, text, missing, scope) })
			continue
		}
		if c == doc {
			m.w.lines(prefixFirst("doc ", commentLines(text)))
		} else {
			m.w.lines(prefixFirst(commentPrefix, commentLines(text)))
		}
		m.add(c, verdictFor(missing), "", missing)
	}
}

// writeConcern writes a homed concern comment as a named usage at its owner.
func (m *migration) writeConcern(c *sysmlv1.Element) {
	name := m.names[c]
	if name == "" {
		name = m.nameFor(c)
	}
	m.madeUp(c, writeName(name))
	m.w.block("concern "+writeName(name), func() {
		if text := m.commentBody(c); text != "" {
			m.w.lines(prefixFirst("doc ", commentLines(text)))
		}
		m.w.line("subject;")
		for _, s := range m.concerns[c].stakeholders {
			m.stakeholder(c, s.ID)
		}
	})
	note := ""
	if m.commentBody(c) == "" {
		note = emptyComment
	}
	if m.annotatesOthers(c, c.Parent) {
		note = joinNotes(note, "a v2 concern annotates nothing, so the comment's annotations are not carried")
	}
	m.add(c, verdictFor(note), m.v2Name(c), note)
}

// docComment is the comment e's body writes as doc: the first with text that
// annotates nothing but e and frames no concern; nil when there is none.
func (m *migration) docComment(e *sysmlv1.Element) *sysmlv1.Element {
	for _, c := range e.Owned("ownedComment") {
		if !m.framed[c] && m.commentBody(c) != "" && !m.annotatesOthers(c, e) {
			return c
		}
	}
	return nil
}

// annotatesOthers reports whether c annotates an element other than e, which
// makes it a `comment about` rather than e's own doc or comment.
func (m *migration) annotatesOthers(c, e *sysmlv1.Element) bool {
	for _, a := range m.model.Refs(c, "annotatedElement") {
		if a != e {
			return true
		}
	}
	return false
}

// documentation is the first doc e's v2 declaration carries: a requirement's
// text, else its doc comment, else a viewpoint's purpose; "" for none.
func (m *migration) documentation(e *sysmlv1.Element) string {
	if vertexBase(e) != "" || e.Role == "node" || e.Type == "Region" && e.Role == "region" {
		return ""
	}
	if cat, _ := m.classify(e); cat == catRequirement {
		if text := requirementText(e); text != "" {
			return m.proseText(text, e)
		}
	}
	if c := m.docComment(e); c != nil {
		return m.commentBody(c)
	}
	return m.viewpointDoc(e)
}

// commentAbout writes a `comment about` other elements from inside scope's body
// once the whole model is written, when every member the writers name is known.
func (m *migration) commentAbout(c *sysmlv1.Element, about []*sysmlv1.Element, text, missing string, scope *sysmlv1.Element) {
	refs := make([]string, 0, len(about))
	var omitted []string
	for _, a := range about {
		if !m.written(a) {
			omitted = append(omitted, describe(a))
			continue
		}
		refs = append(refs, m.qualifiedRef(a, scope))
	}
	if len(refs) == 0 {
		m.w.lines(prefixFirst(commentPrefix, commentLines(text)))
	} else {
		m.w.lines(prefixFirst("comment about "+strings.Join(refs, ", ")+" ", commentLines(text)))
	}
	note := missing
	if len(omitted) > 0 {
		note = joinNotes(note, "the comment also annotates "+strings.Join(omitted, ", ")+", which has no v2 declaration in the document and is not written as a subject")
	}
	m.add(c, verdictFor(note), "", note)
}

// comment writes a comment found outside the ownedComment role.
func (m *migration) comment(c *sysmlv1.Element) {
	text := m.commentBody(c)
	if text == "" {
		m.add(c, Skipped, "", emptyComment)
		return
	}
	if note := m.concernCommentFallback(c); note != "" {
		m.downgrade(c, note)
	}
	m.w.lines(prefixFirst(commentPrefix, commentLines(text)))
	m.add(c, Mapped, "", "")
}

func prefixFirst(prefix string, lines []string) []string {
	out := make([]string, len(lines))
	copy(out, lines)
	out[0] = prefix + out[0]
	return out
}

// classifyingStereotypes are the SysML profile stereotypes the mapping
// consumes; any other applied stereotype is marked as applied.
var classifyingStereotypes = map[string]bool{
	"Block": true, "InterfaceBlock": true, "ConstraintBlock": true, "ValueType": true, "Unit": true,
	"QuantityKind": true, "Requirement": true, "AbstractRequirement": true, "Satisfy": true, "Verify": true,
	"DeriveReqt": true, "Refine": true, "Trace": true, "Copy": true, "Allocate": true, "TestCase": true,
	"FlowPort": true, "FullPort": true, "ProxyPort": true, "FlowProperty": true, "BindingConnector": true,
	"NestedConnectorEnd": true, "ItemFlow": true, "Stakeholder": true, "View": true, "Viewpoint": true,
}

// consumedTags are the tags of the classifying stereotypes the mapping reads;
// any other tag of theirs has no v2 form.
var requirementTags = map[string]bool{"Id": true, "id": true, "ID": true, "Text": true, "text": true}

var consumedTags = map[string]map[string]bool{
	"FlowProperty":       {"direction": true},
	"FlowPort":           {"direction": true},
	"NestedConnectorEnd": {"propertyPath": true},
	"View":               {"viewpoint": true, "viewPoint": true},
	"Stakeholder":        {"concernList": true},
	"Viewpoint": {"stakeholder": true, "purpose": true, "concern": true, "concernList": true,
		"language": true, "method": true, "presentation": true},
}

// stereotypeAnnotations writes, in the body of e, what its applied stereotypes
// leave to say: its metadata usages, then the markers of the rest.
func (m *migration) stereotypeAnnotations(e *sysmlv1.Element) {
	m.metadataUsages(e)
	m.appliedStereotypes(e, true, "")
}

// stereotypeAnnotationsKept is stereotypeAnnotations for an element whose v2
// form is the standard stereotype kind's without saying so, which is marked too.
func (m *migration) stereotypeAnnotationsKept(e *sysmlv1.Element, kind string) {
	m.metadataUsages(e)
	m.appliedStereotypes(e, true, kind)
}

// stereotypeMarkers writes, in the body of e, the markers of the stereotype
// applications e's v2 form does not carry; the metadata usages are written elsewhere.
func (m *migration) stereotypeMarkers(e *sysmlv1.Element) {
	m.appliedStereotypes(e, true, "")
}

// stereotypeNotes reports the stereotype applications of e that nothing
// carries: e is written as no member of its own, so there is no body to mark.
func (m *migration) stereotypeNotes(e *sysmlv1.Element) {
	m.appliedStereotypes(e, false, "")
}

// annotated lists the applications on e that the mapping does not consume
// whole: the tool's own markers say nothing a v2 reader needs.
func (m *migration) annotated(e *sysmlv1.Element) []*sysmlv1.Stereotype {
	var out []*sysmlv1.Stereotype
	for _, s := range e.Stereotypes {
		if m.isConstraintParameterMarker(e, s) || m.isPropertyKindMarker(e, s) || isSimulationConfig(s) || m.writesTypeModifier(e, s) {
			continue
		}
		out = append(out, s)
	}
	return out
}

// metadataApplied reports whether application s is written as a metadata
// usage: a user stereotype the document defines, whose standard generals, if
// any, classify the element instead.
func (m *migration) metadataApplied(s *sysmlv1.Stereotype) bool {
	return !isStandard(s) && m.userStereotype(s.Definition)
}

// metadataUsages writes, in the body of e, the applications of user
// stereotypes as metadata usages carrying the tags no standard general consumes.
func (m *migration) metadataUsages(e *sysmlv1.Element) {
	for _, s := range m.annotated(e) {
		if !m.metadataApplied(s) {
			continue
		}
		_, consumed := m.consumes(s)
		m.consumeMeasureTags(e, s, consumed)
		m.metadataUsage(e, s, consumed)
	}
}

// appliedStereotypeFQN names the marker recording a stereotype application
// the annotated element's v2 form does not carry; see appliedStereotype.
const appliedStereotypeFQN = "MigrationMetadata::AppliedStereotype"

// appliedStereotypes marks, in the open body of e, the stereotype applications
// e's v2 form does not carry (kind, tags no v2 feature holds, profiles the
// document does not define); write false only reports them.
func (m *migration) appliedStereotypes(e *sysmlv1.Element, write bool, kind string) {
	var outside []string
	byNamespace := map[string][]string{}
	kindMarked := false
	kindCommented := false
	for _, s := range m.annotated(e) {
		if m.metadataApplied(s) {
			continue
		}
		classifying, consumed := m.consumes(s)
		m.consumeMeasureTags(e, s, consumed)
		tags := m.unconsumedTags(s, classifying, consumed)
		if classifying {
			kindMarked = m.classifyingApplication(e, s, tags, kind, write) || kindMarked
			continue
		}
		outsider := s.Definition == nil && toolProfile(s.Namespace) == "" && !readsTypeModifier(e, s) && !sysmlv1.IsDocGenProfile(s.Namespace)
		if write {
			profile := ""
			if outsider {
				profile = s.Namespace
			}
			m.appliedStereotype(e, s.Name, profile, tags)
			if s.Name == kind && isStandard(s) {
				kindCommented = true
			}
		}
		if outsider {
			if byNamespace[s.Namespace] == nil {
				outside = append(outside, s.Namespace)
			}
			byNamespace[s.Namespace] = append(byNamespace[s.Namespace], "«"+s.Name+"»")
		}
	}
	if kind != "" && !kindMarked && write {
		m.unmarkedKind(e, kind, kindCommented)
	}
	m.noteOutsideProfiles(e, outside, byNamespace, write)
}

// unmarkedKind marks e's kind where no classifying application did: as an applied
// stereotype, or under strict as a loss unless a comment already carries it.
func (m *migration) unmarkedKind(e *sysmlv1.Element, kind string, commented bool) {
	if !m.strict {
		m.appliedStereotype(e, kind, "", nil)
		return
	}
	if !commented {
		m.strictStereotypeLoss(e, kind, "", nil, false)
		m.note(e, "omitted annotation represents the standard dependency kind «"+kind+"»")
	}
}

// noteOutsideProfiles notes the profiles outside the document whose applications e
// carries, the standard's apart from the rest.
func (m *migration) noteOutsideProfiles(e *sysmlv1.Element, outside []string, byNamespace map[string][]string, write bool) {
	// The SysML profile is the standard's, which no document has to define.
	var standard, foreign []string
	for _, ns := range outside {
		if sysmlv1.IsSysMLNamespace(ns) {
			standard = append(standard, ns)
		} else {
			foreign = append(foreign, ns)
		}
	}
	if len(standard) > 0 {
		m.note(e, outsideProfilesNote(standard, byNamespace, write, m.strict, true))
	}
	if len(foreign) > 0 {
		m.note(e, outsideProfilesNote(foreign, byNamespace, write, m.strict, false))
	}
}

// unconsumedTags words the tag values of s no v2 feature holds, sorted by tag.
func (m *migration) unconsumedTags(s *sysmlv1.Stereotype, classifying bool, consumed map[string]bool) []string {
	var tags []string
	for k, vs := range s.Tags {
		if classifying && consumed[k] {
			continue
		}
		tags = append(tags, k+" = "+strings.Join(m.tagValues(vs), ", "))
	}
	sort.Strings(tags)
	return tags
}

// classifyingApplication marks the classifying stereotype s applied to e where
// e's v2 form does not carry it; it reports whether s names e's kind.
func (m *migration) classifyingApplication(e *sysmlv1.Element, s *sysmlv1.Stereotype, tags []string, kind string, write bool) bool {
	// A specialization's own name («Subsystem» :> «Block») is not what classified e, so it is marked.
	if len(tags) == 0 && s.Name != kind && classifyingStereotypes[s.Name] {
		return false
	}
	if write && (len(tags) > 0 || !m.strict || s.Name != kind) {
		m.appliedStereotype(e, s.Name, "", tags)
	} else if write && m.strict {
		m.strictStereotypeLoss(e, s.Name, "", tags, false)
	}
	if len(tags) > 0 {
		m.downgrade(e, "«"+s.Name+"» "+strings.Join(tags, "; ")+" has no v2 form")
	}
	return s.Name == kind
}

// outsideProfilesNote words the applications with no definition to read, grouped by profile, and what
// became of them: sysml says the profiles are SysML's own, else they are ones the document does not define.
func outsideProfilesNote(outside []string, byNamespace map[string][]string, write, strict, sysml bool) string {
	var parts []string
	for _, ns := range outside {
		parts = append(parts, strings.Join(byNamespace[ns], " ")+fromKeyword+ns)
	}
	one, many := " is applied from a profile the document does not define; the application ", " are applied from profiles the document does not define; the applications "
	if sysml {
		one, many = " is a SysML stereotype the migration gives no v2 form; the application ", " are SysML stereotypes the migration gives no v2 form; the applications "
	}
	switch {
	case !write:
		one, many = one+"is dropped: its element is written as no member of its own", many+"are dropped: their element is written as no member of its own"
	case strict:
		one, many = one+"is noted in a comment", many+"are noted in comments"
	default:
		one, many = one+"is kept as metadata", many+"are kept as metadata"
	}
	verdict := one
	if len(outside) > 1 || len(byNamespace[outside[0]]) > 1 {
		verdict = many
	}
	return strings.Join(parts, " and ") + verdict
}

// strictStereotypeLoss distinguishes a comment's retained text from omitted
// structured metadata on the source element's existing report entry.
func (m *migration) strictStereotypeLoss(e *sysmlv1.Element, stereotype, profile string, tags []string, comment bool) {
	note := "strict mode omits structured AppliedStereotype metadata for «" + stereotype + "»"
	if comment {
		note += "; stereotype name retained as comment text"
		if len(tags) > 0 {
			note += "; tag text retained in comment: " + strings.Join(tags, "; ")
		}
	} else {
		note += "; stereotype annotation omitted entirely"
	}
	if profile != "" {
		note += "; profile URI omitted: " + profile
	}
	m.downgrade(e, note)
}

// appliedStereotype marks the element whose body is open as having carried
// stereotype: an AppliedStereotype metadata usage, or a line comment under -strict.
func (m *migration) appliedStereotype(e *sysmlv1.Element, stereotype, profile string, tags []string) {
	if m.strict {
		m.strictStereotypeLoss(e, stereotype, profile, tags, true)
		text := "applied stereotype «" + stereotype + "»"
		if len(tags) > 0 {
			text += ": " + strings.Join(tags, "; ")
		}
		// A line comment ends at any line terminator, a lone CR included.
		for _, line := range strings.Split(strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(text), "\n") {
			m.w.line("// " + line)
		}
		return
	}
	prefix := ""
	if m.shadowsLibrary("MigrationMetadata", m.scope) {
		prefix = "$::"
	}
	m.w.block("@"+prefix+appliedStereotypeFQN, func() {
		m.w.line("stereotype = " + source.StandardStringText(stereotype) + ";")
		if profile != "" {
			m.w.line("profile = " + source.StandardStringText(profile) + ";")
		}
		literals := make([]string, len(tags))
		for i, t := range tags {
			literals[i] = source.StandardStringText(t)
		}
		switch len(literals) {
		case 0:
		case 1:
			m.w.line("tags = " + literals[0] + ";")
		default:
			m.w.line("tags = (" + strings.Join(literals, ", ") + ");")
		}
	})
}

// dependencyVerbs read the standard stereotype of a dependency kept as a plain
// dependency into its kind name, 'A traces B'; one not listed reads as itself.
var dependencyVerbs = map[string]string{
	"Trace": "traces", "Copy": "copies", "Refine": "refines", "Allocate": "allocated to", "Derive": "derived from",
	"Realization": "realizes", "Use": "uses", "Create": "creates", "Call": "calls", "Send": "sends",
	"Instantiate": "instantiates", "Substitute": "substitutes",
}

// dependencyKind is the standard stereotype dependency d is kept as, and the
// verb its kind name reads with; "" for an unstereotyped dependency.
func dependencyKind(d *sysmlv1.Element) (kind, verb string) {
	for _, s := range d.Stereotypes {
		for _, n := range standardNames(s) {
			if v, ok := dependencyVerbs[n]; ok {
				return n, v
			}
		}
	}
	for _, s := range d.Stereotypes {
		if names := standardNames(s); len(names) > 0 {
			return names[0], "«" + names[0] + "»"
		}
	}
	return "", ""
}

// consumes reports whether the mapping classifies an element by the standard
// stereotypes application s carries, and the tags of those it reads.
func (m *migration) consumes(s *sysmlv1.Stereotype) (classifying bool, consumed map[string]bool) {
	consumed = map[string]bool{}
	for _, n := range standardNames(s) {
		if classifyingStereotypes[n] {
			classifying = true
		}
		for k := range consumedTags[n] {
			consumed[k] = true
		}
		if isRequirementStereotype(n) {
			for k := range requirementTags {
				consumed[k] = true
			}
		}
	}
	return classifying, consumed
}

// isConstraintParameterMarker recognises MagicDraw's «ConstraintParameter» marker,
// which the `in` direction already says; a user profile's same-named stereotype is kept.
func (m *migration) isConstraintParameterMarker(e *sysmlv1.Element, s *sysmlv1.Stereotype) bool {
	if s.Name != "ConstraintParameter" || len(s.Tags) > 0 || e.Parent == nil ||
		!isMagicDrawCustomization(s.Namespace) {
		return false
	}
	cat, _ := m.classify(e.Parent)
	return cat == catConstraintDef
}

// propertyKindMarkers are the tagless markers MagicDraw's SysML customization
// applies to a UML Property, each by the kind of usage the property is written as.
var propertyKindMarkers = map[string]string{
	"ValueProperty":      "attribute",
	"PartProperty":       "part",
	"SharedProperty":     "ref",
	"ReferenceProperty":  "ref",
	"ConstraintProperty": "constraint",
}

// isPropertyKindMarker recognises MagicDraw's marker of a property's kind, which
// the usage's keyword already says; a same-named stereotype from elsewhere is kept.
func (m *migration) isPropertyKindMarker(e *sysmlv1.Element, s *sysmlv1.Stereotype) bool {
	kind := propertyKindMarker(e, s)
	if kind == "" || e.Parent == nil {
		return false
	}
	owner, _ := m.classify(e.Parent)
	kw, prefix, _ := m.featureKeyword(e, owner)
	if owner == catConstraintDef && kind == "part" {
		kind = "ref" // a constraint parameter is a reference by necessity
	}
	return usageKind(kw, prefix) == kind
}

// propertyKindMarker is the kind of usage MagicDraw's marker s says property e
// is, or empty when s is not such a marker.
func propertyKindMarker(e *sysmlv1.Element, s *sysmlv1.Stereotype) string {
	kind, ok := propertyKindMarkers[s.Name]
	if !ok || len(s.Tags) > 0 || e.Type != "Property" || !isMagicDrawCustomization(s.Namespace) {
		return ""
	}
	return kind
}

// markedPropertyKind is the kind MagicDraw's marker on property e gives it, if any.
func (m *migration) markedPropertyKind(e *sysmlv1.Element) string {
	for _, s := range e.Stereotypes {
		if kind := propertyKindMarker(e, s); kind != "" {
			return kind
		}
	}
	return ""
}

// usageKind is the kind of property a usage keyword and its `ref ` prefix express.
func usageKind(kw, prefix string) string {
	switch {
	case prefix == "ref ", kw == "ref":
		return "ref"
	case kw == "item":
		return "part"
	}
	return kw
}

// tagValues writes tag values, an element reference by the element's name.
func (m *migration) tagValues(vs []string) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		if t := m.model.Lookup(v); t != nil && t.Name != "" {
			v = qualifiedName(t)
		}
		out[i] = v
	}
	return out
}

func isRequirementStereotype(name string) bool {
	for _, r := range requirementStereotypes {
		if r == name {
			return true
		}
	}
	return false
}

// unmapped records an element with no v2 form and keeps a trace of it as a
// comment where it would have been written.
func (m *migration) unmapped(e *sysmlv1.Element, note string) {
	note = joinNotes(note, m.stereotypeSummary(e))
	m.w.lines(commentLines("not migrated: " + kindOf(e) + " " + describe(e) + " — " + note))
	m.add(e, Unmapped, "", note)
}

// stereotypeSummary lists every stereotype applied to e with its tags, so an
// element left behind keeps its metadata; "" when none is applied.
func (m *migration) stereotypeSummary(e *sysmlv1.Element) string {
	var parts []string
	for _, s := range e.Stereotypes {
		var tags []string
		for k, vs := range s.Tags {
			tags = append(tags, k+" = "+strings.Join(m.tagValues(vs), ", "))
		}
		sort.Strings(tags)
		part := "«" + s.Name + "»"
		if len(tags) > 0 {
			part += " (" + strings.Join(tags, "; ") + ")"
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return ""
	}
	return "applied stereotypes " + strings.Join(parts, ", ")
}

// unmappedExpr records a constraint whose expression has no v2 form, keeping
// its text; one whose Expression tree is blank is notation only and skipped.
func (m *migration) unmappedExpr(r, spec *sysmlv1.Element, note string) {
	if blankTree(spec) {
		m.add(r, Skipped, "", "the constraint is notation only: "+note)
		return
	}
	m.w.lines(commentLines("not migrated: " + kindOf(r) + " " + describe(r) + " " + describeValue(spec) + " — " + note))
	m.add(r, Unmapped, "", note)
}

func describe(e *sysmlv1.Element) string {
	if e.Name != "" {
		return "'" + e.Name + "'"
	}
	return "(" + e.ID + ")"
}

// describeValue shows a value specification's text for a comment.
func describeValue(v *sysmlv1.Element) string {
	if v.Type == "OpaqueExpression" {
		body, lang := opaqueBody(v)
		if lang != "" {
			return "{" + lang + "} " + body
		}
		return body
	}
	if v.Type == "Expression" || v.Type == "StringExpression" {
		return treeText(v)
	}
	if val, ok := v.Attrs["value"]; ok {
		return val
	}
	return "<" + v.Type + ">"
}
