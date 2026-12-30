package bir

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"
)

// VersionError is the refusal of a form whose version this package does not know.
type VersionError struct {
	Got, Want int
}

func (e *VersionError) Error() string {
	return "behavior IR version " + strconv.Itoa(e.Got) + " is not version " + strconv.Itoa(e.Want)
}

// RefError is a reference that names no record of the artifact, or a table the form requires and lacks.
type RefError struct {
	// Path is where the reference stands, as the form spells it (`flows[2].nodes[1].edges[1].target`).
	Path string
	// Table is the table the reference indexes, Value what it holds and Size the table's length.
	Table string
	Value uint32
	Size  int
}

func (e *RefError) Error() string {
	return fmt.Sprintf("behavior IR: %s names %s %d of %d", e.Path, e.Table, e.Value, e.Size)
}

// ErrMalformed is the error of a form that is not one JSON value of the artifact's shape.
var ErrMalformed = errors.New("behavior IR: malformed form")

// Encode is the artifact's canonical form: one JSON document, the same bytes for the same
// artifact. It fails on an artifact Validate refuses.
func Encode(a *Artifact) ([]byte, error) {
	if a == nil {
		return nil, fmt.Errorf("%w: no artifact", ErrMalformed)
	}
	normalize(a)
	if err := Validate(a); err != nil {
		return nil, err
	}
	return encode(a)
}

// EncodeModel is the model's canonical form, written as Encode writes an artifact's.
func EncodeModel(m *Model) ([]byte, error) {
	if m == nil {
		return nil, fmt.Errorf("%w: no model", ErrMalformed)
	}
	normalizeModel(m)
	if err := ValidateModel(m); err != nil {
		return nil, err
	}
	return encode(m)
}

func encode(a any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", " ")
	if err := enc.Encode(a); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return buf.Bytes(), nil
}

// Decode reads a canonical form, refusing a version it does not know, a field the
// form does not state and a reference that names no record.
func Decode(data []byte) (*Artifact, error) {
	a := new(Artifact)
	if err := decode(data, a, Version); err != nil {
		return nil, err
	}
	normalize(a)
	if err := Validate(a); err != nil {
		return nil, err
	}
	return a, nil
}

// DecodeModel reads a model's canonical form, resolving library references against snapshot.
func DecodeModel(data []byte, snapshot ...*LibrarySnapshot) (*Model, error) {
	m := new(Model)
	if err := decode(data, m, ModelVersion); err != nil {
		return nil, err
	}
	normalizeModel(m)
	if err := ValidateModel(m); err != nil {
		return nil, err
	}
	if len(snapshot) > 1 {
		return nil, fmt.Errorf("%w: more than one library snapshot", ErrMalformed)
	}
	var library *LibrarySnapshot
	if len(snapshot) == 1 {
		library = snapshot[0]
	}
	if err := m.BindLibrary(library); err != nil {
		return nil, err
	}
	return m, nil
}

// decode reads one document of into's type, checking its version and the names of its members.
func decode(data []byte, into any, version int) error {
	var probe struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if probe.Version != version {
		return &VersionError{Got: probe.Version, Want: version}
	}
	if err := checkMembers(data, reflect.TypeOf(into)); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: text after the document", ErrMalformed)
	}
	return nil
}

// Digest is the first 16 bytes of the SHA-256 of the artifact's canonical form.
func Digest(a *Artifact) ([16]byte, error) {
	var id [16]byte
	data, err := Encode(a)
	if err != nil {
		return id, err
	}
	sum := sha256.Sum256(data)
	copy(id[:], sum[:])
	return id, nil
}

// normalize gives every table the form requires an empty value where it has none.
func normalize(a *Artifact) {
	normalizeTables(&a.Elements, &a.Scopes, &a.Expressions, &a.Flows)
	normalizeMachine(a.Machine)
}

// normalizeModel is normalize for a model.
func normalizeModel(m *Model) {
	normalizeTables(&m.Elements, &m.Scopes, &m.Expressions, &m.Flows)
	if m.Shapes == nil {
		m.Shapes = []Shape{}
	}
	for i := range m.Shapes {
		if m.Shapes[i].Features == nil {
			m.Shapes[i].Features = []ShapeFeature{}
		}
	}
	if m.Relations == nil {
		m.Relations = []Relations{}
	}
	if m.Traits == nil {
		m.Traits = []Traits{}
	}
	if m.Connectors == nil {
		m.Connectors = []Connector{}
	}
	for i := range m.Connectors {
		if m.Connectors[i].Ends == nil {
			m.Connectors[i].Ends = []End{}
		}
	}
	if m.Metadata == nil {
		m.Metadata = []Metadata{}
	}
	for i := range m.Metadata {
		if m.Metadata[i].Annotations == nil {
			m.Metadata[i].Annotations = []Annotation{}
		}
	}
	if m.Units == nil {
		m.Units = []Unit{}
	}
	for i := range m.Units {
		normalizeMachine(m.Units[i].Machine)
	}
}

func normalizeTables(elements *[]Element, scopes *[]Scope, expressions *[][]Expr, flows *[]Flow) {
	if *elements == nil {
		*elements = []Element{}
	}
	if *scopes == nil {
		*scopes = []Scope{}
	}
	if *expressions == nil {
		*expressions = [][]Expr{}
	}
	for i := range *expressions {
		if (*expressions)[i] == nil {
			(*expressions)[i] = []Expr{}
		}
	}
	if *flows == nil {
		*flows = []Flow{}
	}
	for i := range *flows {
		if (*flows)[i].Nodes == nil {
			(*flows)[i].Nodes = []Node{}
		}
	}
}

func normalizeMachine(m *Machine) {
	if m != nil {
		if m.States == nil {
			m.States = []State{}
		}
		if m.Regions == nil {
			m.Regions = []Region{}
		}
		if m.Pseudostates == nil {
			m.Pseudostates = []Pseudostate{}
		}
		if m.Terminates == nil {
			m.Terminates = []Terminate{}
		}
		if m.Transitions == nil {
			m.Transitions = []Transition{}
		}
		if m.EntryTransitions == nil {
			m.EntryTransitions = []EntryTransition{}
		}
	}
}

// Validate checks the artifact's version and kind and that every reference names a record.
func Validate(a *Artifact) error {
	if a == nil {
		return fmt.Errorf("%w: no artifact", ErrMalformed)
	}
	if a.Version != Version {
		return &VersionError{Got: a.Version, Want: Version}
	}
	if err := checkKind("artifact", a.Kind, a.Root, a.Machine); err != nil {
		return err
	}
	v := &validator{elements: a.Elements, scopes: a.Scopes, expressions: a.Expressions, flows: a.Flows, machine: a.Machine}
	return v.walk(reflect.ValueOf(a).Elem(), "")
}

// ValidateModel checks the model's version, each behavior's kind and that every reference names a record.
func ValidateModel(m *Model) error {
	if m == nil {
		return fmt.Errorf("%w: no model", ErrMalformed)
	}
	if m.Version != ModelVersion {
		return &VersionError{Got: m.Version, Want: ModelVersion}
	}
	v := &validator{elements: m.Elements, scopes: m.Scopes, expressions: m.Expressions, flows: m.Flows}
	if refs := m.Library; refs != nil {
		if refs.Snapshot == "" || len(refs.Elements) == 0 {
			return fmt.Errorf("%w: a library table requires a snapshot and at least one identity", ErrMalformed)
		}
		seen := make(map[string]bool, len(refs.Elements))
		for i, id := range refs.Elements {
			if id == "" || seen[id] {
				return fmt.Errorf("%w: library.elements[%d] has no identity or repeats one", ErrMalformed, i+1)
			}
			seen[id] = true
		}
		v.librarySize = len(refs.Elements)
	}
	return v.walk(reflect.ValueOf(m).Elem(), "")
}

// checkKind checks that what runs a behavior is what its kind says runs it.
func checkKind(what, kind string, root FlowRef, machine *Machine) error {
	switch kind {
	case KindAction:
		if root == 0 || machine != nil {
			return fmt.Errorf("%w: an action %s has a root flow and no machine", ErrMalformed, what)
		}
	case KindStateMachine:
		if root != 0 || machine == nil {
			return fmt.Errorf("%w: a state machine %s has a machine and no root flow", ErrMalformed, what)
		}
	default:
		return fmt.Errorf("%w: kind %q", ErrMalformed, kind)
	}
	return nil
}

// validator walks a document's tables with the machine, the flow and the expression table
// the references in hand index.
type validator struct {
	elements    []Element
	librarySize int
	scopes      []Scope
	expressions [][]Expr
	flows       []Flow
	machine     *Machine
	flow        *Flow
	table       int
	// related, classified, connected and annotated are the elements a relations, a traits,
	// a connector and a metadata record was met for.
	related, classified, connected, annotated map[ElementRef]bool
}

var (
	typeElementRef  = reflect.TypeFor[ElementRef]()
	typeScopeRef    = reflect.TypeFor[ScopeRef]()
	typeFlowRef     = reflect.TypeFor[FlowRef]()
	typeNodeID      = reflect.TypeFor[NodeID]()
	typeExprID      = reflect.TypeFor[ExprID]()
	typeStateID     = reflect.TypeFor[StateID]()
	typeRegionID    = reflect.TypeFor[RegionID]()
	typePseudoID    = reflect.TypeFor[PseudoID]()
	typeTransition  = reflect.TypeFor[TransitionID]()
	typeEntryID     = reflect.TypeFor[EntryID]()
	typeTerminateID = reflect.TypeFor[TerminateID]()
)

// limit is the size of the table a reference type indexes and the table's name.
func (v *validator) limit(t reflect.Type) (int, string, bool) {
	m := v.machine
	if m == nil {
		m = &Machine{}
	}
	switch t {
	case typeElementRef:
		return len(v.elements), "element", true
	case typeScopeRef:
		return len(v.scopes), "scope", true
	case typeFlowRef:
		return len(v.flows), "flow", true
	case typeNodeID:
		if v.flow == nil {
			return 0, "node", true
		}
		return len(v.flow.Nodes), "node", true
	case typeExprID:
		return v.table, "expression", true
	case typeStateID:
		return len(m.States), "state", true
	case typeRegionID:
		return len(m.Regions), "region", true
	case typePseudoID:
		return len(m.Pseudostates), "pseudostate", true
	case typeTransition:
		return len(m.Transitions), "transition", true
	case typeEntryID:
		return len(m.EntryTransitions), "entry transition", true
	case typeTerminateID:
		return len(m.Terminates), "terminate action", true
	}
	return 0, "", false
}

// The table and the field names a reference check reports more than once.
const (
	expressionTable = "expression table"
	elementField    = ".element"
	indexField      = ".index"
)

func check(path, table string, value uint32, size int) error {
	if int64(value) > int64(size) {
		return &RefError{Path: path, Table: table, Value: value, Size: size}
	}
	return nil
}

// required is check for a reference that must name a record.
func required(path, table string, value uint32, size int) error {
	if value == 0 {
		return &RefError{Path: path, Table: table, Value: value, Size: size}
	}
	return check(path, table, value, size)
}

func (v *validator) walk(val reflect.Value, path string) error {
	if val.Type() == typeElementRef {
		if index, external := ElementRef(val.Uint()).LibraryIndex(); external { // #nosec G115 -- ElementRef is uint32
			return required(path, "library element", index, v.librarySize)
		}
	}
	if size, table, ok := v.limit(val.Type()); ok {
		return check(path, table, uint32(val.Uint()), size) // #nosec G115 -- every reference type is a uint32
	}
	switch val.Kind() {
	case reflect.Pointer:
		if val.IsNil() {
			return nil
		}
		return v.walk(val.Elem(), path)
	case reflect.Slice, reflect.Array:
		for i := range val.Len() {
			if err := v.walk(val.Index(i), path+"["+strconv.Itoa(i+1)+"]"); err != nil {
				return err
			}
		}
		return nil
	case reflect.Struct:
		return v.walkStruct(val, path)
	}
	return nil
}

func (v *validator) walkStruct(val reflect.Value, path string) error {
	switch rec := val.Addr().Interface().(type) {
	case *ExprRef:
		if err := required(path+".table", expressionTable, rec.Table, len(v.expressions)); err != nil {
			return err
		}
		return required(path+".id", "expression", rec.ID, len(v.expressions[rec.Table-1]))
	case *NodeRef:
		if err := required(path+".flow", "flow", uint32(rec.Flow), len(v.flows)); err != nil {
			return err
		}
		return required(path+".node", "node", uint32(rec.Node), len(v.flows[rec.Flow-1].Nodes))
	case *EdgeRef:
		return v.edgeRef(rec, path)
	case *VertexRef:
		return v.vertex(rec, path)
	case *Flow:
		if err := check(path+".expressions", expressionTable, rec.Expressions, len(v.expressions)); err != nil {
			return err
		}
		if err := v.enclosing(rec, path); err != nil {
			return err
		}
		outer := v.flow
		v.flow = rec
		defer func() { v.flow = outer }()
	case *Unit:
		if err := v.checkUnit(rec, path); err != nil {
			return err
		}
		outer := v.machine
		v.machine = rec.Machine
		defer func() { v.machine = outer }()
	default:
		if err := v.checkRecord(rec, path); err != nil {
			return err
		}
	}
	return v.walkFields(val, path)
}

// checkRecord checks what a record states of itself, apart from the records and references it holds.
func (v *validator) checkRecord(rec any, path string) error {
	switch rec := rec.(type) {
	case *Node:
		return checkNodeEdges(rec, path)
	case *Machine:
		return check(path+".expressions", expressionTable, rec.Expressions, len(v.expressions))
	case *Shape:
		return required(path+elementField, "element", uint32(rec.Element), len(v.elements))
	case *Relations:
		return v.checkRelations(rec, path)
	case *Connector:
		return v.checkConnector(rec, path)
	case *Metadata:
		return v.checkMetadata(rec, path)
	case *Annotation:
		if rec.Type == 0 {
			return &RefError{Path: path + ".type", Table: "element", Size: len(v.elements)}
		}
	case *AnnotationValue:
		if rec.Feature == "" {
			return fmt.Errorf("%w: %s binds no feature", ErrMalformed, path)
		}
		if (rec.Value == nil) != (rec.Scope == 0) {
			return fmt.Errorf("%w: %s states a value without the scope it is read in, or the reverse", ErrMalformed, path)
		}
	case *End:
		if (rec.Index == nil) != (rec.Selection == nil) || rec.Selection != nil && rec.Attachment == nil {
			return fmt.Errorf("%w: %s states an index without what it selects from, or the reverse", ErrMalformed, path)
		}
		if !rec.Named && rec.Name != "" {
			return fmt.Errorf("%w: %s has the name %q and is not named", ErrMalformed, path, rec.Name)
		}
	case *Traits:
		return v.checkTraits(rec, path)
	case *ShapeFeature:
		if rec.Value == nil && (rec.ValueIsDefault || rec.ValueIsInitial || rec.ValueElement != 0 || rec.ValueScope != 0) {
			return fmt.Errorf("%w: %s says how a value is written and has none", ErrMalformed, path)
		}
	case *Behavior:
		return checkNodeCounts(rec, path)
	}
	return nil
}

// edgeRef checks a succession reference against the flow being walked.
func (v *validator) edgeRef(rec *EdgeRef, path string) error {
	if v.flow == nil {
		return &RefError{Path: path + ".node", Table: "node", Value: uint32(rec.Node)}
	}
	if err := required(path+".node", "node", uint32(rec.Node), len(v.flow.Nodes)); err != nil {
		return err
	}
	return required(path+".edge", "succession", rec.Edge, len(v.flow.Nodes[rec.Node-1].Edges))
}

// checkUnit checks a unit's kind against what it holds and its element reference.
func (v *validator) checkUnit(rec *Unit, path string) error {
	if rec.Invalid == "" {
		if err := checkKind("behavior", rec.Kind, rec.Root, rec.Machine); err != nil {
			return fmt.Errorf("%w at %s", err, path)
		}
	} else if rec.Root != 0 || rec.Machine != nil || rec.Kind != KindAction && rec.Kind != KindStateMachine {
		return fmt.Errorf("%w: %s is invalid and has a kind alone", ErrMalformed, path)
	}
	if err := required(path+elementField, "element", uint32(rec.Element), len(v.elements)); err != nil {
		return err
	}
	return nil
}

// checkRelations checks that a relations record is the first for its element and names each member once.
func (v *validator) checkRelations(rec *Relations, path string) error {
	if err := required(path+elementField, "element", uint32(rec.Element), len(v.elements)); err != nil {
		return err
	}
	if v.related[rec.Element] {
		return fmt.Errorf("%w: %s relates an element a record before it relates", ErrMalformed, path)
	}
	if v.related == nil {
		v.related = map[ElementRef]bool{}
	}
	v.related[rec.Element] = true
	named := make(map[string]bool, len(rec.Members))
	for i, m := range rec.Members {
		if m.Name == "" || named[m.Name] {
			return fmt.Errorf("%w: %s.members[%d] names no member or one named before it", ErrMalformed, path, i+1)
		}
		named[m.Name] = true
	}
	return nil
}

// checkConnector checks that a connector record is the first for its element and states an end.
func (v *validator) checkConnector(rec *Connector, path string) error {
	if err := required(path+elementField, "element", uint32(rec.Element), len(v.elements)); err != nil {
		return err
	}
	if v.connected[rec.Element] {
		return fmt.Errorf("%w: %s states the ends of an element a record before it states", ErrMalformed, path)
	}
	if v.connected == nil {
		v.connected = map[ElementRef]bool{}
	}
	v.connected[rec.Element] = true
	if len(rec.Ends) == 0 {
		return fmt.Errorf("%w: %s states no end", ErrMalformed, path)
	}
	return nil
}

// checkMetadata checks that a metadata record is the first for its element and states an annotation.
func (v *validator) checkMetadata(rec *Metadata, path string) error {
	if err := required(path+elementField, "element", uint32(rec.Element), len(v.elements)); err != nil {
		return err
	}
	if v.annotated[rec.Element] {
		return fmt.Errorf("%w: %s states the metadata of an element a record before it states", ErrMalformed, path)
	}
	if v.annotated == nil {
		v.annotated = map[ElementRef]bool{}
	}
	v.annotated[rec.Element] = true
	if len(rec.Annotations) == 0 {
		return fmt.Errorf("%w: %s states no annotation", ErrMalformed, path)
	}
	return nil
}

// checkTraits checks that a traits record is the first for its element and states something consistent of it.
func (v *validator) checkTraits(rec *Traits, path string) error {
	if err := required(path+elementField, "element", uint32(rec.Element), len(v.elements)); err != nil {
		return err
	}
	if v.classified[rec.Element] {
		return fmt.Errorf("%w: %s classifies an element a record before it classifies", ErrMalformed, path)
	}
	if v.classified == nil {
		v.classified = map[ElementRef]bool{}
	}
	v.classified[rec.Element] = true
	if rec.Empty() {
		return fmt.Errorf("%w: %s states nothing of its element", ErrMalformed, path)
	}
	if rec.LiteralValue != nil && rec.LiteralOf == 0 || (rec.LiteralValue == nil) != (rec.LiteralScope == 0) {
		return fmt.Errorf("%w: %s states a literal's value of no literal, or without its scope", ErrMalformed, path)
	}
	// An entry of a list names an element; none is no entry.
	for _, list := range []struct {
		member string
		refs   []ElementRef
	}{{"literals", rec.Literals}, {"variants", rec.Variants}, {"connectors", rec.Connectors}, {"types", rec.Types}, {"unions", rec.Unions}} {
		for i, ref := range list.refs {
			if ref == 0 {
				return &RefError{Path: fmt.Sprintf("%s.%s[%d]", path, list.member, i+1), Table: "element", Size: len(v.elements)}
			}
		}
	}
	return nil
}

// checkNodeEdges checks each succession's object flow against the node's flows.
func checkNodeEdges(rec *Node, path string) error {
	for i, edge := range rec.Edges {
		at := path + ".edges[" + strconv.Itoa(i+1) + "].flow"
		if err := check(at, "object flow", edge.Flow, len(rec.Flows)); err != nil {
			return err
		}
	}
	return nil
}

// checkNodeCounts checks each node multiplicity against the behavior's nodes.
func checkNodeCounts(rec *Behavior, path string) error {
	for i, count := range rec.NodeCounts {
		at := path + ".nodeMultiplicities[" + strconv.Itoa(i+1) + "].node"
		if err := required(at, "behavior node", count.Node, len(rec.Nodes)); err != nil {
			return err
		}
	}
	return nil
}

// walkFields walks every exported field of a record under its JSON name.
func (v *validator) walkFields(val reflect.Value, path string) error {
	t := val.Type()
	for i := range t.NumField() {
		if !t.Field(i).IsExported() {
			continue
		}
		name, _, _ := bytes.Cut([]byte(t.Field(i).Tag.Get("json")), []byte(","))
		at := string(name)
		if path != "" {
			at = path + "." + at
		}
		if (t == reflect.TypeFor[Artifact]() || t == reflect.TypeFor[Model]()) && t.Field(i).Name == "Expressions" {
			if err := v.tables(val.Field(i), at); err != nil {
				return err
			}
			continue
		}
		if err := v.walk(val.Field(i), at); err != nil {
			return err
		}
	}
	return nil
}

// tables walks the expression tables, each expression's operands indexing its own table.
func (v *validator) tables(tables reflect.Value, path string) error {
	for i := range tables.Len() {
		v.table = tables.Index(i).Len()
		if err := v.walk(tables.Index(i), path+"["+strconv.Itoa(i+1)+"]"); err != nil {
			return err
		}
	}
	v.table = 0
	return nil
}

func (v *validator) vertex(ref *VertexRef, path string) error {
	m := v.machine
	if m == nil {
		return &RefError{Path: path, Table: "vertex", Value: ref.Index}
	}
	switch ref.Kind {
	case VertexState:
		return required(path+indexField, "state", ref.Index, len(m.States))
	case VertexPseudostate:
		return required(path+indexField, "pseudostate", ref.Index, len(m.Pseudostates))
	case VertexTerminate:
		return required(path+indexField, "terminate action", ref.Index, len(m.Terminates))
	}
	return fmt.Errorf("%w: %s.kind %q", ErrMalformed, path, ref.Kind)
}

// enclosing checks the node of the enclosing flow a nested flow runs under.
func (v *validator) enclosing(flow *Flow, path string) error {
	if flow.Enclosing == 0 {
		return check(path+".enclosingNode", "node", flow.EnclosingNode, 0)
	}
	if err := check(path+".enclosing", "flow", uint32(flow.Enclosing), len(v.flows)); err != nil {
		return err
	}
	return check(path+".enclosingNode", "node", flow.EnclosingNode, len(v.flows[flow.Enclosing-1].Nodes))
}

// Empty reports whether t states nothing of its element: a list of nothing states nothing,
// as the canonical form leaves it out.
func (t Traits) Empty() bool {
	lists := len(t.Literals) + len(t.Variants) + len(t.Connectors) + len(t.Types) + len(t.Unions)
	t.Literals, t.Variants, t.Connectors, t.Types, t.Unions = nil, nil, nil, nil, nil
	return lists == 0 && reflect.DeepEqual(t, Traits{Element: t.Element})
}

// checkMembers refuses an object member the form does not spell exactly, or states twice:
// encoding/json matches member names without regard to case and keeps the last of a repeat.
func checkMembers(data []byte, typ reflect.Type) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := members(dec, typ, ""); err != nil {
		if errors.Is(err, ErrMalformed) {
			return err
		}
		return fmt.Errorf("%w: %w", ErrMalformed, err)
	}
	return nil
}

// members reads one value of the type from the token stream, checking the names of its objects.
func members(dec *json.Decoder, typ reflect.Type, path string) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	return membersFrom(dec, tok, typ, path)
}

func membersFrom(dec *json.Decoder, tok json.Token, typ reflect.Type, path string) error {
	for typ != nil && typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	delim, opens := tok.(json.Delim)
	if !opens {
		return nil
	}
	switch delim {
	case '[':
		var elem reflect.Type
		if typ != nil && (typ.Kind() == reflect.Slice || typ.Kind() == reflect.Array) {
			elem = typ.Elem()
		}
		for i := 1; dec.More(); i++ {
			if err := members(dec, elem, path+"["+strconv.Itoa(i)+"]"); err != nil {
				return err
			}
		}
	case '{':
		fields := map[string]reflect.Type{}
		if typ != nil && typ.Kind() == reflect.Struct {
			for i := range typ.NumField() {
				if !typ.Field(i).IsExported() {
					continue
				}
				name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
				fields[name] = typ.Field(i).Type
			}
		}
		seen := map[string]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			name, _ := key.(string)
			at := strings.TrimPrefix(path+"."+name, ".")
			field, known := fields[name]
			if !known || seen[name] {
				return fmt.Errorf("%w: member %s", ErrMalformed, at)
			}
			seen[name] = true
			if err := members(dec, field, at); err != nil {
				return err
			}
		}
	}
	_, err := dec.Token()
	return err
}
