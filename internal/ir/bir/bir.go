// Package bir is the closed behavior IR: the lowered action and state machine graphs as
// tables whose every reference is an index into a table of the same artifact.
package bir

// Version is the version of the canonical per-behavior form.
const Version = 2

// ModelVersion is the version of the canonical whole-model form.
const ModelVersion = 3

// The kinds of artifact.
const (
	KindAction       = "action"
	KindStateMachine = "stateMachine"
)

// ElementRef is a 1-based element index; in a model the high bit selects the library table.
type ElementRef uint32

// ScopeRef is the 1-based position of a record of Artifact.Scopes; 0 names none.
type ScopeRef uint32

// FlowRef is the 1-based position of a record of Artifact.Flows; 0 names none.
type FlowRef uint32

// NodeID is the 1-based position of a node in its flow's Nodes; 0 names none.
type NodeID uint32

// ExprID is the 1-based position of an expression in its own table; 0 names none.
type ExprID uint32

// StateID, RegionID, PseudoID, TransitionID, EntryID and TerminateID are 1-based positions
// in the machine's States, Regions, Pseudostates, Transitions, EntryTransitions and Terminates.
type (
	StateID      uint32
	RegionID     uint32
	PseudoID     uint32
	TransitionID uint32
	EntryID      uint32
	TerminateID  uint32
)

// ExprRef names one expression: the 1-based position of its table in
// Artifact.Expressions and its 1-based position in that table.
type ExprRef struct {
	Table uint32 `json:"table"`
	ID    uint32 `json:"id"`
}

// The kinds of vertex a VertexRef names.
const (
	VertexState       = "state"
	VertexPseudostate = "pseudostate"
	VertexTerminate   = "terminate"
)

// VertexRef names a vertex of the machine: a state, a pseudostate or a terminate
// action by its 1-based position in the table Kind names.
type VertexRef struct {
	Kind  string `json:"kind"`
	Index uint32 `json:"index"`
}

// NodeRef names a node of a flow of the artifact.
type NodeRef struct {
	Flow FlowRef `json:"flow"`
	Node NodeID  `json:"node"`
}

// EdgeRef names a succession: the node it leaves and its 1-based position among that node's.
type EdgeRef struct {
	Node NodeID `json:"node"`
	Edge uint32 `json:"edge"`
}

// Artifact is one lowered behavior in closed form.
type Artifact struct {
	Version int    `json:"version"`
	Kind    string `json:"kind"`
	// Root is the flow an action artifact runs; 0 for a state machine, which runs Machine.
	Root        FlowRef   `json:"root,omitempty"`
	Elements    []Element `json:"elements"`
	Scopes      []Scope   `json:"scopes"`
	Expressions [][]Expr  `json:"expressions"`
	Flows       []Flow    `json:"flows"`
	Machine     *Machine  `json:"machine,omitempty"`
}

// Element is a model element a record names: what name resolution answered at lowering.
type Element struct {
	Name          string `json:"name,omitempty"`
	QualifiedName string `json:"qualifiedName,omitempty"`
	Kind          string `json:"kind"`
	Keyword       string `json:"keyword,omitempty"`
}

// Scope is a namespace names written in a record resolve in.
type Scope struct {
	Owner     ElementRef `json:"owner,omitempty"`
	Parent    ScopeRef   `json:"parent,omitempty"`
	BodyLocal bool       `json:"bodyLocal,omitempty"`
}

// Origin names a record the way a message or a trace does.
type Origin struct {
	Path    string `json:"path,omitempty"`
	Element string `json:"element,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Name    string `json:"name,omitempty"`
}

// Name is a name as written with the element lowering resolved it to, 0 where only a run can tell.
type Name struct {
	Name    string     `json:"name,omitempty"`
	Element ElementRef `json:"element,omitempty"`
}

// Expr is one lowered expression; Args, Result and the table they index are its own table's.
type Expr struct {
	Kind     string   `json:"kind"`
	Op       string   `json:"op,omitempty"`
	Bracket  bool     `json:"bracket,omitempty"`
	Global   bool     `json:"global,omitempty"`
	Receiver bool     `json:"receiver,omitempty"`
	Applied  bool     `json:"applied,omitempty"`
	Args     []ExprID `json:"args,omitempty"`
	Named    []Name   `json:"named,omitempty"`
	Ref      *Name    `json:"ref,omitempty"`
	Path     []Name   `json:"path,omitempty"`
	Chain    []Name   `json:"chain,omitempty"`
	Params   []Name   `json:"params,omitempty"`
	Result   ExprID   `json:"result,omitempty"`
	Locals   int      `json:"locals,omitempty"`
	// Bool is the value of a Boolean literal; Text a numeric literal as written or a string's text.
	Bool  *bool    `json:"bool,omitempty"`
	Text  string   `json:"text,omitempty"`
	Scope ScopeRef `json:"scope,omitempty"`
}

// Multiplicity is a declared multiplicity, its bounds as expressions.
type Multiplicity struct {
	Lower *ExprRef `json:"lower,omitempty"`
	Upper *ExprRef `json:"upper,omitempty"`
	Range bool     `json:"range,omitempty"`
}

// Feature is a parameter or attribute a flow, a node, a state or a behavior declares.
type Feature struct {
	Name      string     `json:"name,omitempty"`
	Direction string     `json:"direction,omitempty"`
	IsResult  bool       `json:"isResult,omitempty"`
	Type      string     `json:"type,omitempty"`
	Value     *ExprRef   `json:"value,omitempty"`
	Binding   bool       `json:"binding,omitempty"`
	Optional  bool       `json:"optional,omitempty"`
	Element   ElementRef `json:"element,omitempty"`
	Scope     ScopeRef   `json:"scope,omitempty"`
	Shadowed  bool       `json:"shadowed,omitempty"`
	// DeclaredIn is the scope an inherited attribute of a machine was written in.
	DeclaredIn ScopeRef `json:"declaredIn,omitempty"`
}

// Flow is one action graph: a root action, a nested flow, a block's flow or a deferred body.
type Flow struct {
	Scope ScopeRef `json:"scope,omitempty"`
	// Expressions is the 1-based position of the table the flow's own records index.
	Expressions   uint32       `json:"expressions,omitempty"`
	Attributes    []Feature    `json:"attributes,omitempty"`
	Parameters    []Feature    `json:"parameters,omitempty"`
	Nodes         []Node       `json:"nodes"`
	Initial       NodeID       `json:"initial,omitempty"`
	Concurrent    []NodeID     `json:"concurrent,omitempty"`
	Finals        []NodeID     `json:"finals,omitempty"`
	Bindings      []PinBinding `json:"bindings,omitempty"`
	OwnBindings   []OwnBinding `json:"ownBindings,omitempty"`
	ValueBindings []PinBinding `json:"valueBindings,omitempty"`
	// Enclosing is the flow a nested flow runs under and EnclosingNode its node there.
	Enclosing        FlowRef      `json:"enclosing,omitempty"`
	EnclosingNode    uint32       `json:"enclosingNode,omitempty"`
	Invalid          string       `json:"invalid,omitempty"`
	Connections      []Connection `json:"connections,omitempty"`
	UnstatedCaseFlow bool         `json:"unstatedCaseFlow,omitempty"`
	Inherited        []Inherited  `json:"inherited,omitempty"`
	Generals         []ScopeRef   `json:"generals,omitempty"`
}

// Inherited is a declaration a flow's or a machine's content came from besides its own.
type Inherited struct {
	Name string   `json:"name,omitempty"`
	Body ScopeRef `json:"body,omitempty"`
}

// Node is one node of a flow.
type Node struct {
	Kind string `json:"kind"`
	// Form is how the node was written, finer than Kind; "" for a form no consumer tells apart.
	Form   string `json:"form,omitempty"`
	Origin Origin `json:"origin"`
	// Call is the action the node performs and Expression the inline expression it evaluates.
	Call       *Call    `json:"call,omitempty"`
	Expression *ExprRef `json:"expression,omitempty"`
	CaseNode   bool     `json:"caseNode,omitempty"`
	// DeclaredIn is the scope of the general's body an inherited node was written in.
	DeclaredIn   ScopeRef        `json:"declaredIn,omitempty"`
	Edges        []Edge          `json:"edges,omitempty"`
	Multiplicity *Multiplicity   `json:"multiplicity,omitempty"`
	Flows        []ObjectFlow    `json:"flows,omitempty"`
	Body         []Statement     `json:"body,omitempty"`
	Features     []Feature       `json:"features,omitempty"`
	Scope        ScopeRef        `json:"scope,omitempty"`
	Accept       *Accept         `json:"accept,omitempty"`
	Subflow      *Subflow        `json:"subflow,omitempty"`
	StatementRun bool            `json:"statementRun,omitempty"`
	Order        *StatementOrder `json:"order,omitempty"`
	BlockNodes   []NodeRef       `json:"blockNodes,omitempty"`
	Performs     *PerformedType  `json:"performs,omitempty"`
	MergedType   *PerformedType  `json:"mergedType,omitempty"`
}

// Call is the action a node or a perform statement names, in the form it was written.
type Call struct {
	// Target is the action's name as written; for a chain, its last member.
	Target string `json:"target,omitempty"`
	// Chain is the `part.callee` form, whose operand denotes the performer.
	Chain *ExprRef `json:"chain,omitempty"`
	// Invoke is the `Callee(...)` form with its arguments.
	Invoke *ExprRef `json:"invoke,omitempty"`
	// Referenced says the target is named by reference subsetting, not by typing.
	Referenced bool `json:"referenced,omitempty"`
}

// Edge is one succession out of a node.
type Edge struct {
	Target             NodeID        `json:"target,omitempty"`
	Guard              *ExprRef      `json:"guard,omitempty"`
	Implicit           bool          `json:"implicit,omitempty"`
	DeclaredIn         ScopeRef      `json:"declaredIn,omitempty"`
	Probability        *ExprRef      `json:"probability,omitempty"`
	Name               string        `json:"name,omitempty"`
	SourceMultiplicity *Multiplicity `json:"sourceMultiplicity,omitempty"`
	TargetMultiplicity *Multiplicity `json:"targetMultiplicity,omitempty"`
	DeclaredOrder      bool          `json:"declaredOrder,omitempty"`
	Carries            bool          `json:"carries,omitempty"`
	// Flow is the 1-based position, among the flows of the node the succession leaves, of the
	// succession flow it carries; absent for a succession that carries none.
	Flow  uint32   `json:"flow,omitempty"`
	Gated bool     `json:"gated,omitempty"`
	Gate  *EdgeRef `json:"gate,omitempty"`
	Else  bool     `json:"else,omitempty"`
}

// ObjectFlow is one object flow out of a node.
type ObjectFlow struct {
	Name       string   `json:"name,omitempty"`
	SourcePin  string   `json:"sourcePin,omitempty"`
	TargetPin  string   `json:"targetPin,omitempty"`
	Target     NodeID   `json:"target,omitempty"`
	Kind       string   `json:"kind"`
	Implicit   bool     `json:"implicit,omitempty"`
	DeclaredIn ScopeRef `json:"declaredIn,omitempty"`
	Gated      bool     `json:"gated,omitempty"`
	Gate       *EdgeRef `json:"gate,omitempty"`
}

// The kinds of trigger.
const (
	TriggerAccept = "accept"
	TriggerCall   = "call"
	TriggerChange = "change"
	TriggerAfter  = "after"
	TriggerAt     = "at"
)

// Trigger is what an accept or a transition waits for.
type Trigger struct {
	// Kind is one of the trigger kinds.
	Kind string `json:"kind"`
	// Signal is the accepted type's name as written.
	Signal  string   `json:"signal,omitempty"`
	Subsets *ExprRef `json:"subsets,omitempty"`
	Payload string   `json:"payload,omitempty"`
	// Operation is the operation a call trigger names, Parameters the argument names it declares.
	Operation  string   `json:"operation,omitempty"`
	Parameters []string `json:"parameters,omitempty"`
	// Expr is a change trigger's condition or a timed one's time.
	Expr *ExprRef `json:"expr,omitempty"`
}

// Accept is the message a node waits for.
type Accept struct {
	ParamName string     `json:"paramName,omitempty"`
	ViaPort   string     `json:"viaPort,omitempty"`
	ViaSelf   bool       `json:"viaSelf,omitempty"`
	Trigger   *Trigger   `json:"trigger,omitempty"`
	Scope     ScopeRef   `json:"scope,omitempty"`
	Keeper    bool       `json:"keeper,omitempty"`
	Payload   ElementRef `json:"payload,omitempty"`
}

// Subflow is the flow a node's own members state.
type Subflow struct {
	Flow     FlowRef `json:"flow,omitempty"`
	Error    string  `json:"error,omitempty"`
	Deferred bool    `json:"deferred,omitempty"`
}

// PerformedType is an action invocation inherited through action-node redefinition.
type PerformedType struct {
	Target   string   `json:"target,omitempty"`
	Referrer string   `json:"referrer,omitempty"`
	Scope    ScopeRef `json:"scope,omitempty"`
}

// StatementOrder is the order metadata of a body: which statements keep their place,
// which pairs depend on, share with or precede each other, and which are skipped.
type StatementOrder struct {
	Fixed     []bool   `json:"fixed,omitempty"`
	Dependent [][]bool `json:"dependent,omitempty"`
	Shared    [][]bool `json:"shared,omitempty"`
	Before    [][]bool `json:"before,omitempty"`
	Skipped   []bool   `json:"skipped,omitempty"`
	Sequenced bool     `json:"sequenced,omitempty"`
}

// Block is the statements of a branch, a loop body or an inline body.
type Block struct {
	Statements []Statement     `json:"statements,omitempty"`
	Order      *StatementOrder `json:"order,omitempty"`
	Scope      ScopeRef        `json:"scope,omitempty"`
	Flow       FlowRef         `json:"flow,omitempty"`
	Own        bool            `json:"own,omitempty"`
	Stated     bool            `json:"stated,omitempty"`
}

// AssignTarget is a chain an assignment or a binding walks to the object it writes.
type AssignTarget struct {
	Base  *ExprRef `json:"base,omitempty"`
	Steps []string `json:"steps,omitempty"`
	Text  string   `json:"text,omitempty"`
}

// The kinds of statement.
const (
	StmtAssert       = "assert"
	StmtAssign       = "assign"
	StmtBlock        = "block"
	StmtDeclare      = "declare"
	StmtDeclareUsage = "declareUsage"
	StmtEffect       = "effect"
	StmtIf           = "if"
	StmtLoop         = "loop"
	StmtReturn       = "return"
	StmtSend         = "send"
	StmtUnsupported  = "unsupported"
)

// Statement is one lowered statement; Kind says which of the fields below it states.
type Statement struct {
	Kind  string   `json:"kind"`
	Scope ScopeRef `json:"scope,omitempty"`
	// Name is a declaration's or an asserted usage's name; Element the element it declares or asserts.
	Name    string     `json:"name,omitempty"`
	Element ElementRef `json:"element,omitempty"`
	// Value is what an assign, a declare or a return evaluates.
	Value *ExprRef `json:"value,omitempty"`

	// An assign's target.
	Target    string        `json:"target,omitempty"`
	Qualified bool          `json:"qualified,omitempty"`
	Owner     ElementRef    `json:"owner,omitempty"`
	Feature   ElementRef    `json:"feature,omitempty"`
	Chain     *AssignTarget `json:"chain,omitempty"`

	// A declare's flags.
	Binding  bool `json:"binding,omitempty"`
	BodyData bool `json:"bodyData,omitempty"`
	Restated bool `json:"restated,omitempty"`

	// A block's own content, an if's branches and a loop's body.
	Block *Block `json:"block,omitempty"`
	Then  *Block `json:"then,omitempty"`
	Else  *Block `json:"else,omitempty"`

	// An if's or a while loop's condition, an until loop's, and a for loop's parts.
	Condition       *ExprRef   `json:"condition,omitempty"`
	Until           *ExprRef   `json:"until,omitempty"`
	Loop            string     `json:"loop,omitempty"`
	Variable        string     `json:"variable,omitempty"`
	VariableElement ElementRef `json:"variableElement,omitempty"`
	Bound           bool       `json:"bound,omitempty"`
	Collection      *ExprRef   `json:"collection,omitempty"`
	BodyAction      ElementRef `json:"bodyAction,omitempty"`

	// An effect: what it does, what a terminate ends and the node or behavior it names.
	Effect     string   `json:"effect,omitempty"`
	Terminates string   `json:"terminates,omitempty"`
	TargetNode NodeID   `json:"targetNode,omitempty"`
	TargetName string   `json:"targetName,omitempty"`
	TargetExpr *ExprRef `json:"targetExpr,omitempty"`
	Started    *ExprRef `json:"started,omitempty"`
	// StartedOn is the object a start effect names before the behavior, absent where it names none.
	StartedOn *ExprRef `json:"startedOn,omitempty"`
	// Call is the action a perform effect names.
	Call *Call `json:"call,omitempty"`

	// A send's message and addressing.
	Message       *ExprRef   `json:"message,omitempty"`
	TargetElement ElementRef `json:"targetElement,omitempty"`
	TargetPath    bool       `json:"targetPath,omitempty"`
	IsVia         bool       `json:"isVia,omitempty"`
	ViaSelf       bool       `json:"viaSelf,omitempty"`
	Receiver      string     `json:"receiver,omitempty"`
	ReceiverPath  bool       `json:"receiverPath,omitempty"`
	ReceiverExpr  *ExprRef   `json:"receiverExpr,omitempty"`

	// An unsupported construct's description.
	Description string `json:"description,omitempty"`
}

// PinBinding is a binding with an end at a node's pin.
type PinBinding struct {
	Node            NodeID        `json:"node,omitempty"`
	Path            []string      `json:"path,omitempty"`
	Pin             string        `json:"pin,omitempty"`
	Other           *ExprRef      `json:"other,omitempty"`
	OtherNode       NodeID        `json:"otherNode,omitempty"`
	OtherPath       []string      `json:"otherPath,omitempty"`
	OtherPin        string        `json:"otherPin,omitempty"`
	OtherChain      *AssignTarget `json:"otherChain,omitempty"`
	OtherFeature    string        `json:"otherFeature,omitempty"`
	OtherOwner      ElementRef    `json:"otherOwner,omitempty"`
	OtherFeatureSym ElementRef    `json:"otherFeatureElement,omitempty"`
	OtherParameter  string        `json:"otherParameter,omitempty"`
	Scope           ScopeRef      `json:"scope,omitempty"`
	Name            string        `json:"name,omitempty"`
	FromValue       bool          `json:"fromValue,omitempty"`
	// PinElement is the pin a binding from its own value is at, 0 for another binding.
	PinElement ElementRef `json:"pinElement,omitempty"`

	OtherOwnerConstraints []ElementRef `json:"otherOwnerConstraints,omitempty"`
}

// OwnBinding is a binding between two features of the action itself.
type OwnBinding struct {
	Ends    [2]string   `json:"ends"`
	In      [2]ScopeRef `json:"in"`
	Binding Binding     `json:"binding"`
}

// Binding is a binding connector between two feature paths.
type Binding struct {
	Ends  [2]BindingEnd `json:"ends"`
	Scope ScopeRef      `json:"scope,omitempty"`
	// Element is the connector's own element, 0 where its scope declares none.
	Element      ElementRef    `json:"element,omitempty"`
	Origin       Origin        `json:"origin"`
	Multiplicity *Multiplicity `json:"multiplicity,omitempty"`
}

// BindingEnd is one end of a binding.
type BindingEnd struct {
	Path         string        `json:"path,omitempty"`
	Expr         *ExprRef      `json:"expr,omitempty"`
	Index        *ExprRef      `json:"index,omitempty"`
	Multiplicity *Multiplicity `json:"multiplicity,omitempty"`
	Via          []Hop         `json:"via,omitempty"`
	Default      bool          `json:"default,omitempty"`
}

// Hop is one feature a binding end reaches through.
type Hop struct {
	Feature   string `json:"feature,omitempty"`
	Anonymous bool   `json:"anonymous,omitempty"`
}

// What a connection belongs to: the behavior whose body declares it, or the object performing it.
const (
	OwnerBehavior = "behavior"
	OwnerObject   = "object"
)

// Connection is a connector declared in a behavior's body.
type Connection struct {
	Ends          []ConnectionEnd `json:"ends,omitempty"`
	Name          string          `json:"name,omitempty"`
	Variation     string          `json:"variation,omitempty"`
	Variant       string          `json:"variant,omitempty"`
	VariationDecl ElementRef      `json:"variationElement,omitempty"`
	Owner         string          `json:"owner"`
	Scope         ScopeRef        `json:"scope,omitempty"`
}

// ConnectionEnd is one end of a connection.
type ConnectionEnd struct {
	Path   string   `json:"path,omitempty"`
	Target *ExprRef `json:"target,omitempty"`
	Index  *ExprRef `json:"index,omitempty"`
}

// Machine is one state machine graph.
type Machine struct {
	Scope            ScopeRef          `json:"scope,omitempty"`
	Expressions      uint32            `json:"expressions,omitempty"`
	Attributes       []Feature         `json:"attributes,omitempty"`
	Parallel         bool              `json:"parallel,omitempty"`
	State            StateID           `json:"state,omitempty"`
	Initial          StateID           `json:"initial,omitempty"`
	States           []State           `json:"states"`
	Regions          []Region          `json:"regions"`
	Pseudostates     []Pseudostate     `json:"pseudostates"`
	Terminates       []Terminate       `json:"terminates"`
	Transitions      []Transition      `json:"transitions"`
	EntryTransitions []EntryTransition `json:"entryTransitions"`
	StateOrder       []StateID         `json:"stateOrder,omitempty"`
	PseudoOrder      []PseudoID        `json:"pseudoOrder,omitempty"`
	CompositeOrder   []StateID         `json:"compositeOrder,omitempty"`
	TopRegions       []RegionID        `json:"topRegions,omitempty"`
	BodyEntries      []EntryID         `json:"bodyEntries,omitempty"`
	RunToCompletion  *RunToCompletion  `json:"runToCompletion,omitempty"`
	Connections      []Connection      `json:"connections,omitempty"`
	Inherited        []Inherited       `json:"inherited,omitempty"`
}

// RunToCompletion is the run-to-completion setting a state or the machine declares.
type RunToCompletion struct {
	Value      *ExprRef `json:"value,omitempty"`
	ValueScope ScopeRef `json:"valueScope,omitempty"`
	ValueOwner StateID  `json:"valueOwner,omitempty"`
	Scope      StateID  `json:"scope,omitempty"`
}

// State is one state of a machine.
type State struct {
	Origin          Origin           `json:"origin"`
	Parent          StateID          `json:"parent,omitempty"`
	Region          RegionID         `json:"region,omitempty"`
	HiddenRegion    RegionID         `json:"hiddenRegion,omitempty"`
	Regions         []RegionID       `json:"regions,omitempty"`
	Hidden          bool             `json:"hidden,omitempty"`
	Parallel        bool             `json:"parallel,omitempty"`
	Completing      bool             `json:"completing,omitempty"`
	Initial         bool             `json:"initial,omitempty"`
	Scope           ScopeRef         `json:"scope,omitempty"`
	Entry           []Behavior       `json:"entry,omitempty"`
	Do              []Behavior       `json:"do,omitempty"`
	Exit            []Behavior       `json:"exit,omitempty"`
	Attributes      []Feature        `json:"attributes,omitempty"`
	RunToCompletion *RunToCompletion `json:"runToCompletion,omitempty"`
	Transitions     []TransitionID   `json:"transitions,omitempty"`
	Entries         []EntryID        `json:"entries,omitempty"`
}

// Region is one region of a machine.
type Region struct {
	Origin  Origin     `json:"origin"`
	Owner   StateID    `json:"owner,omitempty"`
	Initial StateID    `json:"initial,omitempty"`
	State   StateID    `json:"state,omitempty"`
	Forks   []PseudoID `json:"forks,omitempty"`
	Entries []EntryID  `json:"entries,omitempty"`
}

// Pseudostate is one fork or join of a machine.
type Pseudostate struct {
	Origin      Origin         `json:"origin"`
	Owner       StateID        `json:"owner,omitempty"`
	Region      RegionID       `json:"region,omitempty"`
	Fork        *ForkPlan      `json:"fork,omitempty"`
	Join        *JoinPlan      `json:"join,omitempty"`
	Transitions []TransitionID `json:"transitions,omitempty"`
}

// ForkPlan is the branch a fork takes into each region, in region order.
type ForkPlan struct {
	Owner    StateID      `json:"owner,omitempty"`
	Branches []PlanBranch `json:"branches,omitempty"`
}

// JoinPlan is the region each segment into a join arrives from, in transition order.
type JoinPlan struct {
	Owner    StateID      `json:"owner,omitempty"`
	Branches []PlanBranch `json:"branches,omitempty"`
}

// PlanBranch pairs a region with the transition that enters or leaves it.
type PlanBranch struct {
	Region     RegionID     `json:"region"`
	Transition TransitionID `json:"transition"`
}

// Terminate is one terminate action a machine's state declares.
type Terminate struct {
	Name        string         `json:"name,omitempty"`
	Owner       StateID        `json:"owner,omitempty"`
	Behavior    *Behavior      `json:"behavior,omitempty"`
	Completion  StateID        `json:"completion,omitempty"`
	Transitions []TransitionID `json:"transitions,omitempty"`
}

// Behavior is an entry, do, exit, effect or terminate behavior.
type Behavior struct {
	Name         string        `json:"name,omitempty"`
	Body         []Statement   `json:"body,omitempty"`
	Nodes        []string      `json:"nodes,omitempty"`
	NodeCounts   []NodeCount   `json:"nodeMultiplicities,omitempty"`
	Multiplicity *Multiplicity `json:"multiplicity,omitempty"`
	Scope        ScopeRef      `json:"scope,omitempty"`
	Owner        StateID       `json:"owner,omitempty"`
	Features     []Feature     `json:"features,omitempty"`
	// Block is the 1-based position of the transition whose body the behavior is one step of.
	Block   TransitionID `json:"block,omitempty"`
	Stepped bool         `json:"stepped,omitempty"`
	Ordered bool         `json:"ordered,omitempty"`
}

// NodeCount is the declared multiplicity of one action node of a behavior's body, by its position in Nodes.
type NodeCount struct {
	Node         uint32       `json:"node"`
	Multiplicity Multiplicity `json:"multiplicity"`
}

// Transition is one transition of a machine.
type Transition struct {
	Origin      Origin     `json:"origin"`
	Name        string     `json:"name,omitempty"`
	Source      *VertexRef `json:"source,omitempty"`
	Target      *VertexRef `json:"target,omitempty"`
	Owner       StateID    `json:"owner,omitempty"`
	Trigger     *Trigger   `json:"trigger,omitempty"`
	Accepted    []string   `json:"accepted,omitempty"`
	Guard       *ExprRef   `json:"guard,omitempty"`
	Effect      []Behavior `json:"effect,omitempty"`
	Via         string     `json:"via,omitempty"`
	ViaSelf     bool       `json:"viaSelf,omitempty"`
	Scope       ScopeRef   `json:"scope,omitempty"`
	BodyScope   ScopeRef   `json:"bodyScope,omitempty"`
	Probability *ExprRef   `json:"probability,omitempty"`
	// Group numbers the transitions that compete for the same occurrences: those with one
	// trigger key share a number, given in transition order; 0 is the completion group.
	Group uint32 `json:"group,omitempty"`
}

// EntryTransition is an entry a state or region takes when it is entered.
type EntryTransition struct {
	Origin     Origin     `json:"origin"`
	Guard      *ExprRef   `json:"guard,omitempty"`
	Target     StateID    `json:"target,omitempty"`
	Via        PseudoID   `json:"via,omitempty"`
	Effect     []Behavior `json:"effect,omitempty"`
	Scope      ScopeRef   `json:"scope,omitempty"`
	SourceText string     `json:"sourceText,omitempty"`
}

// Model is the behaviors of one model in closed form, over tables they share, with the
// shape of every element those tables name.
type Model struct {
	Version     int          `json:"version"`
	Library     *LibraryRefs `json:"library,omitempty"`
	Elements    []Element    `json:"elements"`
	Scopes      []Scope      `json:"scopes"`
	Expressions [][]Expr     `json:"expressions"`
	Flows       []Flow       `json:"flows"`
	Shapes      []Shape      `json:"shapes"`
	Relations   []Relations  `json:"relations"`
	Traits      []Traits     `json:"traits"`
	Connectors  []Connector  `json:"connectors"`
	Metadata    []Metadata   `json:"metadata"`
	Units       []Unit       `json:"behaviors"`
	snapshot    *LibrarySnapshot
}

// LibraryRefs identifies the immutable library and the elements the model names in it.
type LibraryRefs struct {
	Snapshot string   `json:"snapshot"`
	Elements []string `json:"elements"`
}

// Relations is how a type or a feature stands to the model's other elements: what owns
// it, what it specializes, references and redefines itself, and the members it has by
// name where they are not those of what it specializes or references.
type Relations struct {
	Element ElementRef `json:"element"`
	// Owner is the element declaring this one, 0 for one a package or no element declares.
	Owner ElementRef `json:"owner,omitempty"`
	// Specializes is its direct generals in declaration order, the implied ones included.
	// All it specializes is their closure, breadth first, each general once.
	Specializes []ElementRef `json:"specializes,omitempty"`
	// References is the feature it reference-subsets, whose members it has as its generals'.
	References ElementRef `json:"references,omitempty"`
	// Redefines is the features it redefines itself, by clause and then by position. All
	// it redefines is their closure, depth first, each feature once.
	Redefines []ElementRef `json:"redefines,omitempty"`
	// CompleteMembers makes the table authoritative even for names it omits.
	CompleteMembers bool `json:"completeMembers,omitempty"`
	// Members is the names whose member is not the one found by asking each of
	// Specializes in order and then References and taking the first that has one: a
	// member it declares, one a redefinition puts in place of an inherited one, one that
	// two generals disagree on, or none at all where it does not inherit theirs.
	Members []Member `json:"members,omitempty"`
}

// Member is the member an element has under a name, 0 where it has none though a general does.
type Member struct {
	Name    string     `json:"name"`
	Element ElementRef `json:"element,omitempty"`
}

// Traits is what a type or a feature is declared or classified as, beside its kind: the
// answers a run asks of an element itself. An element with none of them has no record.
type Traits struct {
	Element ElementRef `json:"element"`
	// Direction is the feature's direction as its owner sees it: in, out or inout.
	Direction string `json:"direction,omitempty"`
	Abstract  bool   `json:"abstract,omitempty"`
	// Reference says the feature is referential, End that it is an end feature.
	Reference bool `json:"reference,omitempty"`
	End       bool `json:"end,omitempty"`
	// Parameter says it is a directed or result parameter of a behavior, OwnedParameter
	// that a behavior or a step owns it, Result that it is an output.
	Parameter      bool `json:"parameter,omitempty"`
	OwnedParameter bool `json:"ownedParameter,omitempty"`
	Result         bool `json:"result,omitempty"`
	// Held says an object carries a value of the feature, Frame that a library feature
	// frames the object and is left out of its shape, Self that it is a thing's self.
	Held  bool `json:"held,omitempty"`
	Frame bool `json:"frame,omitempty"`
	Self  bool `json:"self,omitempty"`
	// ConnectorObject says the usage is materialized as a link between what its ends name.
	ConnectorObject bool `json:"connectorObject,omitempty"`
	// Enumeration says its literals are its only values, Literals lists them, its own
	// and those it inherits, the named before the unnamed; LiteralOf is the enumeration
	// a literal is one of.
	Enumeration bool         `json:"enumeration,omitempty"`
	Literals    []ElementRef `json:"literals,omitempty"`
	LiteralOf   ElementRef   `json:"literalOf,omitempty"`
	// LiteralValue is the value a literal declares, which it then is, read in
	// LiteralScope; a literal that declares none is identified by itself.
	LiteralValue *ExprRef `json:"literalValue,omitempty"`
	LiteralScope ScopeRef `json:"literalScope,omitempty"`
	// Variation says it is a variation point, Variants lists the choices it offers and
	// VariantOf is the variation point a variant is a choice of.
	Variation bool         `json:"variation,omitempty"`
	Variants  []ElementRef `json:"variants,omitempty"`
	VariantOf ElementRef   `json:"variantOf,omitempty"`
	// Connectors is the connector usages of no name an object of the element owns, which
	// no member lookup finds: its own, then those of the types it specializes.
	Connectors []ElementRef `json:"connectors,omitempty"`
	// Types is a feature's effective types: those it declares, else those of the features
	// it redefines or subsets, else the base of its kind.
	Types []ElementRef `json:"types,omitempty"`
	// Unions is the types it is declared to be the union of.
	Unions []ElementRef `json:"unions,omitempty"`
}

// Metadata is the metadata annotating an element, in the order `.metadata` reads it.
type Metadata struct {
	Element     ElementRef   `json:"element"`
	Annotations []Annotation `json:"annotations"`
}

// Annotation is one metadata annotation: the metadata type an object of it is made of
// and the values its body binds, the rest keeping what the type declares.
type Annotation struct {
	Type ElementRef `json:"type"`
	// About marks one stated away from the element; Owned one the element owns, which
	// alone `.metadata` reads.
	About  bool              `json:"about,omitempty"`
	Owned  bool              `json:"owned,omitempty"`
	Values []AnnotationValue `json:"values,omitempty"`
}

// AnnotationValue is one feature an annotation body binds: the value it is bound to, if
// any, read in Scope, and the values a nested body binds on the object the feature holds.
type AnnotationValue struct {
	Feature string            `json:"feature"`
	Value   *ExprRef          `json:"value,omitempty"`
	Scope   ScopeRef          `json:"scope,omitempty"`
	Nested  []AnnotationValue `json:"nested,omitempty"`
}

// Connector is the ends an object of a connector usage, a binding or a flow attaches:
// its own, or those of the usage it redefines when it declares none.
type Connector struct {
	Element ElementRef `json:"element"`
	// Scope is where the ends read the features they name: that of the usage declaring them.
	Scope ScopeRef `json:"scope,omitempty"`
	Ends  []End    `json:"ends"`
}

// End is one end of a connector, in declaration order.
type End struct {
	// Name is the effective name of the end feature the position occupies, and Named says
	// it has one, which may be the empty name; an end of none is a participant of the link.
	Name  string `json:"name,omitempty"`
	Named bool   `json:"named,omitempty"`
	// Feature is the end feature the name comes from, when the model declares it, and
	// Declared the end's own declaration, when it has one.
	Feature  ElementRef `json:"feature,omitempty"`
	Declared ElementRef `json:"declared,omitempty"`
	// Attachment reads the feature the end attaches to; absent for an end naming none.
	// An indexed end holds what Selection, the whole read, gives, Index being its position.
	Attachment *ExprRef `json:"attachment,omitempty"`
	Index      *ExprRef `json:"index,omitempty"`
	Selection  *ExprRef `json:"selection,omitempty"`
}

// Unit is one behavior of a model: an action, which runs the flow Root names, or a state
// machine, which runs Machine. Invalid is the error it failed to lower with, in place of either.
type Unit struct {
	Element ElementRef `json:"element"`
	Kind    string     `json:"kind"`
	Root    FlowRef    `json:"root,omitempty"`
	Machine *Machine   `json:"machine,omitempty"`
	Invalid string     `json:"invalid,omitempty"`
}

// Shape is what an object of an element holds: its effective features, own and inherited
// less the redefined, in the order an object lays them out.
type Shape struct {
	Element  ElementRef     `json:"element"`
	Features []ShapeFeature `json:"features"`
}

// ShapeFeature is one feature of a shape.
type ShapeFeature struct {
	Name    string     `json:"name,omitempty"`
	Element ElementRef `json:"element,omitempty"`
	// Owner is the type that declares the feature, which may be a general of the shape's element.
	Owner        ElementRef `json:"owner,omitempty"`
	Type         ElementRef `json:"type,omitempty"`
	Multiplicity Range      `json:"multiplicity"`
	// MultiplicityDefaulted says the feature states and inherits no multiplicity.
	MultiplicityDefaulted bool `json:"multiplicityDefaulted,omitempty"`
	// Value is the value the feature states or inherits, ValueElement the feature it was
	// written on and ValueScope the scope its names resolve in. ValueIsDefault and
	// ValueIsInitial are the `default` and the `:=` of its operator.
	Value          *ExprRef   `json:"value,omitempty"`
	ValueElement   ElementRef `json:"valueElement,omitempty"`
	ValueScope     ScopeRef   `json:"valueScope,omitempty"`
	ValueIsDefault bool       `json:"valueIsDefault,omitempty"`
	ValueIsInitial bool       `json:"valueIsInitial,omitempty"`
	HoldsSet       bool       `json:"holdsSet,omitempty"`
	Unique         bool       `json:"unique,omitempty"`
	// YieldsToBinding says the value holds unless a holder of the object binds the feature.
	YieldsToBinding bool `json:"yieldsToBinding,omitempty"`
}

// Range is an effective multiplicity.
type Range struct {
	Lower Bound `json:"lower"`
	Upper Bound `json:"upper"`
}

// Bound is one bound of a multiplicity: a count, no limit, or one only a run can tell.
type Bound struct {
	Value    int64 `json:"value,omitempty"`
	Infinite bool  `json:"infinite,omitempty"`
	Known    bool  `json:"known,omitempty"`
}
