package opensysml

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// Format is a representation a model is written in or read from.
type Format string

// The formats conversion and migration accept. There are three canonical ones
// that are written, FormatSysML, FormatTTL and FormatAPIJSON, and a Conversion
// or a Migration answers by those names whichever alias was asked for. RDF and
// the API's JSON element form, in any spelling, are one experimental mapping,
// which a Conversion reports; so is migration from FormatXMI, which is only
// ever read, and only by MigrateFile and MigrateSource.
const (
	FormatSysML Format = "sysml"
	FormatTTL   Format = "ttl"
	// FormatKerML and FormatText are aliases of FormatSysML: notation is one
	// format, read and written by the same parser and printer.
	FormatKerML Format = "kerml"
	FormatText  Format = "text"
	// FormatTurtle and FormatRDF are aliases of FormatTTL, the one RDF
	// serialization written.
	FormatTurtle  Format = "turtle"
	FormatRDF     Format = "rdf"
	FormatAPIJSON Format = "api-json"
	// FormatJSON is an alias of FormatAPIJSON, the OMG API's JSON element
	// form of the same graph FormatTTL writes.
	FormatJSON Format = "json"
	// FormatXMI is SysML v1 as UML XMI 2.5.1 with the SysML profile applied,
	// an Eclipse UML2 .uml file or a .mdzip archive: an input to MigrateFile and
	// MigrateSource only, which answer every v1 form by this name. Asking to
	// write it, or to convert from it, is refused.
	FormatXMI Format = "xmi"
	// FormatUML and FormatMDZip name the Eclipse UML2 and the Cameo/MagicDraw
	// archive forms of FormatXMI, for a v1 file whose extension does not say.
	FormatUML   Format = "uml"
	FormatMDZip Format = "mdzip"
)

// isV1 reports whether a format names SysML v1 in any of its forms.
func (f Format) isV1() bool {
	return f == FormatXMI || f == FormatUML || f == FormatMDZip
}

// v1Extensions are the file extensions a SysML v1 model is inferred from.
var v1Extensions = []string{".xmi", ".uml", ".mdzip"}

// pathIsV1 reports whether a file's extension names a SysML v1 model.
func pathIsV1(path string) bool {
	return slices.Contains(v1Extensions, strings.ToLower(filepath.Ext(path)))
}

// ConvertOption configures Convert and ConvertFile.
type ConvertOption func(*convertOptions)

type convertOptions struct {
	from         Format
	tolerated    bool
	idForm       IDForm
	libraryStubs bool
	inherited    bool
	documents    []string
	compact      bool
	omitDerived  bool
	keepDerived  []string
	checked      bool
	projection   *Projection
}

// Projection names the api-json elements a caller reads.
// Its selectors are unioned; all empty writes the whole model.
type Projection struct {
	// QualifiedNames selects elements by their written qualifiedName.
	QualifiedNames []string
	// Metaclasses selects elements by their written @type.
	Metaclasses []string
	// AnnotationTypes selects annotations whose annotating element's metaclass
	// or metadata-definition name is named, and the elements they annotate.
	AnnotationTypes []string
}

// IDForm is how a graph notation (Turtle, API JSON) spells the ids of elements
// that declared none.
type IDForm string

const (
	// IDFormQualified derives each id from the element's qualified name; the default.
	IDFormQualified IDForm = "qualified"
	// IDFormUUID writes name-based uuids under each root package, the library convention.
	IDFormUUID IDForm = "uuid"
)

// WithIDForm spells derived element ids as form when a graph notation is
// written; declared ids are unchanged. Refused for a notation target.
func WithIDForm(form IDForm) ConvertOption {
	return func(o *convertOptions) { o.idForm = form }
}

// WithLibraryStubs restores the pre-0.11.0 ownerless library stubs in API JSON instead of
// the bare references listed in Conversion.LibraryReferences; requires convert_library_stubs.
func WithLibraryStubs() ConvertOption {
	return func(o *convertOptions) { o.libraryStubs = true }
}

// WithInheritedMembers has API JSON also carry the derived lists of each Namespace's and Type's
// inherited and imported members; without it an element carries its owned structure.
func WithInheritedMembers() ConvertOption {
	return func(o *convertOptions) { o.inherited = true }
}

// WithDocuments writes only the named documents of a parsed model, named as the parse named them; the others
// are read for the references into them. No name writes every document. Convert only; requires convert_documents.
func WithDocuments(names ...string) ConvertOption {
	return func(o *convertOptions) { o.documents = slices.Clone(names) }
}

// WithCompact writes notation as the compact API JSON document (api-json-compact/1): one table of element ids
// and every reference an index into it. Refused for any other target; requires convert_compact.
func WithCompact() ConvertOption {
	return func(o *convertOptions) { o.compact = true }
}

// WithOmitDerived leaves the metamodel's derived properties out of a compact document, except the ones keep
// names as the element form does ("owner", "qualifiedName"). Refused without WithCompact; requires convert_compact.
func WithOmitDerived(keep ...string) ConvertOption {
	return func(o *convertOptions) { o.omitDerived, o.keepDerived = true, slices.Clone(keep) }
}

// WithProjection writes only the named api-json elements, byte-identical
// to a whole-corpus conversion. Requires convert_projection.
func WithProjection(p Projection) ConvertOption {
	return func(o *convertOptions) { o.projection = &p }
}

// WithCheckDiagnostics adds the semantic check's diagnostics to Conversion.Diagnostics, each with its severity
// and code as a parse reports them. Notation sources only; requires convert_check_diagnostics.
func WithCheckDiagnostics() ConvertOption {
	return func(o *convertOptions) { o.checked = true }
}

// LibraryReference is a standard-library element an API JSON conversion
// references outside its element array, in place of a library stub.
type LibraryReference struct {
	ID            string
	QualifiedName string
	// Type is the element's metaclass, as API JSON's @type spells it.
	Type string
}

// WithFromFormat names the notation to read, for a file whose extension does
// not say and for inline content, which has no extension. Convert refuses it:
// a parse established what a parsed model was written in.
func WithFromFormat(from Format) ConvertOption {
	return func(o *convertOptions) { o.from = from }
}

// WithTolerateSyntaxErrors writes notation back out even where the parser could
// not read all of it, reporting the syntax errors as diagnostics. Notation to
// notation only: every other direction builds a graph, where unreadable
// declarations would go missing silently.
func WithTolerateSyntaxErrors() ConvertOption {
	return func(o *convertOptions) { o.tolerated = true }
}

// Conversion is a model written in another representation.
type Conversion struct {
	// Content is the converted model.
	Content string
	// From and To are the formats used, so a caller that let the source format be
	// inferred learns what it was inferred as.
	From Format
	To   Format
	// Experimental is the service's own word that the conversion is not yet stable, as RDF
	// and API JSON are not; an older service's mark is read instead.
	Experimental bool
	// ExperimentalNotice says what is experimental about the conversion, empty
	// when it is not.
	ExperimentalNotice string
	// Diagnostics are the syntax errors tolerated, when any were, and under WithCheckDiagnostics the
	// semantic check's findings too; each carries its own Severity and Code.
	Diagnostics []Diagnostic
	// LibraryReferences are the standard-library elements an API JSON conversion
	// references outside its element array; empty for any other format.
	LibraryReferences []LibraryReference
}

func (c *client) Convert(ctx context.Context, model *Model, to Format, opts ...ConvertOption) (*Conversion, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	req := convertRequest(to, opts)
	if req.FromFormat != "" {
		return nil, &StatusError{
			Code:    CodeInvalidArgument,
			Message: "WithFromFormat does not apply to a parsed model: it is read as the notation the parse read",
		}
	}
	req.Source = &pb.ConvertRequest_ModelHash{ModelHash: hash}
	return c.convert(ctx, req)
}

func (c *client) ConvertFile(ctx context.Context, path string, to Format, opts ...ConvertOption) (*Conversion, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req := convertRequest(to, opts)
	if Format(req.FromFormat).isV1() || (req.FromFormat == "" && pathIsV1(path)) {
		return nil, notMigrated(path, "call MigrateFile with the same path")
	}
	req.Source = &pb.ConvertRequest_FilePath{FilePath: path}
	return c.convert(ctx, req)
}

// notMigrated is the refusal of a SysML v1 model offered for conversion, in the
// wording every surface refuses it in.
func notMigrated(name, remedy string) error {
	refused := &convert.NotMigratedError{Name: name, Remedy: remedy}
	return &StatusError{Code: CodeInvalidArgument, Message: refused.Error()}
}

func (c *client) ConvertSource(
	ctx context.Context,
	content string,
	to Format,
	opts ...ConvertOption,
) (*Conversion, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req := convertRequest(to, opts)
	if Format(req.FromFormat).isV1() {
		return nil, notMigrated("inline content", "call MigrateSource with the same content")
	}
	req.Source = &pb.ConvertRequest_Content{Content: content}
	return c.convert(ctx, req)
}

func convertRequest(to Format, opts []ConvertOption) *pb.ConvertRequest {
	var options convertOptions
	for _, opt := range opts {
		opt(&options)
	}
	return &pb.ConvertRequest{
		FromFormat:           string(options.from),
		ToFormat:             string(to),
		TolerateSyntaxErrors: options.tolerated,
		IdForm:               string(options.idForm),
		IncludeLibraryStubs:  options.libraryStubs,
		InheritedMembers:     options.inherited,
		Documents:            options.documents,
		Compact:              options.compact,
		OmitDerived:          options.omitDerived,
		KeepDerived:          options.keepDerived,
		Projection:           projectionOf(options.projection),

		IncludeCheckDiagnostics: options.checked,
	}
}

// projectionOf copies the option into the wire message, so a caller reusing or
// changing its Projection after building the request cannot alter the request.
func projectionOf(p *Projection) *pb.ConvertProjection {
	if p == nil {
		return nil
	}
	return &pb.ConvertProjection{
		QualifiedNames:  slices.Clone(p.QualifiedNames),
		Metaclasses:     slices.Clone(p.Metaclasses),
		AnnotationTypes: slices.Clone(p.AnnotationTypes),
	}
}

// convertCapabilities are the capabilities a conversion request needs of the service: its options', then Convert's.
func convertCapabilities(req *pb.ConvertRequest) []string {
	var needed []string
	if req.IncludeLibraryStubs {
		needed = append(needed, CapabilityConvertLibraryStubs)
	}
	if req.InheritedMembers {
		needed = append(needed, CapabilityConvertInheritedMembers)
	}
	if len(req.Documents) > 0 {
		needed = append(needed, CapabilityConvertDocuments)
	}
	if req.Compact || req.OmitDerived || len(req.KeepDerived) > 0 {
		needed = append(needed, CapabilityConvertCompact)
	}
	if req.IncludeCheckDiagnostics {
		needed = append(needed, CapabilityConvertCheckDiagnostics)
	}
	if req.GetProjection() != nil && (len(req.GetProjection().GetQualifiedNames()) > 0 ||
		len(req.GetProjection().GetMetaclasses()) > 0 || len(req.GetProjection().GetAnnotationTypes()) > 0) {
		needed = append(needed, CapabilityConvertProjection)
	}
	return append(needed, CapabilityConvert)
}

func (c *client) convert(ctx context.Context, req *pb.ConvertRequest) (*Conversion, error) {
	if err := c.requireCapabilities(ctx, convertCapabilities(req)...); err != nil {
		return nil, err
	}
	resp, err := c.caller.convert(ctx, req)
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &FailureError{Op: "Convert", Message: resp.Error, Diagnostics: diagnostics}
	}
	return &Conversion{
		Content:            resp.Content,
		From:               Format(resp.FromFormat),
		To:                 Format(resp.ToFormat),
		Experimental:       experimentalOf(resp.Stability, resp.Experimental),
		ExperimentalNotice: resp.ExperimentalNotice,
		Diagnostics:        diagnostics,
		LibraryReferences:  libraryReferencesFromProto(resp.LibraryReferences),
	}, nil
}

func libraryReferencesFromProto(refs []*pb.LibraryReference) []LibraryReference {
	if len(refs) == 0 {
		return nil
	}
	out := make([]LibraryReference, 0, len(refs))
	for _, ref := range refs {
		out = append(out, LibraryReference{ID: ref.Id, QualifiedName: ref.QualifiedName, Type: ref.Type})
	}
	return out
}

// MigrateOption configures MigrateFile and MigrateSource.
type MigrateOption func(*migrateOptions)

type migrateOptions struct {
	from          Format
	report        bool
	results       bool
	layoutPath    string
	layoutContent string
	imageBaseURL  string
	strict        bool
	projectID     string
}

// WithV1Format names the v1 form to read — FormatXMI, FormatUML or
// FormatMDZip — for a file whose extension does not say and for inline
// content, which has no extension.
func WithV1Format(from Format) MigrateOption {
	return func(o *migrateOptions) { o.from = from }
}

// WithMigrationReport asks for every element's verdict in the Migration's
// Report, with the report's text as `sysml -migration-report` writes it. The
// summary and the counts come back whether or not it is given.
func WithMigrationReport() MigrateOption {
	return func(o *migrateOptions) { o.report = true }
}

// WithMigrationResults asks for the result snapshots the v1 tool stored with
// the model, indexed as `sysml -migration-results` writes them, in the
// Migration's Results.
func WithMigrationResults() MigrateOption {
	return func(o *migrateOptions) { o.results = true }
}

// WithLayoutFile lays the migrated views out from an MTIP export of the
// model's diagrams (Model_mtip.xml) at path, which the service reads.
func WithLayoutFile(path string) MigrateOption {
	return func(o *migrateOptions) { o.layoutPath, o.layoutContent = path, "" }
}

// WithLayout lays the migrated views out from an MTIP export carried inline.
func WithLayout(content string) MigrateOption {
	return func(o *migrateOptions) { o.layoutContent, o.layoutPath = content, "" }
}

// WithImageBaseURL resolves a server-relative image reference in a v1 comment
// (<img src="/projects/…">) against an absolute http(s) URL.
func WithImageBaseURL(url string) MigrateOption {
	return func(o *migrateOptions) { o.imageBaseURL = url }
}

// WithStrict writes only notation a pinned SysML v2 production admits: a
// construct whose only v2 form is an OpenSysML extension (a deferred event, a
// choice, junction or history pseudostate) is reported unmapped instead of
// written.
func WithStrict() MigrateOption {
	return func(o *migrateOptions) { o.strict = true }
}

// WithProjectID binds the migrated model to the repository project id and writes each v1
// element's xmi:id as the identity of the named declaration written for it, as
// `sysml -migrate -project-id` does, so a later migration of the same model writes the
// same ids. WithStrict writes neither. It needs CapabilityMigrateProjectID; an id that
// names no project is refused.
func WithProjectID(id string) MigrateOption {
	return func(o *migrateOptions) { o.projectID = id }
}

// Migration is a SysML v1 model written as a v2 one, with the account of what
// the migration did with every v1 element. Migration is not a lossless
// conversion: the Report says which elements were mapped, approximated, left
// unmapped or skipped.
type Migration struct {
	// Content is the migrated model.
	Content string
	// From is FormatXMI whichever v1 form was read; To is the format written,
	// canonical whichever alias was asked for.
	From Format
	To   Format
	// Experimental is the service's own word that what the migration writes may change
	// without a compatibility path; a service too old to state it is read as saying so.
	Experimental bool
	// ExperimentalNotice says what is experimental about the migration, in the wording
	// every surface reports it in; empty when it is not.
	ExperimentalNotice string
	// Report accounts for the migration: its Summary and counts always, its
	// Entries and Text when WithMigrationReport asked for them.
	Report *MigrationReport
	// Results is the JSON index of the result snapshots the v1 tool stored,
	// what `sysml -compare-results` reads, when WithMigrationResults asked for
	// it; empty otherwise.
	Results string
	// Files are the image files the migrated model refers to by relative path,
	// to be written beside it; empty when it refers to none.
	Files map[string][]byte
}

// MigrationReport accounts for every element of a SysML v1 model.
type MigrationReport struct {
	// Source names the v1 document migrated; Exporter the tool that wrote it,
	// when the document says.
	Source   string
	Exporter string
	// Summary is the one-line account `sysml -migrate` prints.
	Summary string
	// The verdict counts: mapped to a v2 counterpart that states the same
	// thing, approximated by a v2 form that loses or restates part of what v1
	// said, left unmapped and recorded as a comment where the element stood,
	// or skipped as a profile, library or notation-only element nothing in the
	// model refers to.
	Mapped       int
	Approximated int
	Unmapped     int
	Skipped      int
	// Entries are every element's verdict, when WithMigrationReport asked for
	// them; Text is then the report as `sysml -migration-report` writes it.
	Entries []MigrationEntry
	Text    string
}

// MigrationEntry is the verdict on one SysML v1 element.
type MigrationEntry struct {
	// ID is the element's xmi:id, the handle a v1 tool addresses it by.
	ID string
	// Kind is the element as modeled — its stereotype when one classifies it,
	// else its UML metaclass — and Name its qualified name in v1.
	Kind string
	Name string
	// Target is the v2 declaration written for it, a qualified name with its
	// keyword, or empty when nothing was.
	Target string
	// Verdict is "mapped", "approximated", "unmapped" or "skipped", and Note
	// says why for every verdict but mapped.
	Verdict string
	Note    string
}

func (c *client) MigrateFile(ctx context.Context, path string, to Format, opts ...MigrateOption) (*Migration, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req := migrateRequest(to, opts)
	req.Source = &pb.MigrateRequest_FilePath{FilePath: path}
	return c.migrate(ctx, req)
}

func (c *client) MigrateSource(
	ctx context.Context,
	content []byte,
	to Format,
	opts ...MigrateOption,
) (*Migration, error) {
	done, err := c.begin()
	if err != nil {
		return nil, err
	}
	defer done()
	req := migrateRequest(to, opts)
	req.Source = &pb.MigrateRequest_Content{Content: content}
	return c.migrate(ctx, req)
}

func migrateRequest(to Format, opts []MigrateOption) *pb.MigrateRequest {
	var options migrateOptions
	for _, opt := range opts {
		opt(&options)
	}
	req := &pb.MigrateRequest{
		FromFormat:   string(options.from),
		ToFormat:     string(to),
		Report:       options.report,
		Results:      options.results,
		ImageBaseUrl: options.imageBaseURL,
		Strict:       options.strict,
		ProjectId:    options.projectID,
	}
	switch {
	case options.layoutPath != "":
		req.Layout = &pb.MigrateRequest_LayoutPath{LayoutPath: options.layoutPath}
	case options.layoutContent != "":
		req.Layout = &pb.MigrateRequest_LayoutContent{LayoutContent: options.layoutContent}
	}
	return req
}

func (c *client) migrate(ctx context.Context, req *pb.MigrateRequest) (*Migration, error) {
	needed := []string{CapabilityMigrate}
	if req.ProjectId != "" {
		needed = append(needed, CapabilityMigrateProjectID)
	}
	if err := c.requireCapabilities(ctx, needed...); err != nil {
		return nil, err
	}
	resp, err := c.caller.migrate(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "Migrate", Message: resp.Error}
	}
	return migrationFromProto(resp), nil
}

// Edit is one source-preserving change to a model's notation. A type switch
// over the supported edit operations is exhaustive.
type Edit interface {
	isEdit()
}

// SetValue sets the value of a feature that already exists, replacing the
// expression of its `= <expr>` or adding one before the declaration's `;`.
type SetValue struct {
	// Target is the element to edit, named as Symbol.ID names it.
	Target string
	// Value is the new value in SysML notation ("1050.0[SI::kg]", "mass * 2").
	Value string
}

// Rename rewrites a declaration's name token. References are not updated: a
// rename of a referenced element is refused, naming what refers to it.
type Rename struct {
	// Target is the element to rename, named as Symbol.ID names it.
	Target string
	// NewName is the new declared name; it must lex as an identifier.
	NewName string
}

// AddMember inserts a declaration into a namespace or the document root.
type AddMember struct {
	// Owner is the namespace to receive the declaration; empty is the document root.
	Owner string
	// Kind is the written declaration kind, such as "part def" or "class".
	Kind string
	// Name is the declared identifier.
	Name string
	// Type is an optional type target for a usage, written as notation.
	Type string
	// Multiplicity is optional and includes its brackets, such as "[0..*]".
	Multiplicity string
	// Value is an optional value expression, written as notation.
	Value string
	// Specializes are optional specialization targets for a definition.
	Specializes []string
	// IsAbstract declares the definition or usage abstract.
	IsAbstract bool
	// Redefines are optional redefinition targets for a usage.
	Redefines []string
	// IsDefault writes the value with the default assignment keyword.
	IsDefault bool
	// Direction is an optional usage direction: "in", "out" or "inout".
	Direction string
	// MetadataPrefixes are metadata types prefixed to the new member with #.
	MetadataPrefixes []string
	// BodyExpression is the optional condition stated in a constraint-kind member's body.
	BodyExpression string
	// Doc is optional documentation body text, written as the declaration's
	// first body member `doc /* ... */` that reads back as exactly this text.
	Doc string
}

// AddSatisfy inserts a satisfy usage into any package or body that admits behavior usages.
type AddSatisfy struct {
	// Owner is the package or body receiving the usage.
	Owner string
	// Requirement is the requirement feature reference.
	Requirement string
	// By is the optional satisfying feature reference.
	By string
	// Asserted marks the usage asserted.
	Asserted bool
	// Negated marks the usage negated.
	Negated bool
}

// AddRequirementConstraint inserts a require or assume constraint.
type AddRequirementConstraint struct {
	// Owner is the requirement-like namespace receiving the constraint.
	Owner string
	// Kind is "require" or "assume".
	Kind string
	// Expression is the required constraint expression.
	Expression string
	// Name is the optional constraint name.
	Name string
}

// AddTransition inserts a state transition or entry transition into a state body.
type AddTransition struct {
	// Owner is the state definition or usage receiving the transition.
	Owner string
	// Name is the optional transition name.
	Name string
	// Source is the source feature reference; empty only for an entry transition.
	Source string
	// Target is the target feature reference.
	Target string
	// Trigger is optional text after `accept`.
	Trigger string
	// Guard is an optional boolean expression after `if`.
	Guard string
	// Effect is optional effect text after `do`.
	Effect string
	// Initial writes an entry transition instead of a regular transition.
	Initial bool
}

// AddVerify inserts a verify usage into a verification case objective.
type AddVerify struct {
	// Owner is the verification case or objective receiving the verify usage.
	Owner string
	// Requirement is the requirement reference to verify.
	Requirement string
}

// MetadataValue is one feature binding in a metadata usage.
type MetadataValue struct {
	// Feature is the metadata feature reference.
	Feature string
	// Value is the feature value expression, written as notation.
	Value string
}

// AddMetadata inserts a metadata usage with optional about references and values.
type AddMetadata struct {
	// Owner is the namespace receiving the metadata usage; empty is the document root.
	Owner string
	// MetadataType is the metadata definition reference.
	MetadataType string
	// Name is the optional usage name.
	Name string
	// About are optional references annotated by this usage.
	About []string
	// Values are the metadata feature bindings.
	Values []MetadataValue
	// Shorthand writes the usage with @ instead of metadata.
	Shorthand bool
}

// AddMetadataPrefix adds a metadata prefix to an existing declaration.
type AddMetadataPrefix struct {
	// Target is the declaration to annotate, by its qualified name.
	Target string
	// MetadataType is the metadata definition reference.
	MetadataType string
}

// AddEntryTransition constructs an entry transition to target in owner.
func AddEntryTransition(owner, target string) AddTransition {
	return AddTransition{Owner: owner, Target: target, Initial: true}
}

// AddSequence inserts a succession or action-body statement into an action body
// (SysML.xtext:1607 ActionBodyParameter, 1442 AcceptNode, 1499 SendNode, 1535 AssignmentNode, 1596 IfNode, 1615 WhileLoopNode, 1624 ForLoopNode, 1641 TerminateNode, 1703 TargetSuccession, 1708 GuardedTargetSuccession, 1714 DefaultTargetSuccession; formal/2026-03-02).
type AddSequence struct {
	// Owner is the action definition or usage receiving the member.
	Owner string
	// Keyword is "first", "then", "", "if" or "else".
	Keyword string
	// Ref is the node a bare `first <ref>;`/`then <ref>;` names; empty when
	// the `then` declares a member instead.
	Ref string
	// MemberKind is the action-body item kind, or a kind declared by `then`.
	MemberKind string
	// MemberName is the optional declared name of the `then`-declared member.
	MemberName string
	// Type is an optional typing target of the `then`-declared member.
	Type string
	// After names the body member the new member follows; empty appends it
	// at the end of the body.
	After string
	// Condition, Value, Target, Via, Until and Parameter describe the new
	// action-body statement fields.
	Condition    string
	Value        string
	Target       string
	Via          string
	Until        string
	Parameter    string
	Multiplicity string
	// Body and Else are recursively authored items; nested items have empty
	// Owner and After.
	Body []AddSequence
	Else []AddSequence
}

func (a AddSequence) needsActionBodyStatementAuthoring() bool {
	return a.needsActionBodyStatementAuthoringAt(0)
}

func (a AddSequence) needsActionBodyStatementAuthoringAt(depth int) bool {
	if depth > 128 {
		return false
	}
	if a.Keyword == "if" || a.Keyword == "else" ||
		(a.Keyword == "" && a.MemberKind != "") || a.Condition != "" ||
		a.Value != "" || a.Target != "" || a.Via != "" || a.Until != "" ||
		a.Parameter != "" || a.Multiplicity != "" || len(a.Body) > 0 ||
		len(a.Else) > 0 {
		return true
	}
	switch a.MemberKind {
	case "accept", "send", "assign", "if", "while", "loop", "for", "terminate":
		return true
	}
	for _, item := range a.Body {
		if item.needsActionBodyStatementAuthoringAt(depth + 1) {
			return true
		}
	}
	for _, item := range a.Else {
		if item.needsActionBodyStatementAuthoringAt(depth + 1) {
			return true
		}
	}
	return false
}

// AddImport inserts an import declaration into a namespace body or the
// document root.
type AddImport struct {
	// Owner is the namespace receiving the import; empty is the document root.
	Owner string
	// Visibility is "private", "public" or "protected"; empty writes "private".
	Visibility string
	// Target is the imported qualified name, optionally rooted "$::", suffixed
	// "::*" for a namespace import.
	Target string
	// Recursive writes "::**" to import recursively.
	Recursive bool
	// All writes "import all" to import non-public members too.
	All bool
	// Filters are filter conditions, each written as "[<expression>]".
	Filters []string
}

// AddDocumentation adds `doc /* ... */` as the first body member of an
// existing declaration, opening a body for one ended by `;`.
type AddDocumentation struct {
	// Target is the documented declaration, by qualified name.
	Target string
	// Body is the documentation text, read back exactly as Documentation::body;
	// it may not contain `*/`, which closes a comment, or a carriage return.
	Body string
	// Name is the documentation's optional declared name.
	Name string
	// Locale is the optional locale, written as `locale "..."`.
	Locale string
	// Replace rewrites the one documentation Target owns instead of refusing.
	Replace bool
}

// AddComment inserts `comment [name] [about a, b] [locale "..."] /* ... */`
// where a new member of Owner goes, opening a body for one ended by `;`.
type AddComment struct {
	// Owner is the namespace receiving the comment; empty is the document root.
	Owner string
	// Body is the comment text, read back exactly as Comment::body; it may not
	// contain `*/`, which closes a comment, or a carriage return.
	Body string
	// Name is the comment's optional declared name.
	Name string
	// About are the optional annotated elements, by qualified name.
	About []string
	// Locale is the optional locale, written as `locale "..."`.
	Locale string
}

// AddNote writes the line note `// text` on its own line above a declaration.
// A note is lexical trivia, not a model element.
type AddNote struct {
	// Target is the declaration the note precedes, by qualified name.
	Target string
	// Text is the one line of note text; it may not contain a line break.
	Text string
}

// AddConnection inserts a connection-like usage into a namespace or document root.
type AddConnection struct {
	// Owner is the namespace to receive the usage; empty is the document root.
	Owner string
	// Kind is the written connection kind, such as "allocation" or "flow".
	Kind string
	// From is the first feature reference, written as notation.
	From string
	// To is the second feature reference, written as notation.
	To string
	// Name is the optional declared identifier.
	Name string
	// Type is an optional typing target.
	Type string
}

// Delete removes a declaration and the trivia it owns.
type Delete struct {
	// Target is the declaration to remove, by qualified name.
	Target string
	// Cascade also removes the declarations that refer to Target.
	Cascade bool
}

// Move re-parents a declaration into another namespace of the same document,
// carrying its body and owned trivia and respelling the references it breaks.
type Move struct {
	// Target is the declaration to move, by qualified name.
	Target string
	// Owner is the namespace to receive it; empty is the document root.
	Owner string
}

func (SetValue) isEdit()   { /* marker: closed Edit set */ }
func (Rename) isEdit()     { /* marker: closed Edit set */ }
func (AddMember) isEdit()  { /* marker: closed Edit set */ }
func (AddSatisfy) isEdit() { /* marker: closed Edit set */ }
func (AddRequirementConstraint) isEdit() {
	/* marker: closed Edit set */
}
func (AddTransition) isEdit() { /* marker: closed Edit set */ }
func (AddVerify) isEdit()     { /* marker: closed Edit set */ }
func (AddMetadata) isEdit()   { /* marker: closed Edit set */ }
func (AddMetadataPrefix) isEdit() {
	/* marker: closed Edit set */
}
func (AddSequence) isEdit()   { /* marker: closed Edit set */ }
func (AddImport) isEdit()     { /* marker: closed Edit set */ }
func (AddConnection) isEdit() { /* marker: closed Edit set */ }
func (Delete) isEdit()        { /* marker: closed Edit set */ }
func (Move) isEdit()          { /* marker: closed Edit set */ }
func (AddDocumentation) isEdit() {
	/* marker: closed Edit set */
}
func (AddComment) isEdit() { /* marker: closed Edit set */ }
func (AddNote) isEdit()    { /* marker: closed Edit set */ }

// EditFailure says why edits were refused.
type EditFailure int32

// The refusals ApplyEdits reports. Every refusal is one of these: an edit is
// never silently dropped.
const (
	EditFailureUnspecified       EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_UNSPECIFIED)
	EditFailureNoOperations      EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_NO_OPERATIONS)
	EditFailureUnknownTarget     EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_UNKNOWN_TARGET)
	EditFailureAmbiguousTarget   EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_AMBIGUOUS_TARGET)
	EditFailureNotValued         EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_NOT_VALUED)
	EditFailureInvalidValue      EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_INVALID_VALUE)
	EditFailureInvalidName       EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_INVALID_NAME)
	EditFailureNotNamed          EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_NOT_NAMED)
	EditFailureRenameReferenced  EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_RENAME_REFERENCED)
	EditFailureOverlappingEdits  EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_OVERLAPPING_EDITS)
	EditFailureResultInvalid     EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_RESULT_INVALID)
	EditFailureOwnerUnknown      EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_OWNER_UNKNOWN)
	EditFailureOwnerNotNamespace EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_OWNER_NOT_NAMESPACE)
	EditFailureIllegalKind       EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_ILLEGAL_KIND)
	EditFailureMemberNameTaken   EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_MEMBER_NAME_TAKEN)
	EditFailureDeleteReferenced  EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_DELETE_REFERENCED)
	EditFailureOwnerInsideTarget EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_OWNER_INSIDE_TARGET)
	EditFailureMoveReferenced    EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_MOVE_REFERENCED)
	// EditFailureReferencedElsewhere is a rename, delete or move of a declaration
	// referred to from a document the edit cannot rewrite, such as a library.
	EditFailureReferencedElsewhere EditFailure = EditFailure(pb.EditFailure_EDIT_FAILURE_REFERENCED_ELSEWHERE)
)

// String names the refusal as the wire enum spells it.
func (f EditFailure) String() string {
	return pb.EditFailure(f).String()
}

// EditResult is a model's source with every edit applied.
type EditResult struct {
	// Documents is the edited notation of every document the edits rewrote: the
	// edited document first when it is among them, then the others in name order.
	// A single-document model's one document is always listed; a document of
	// several the edits left as parsed is not.
	Documents []EditedDocument
	// Applied says what each edit changed, grouped by document in the order
	// Documents lists them and in request order within a document.
	Applied []AppliedEdit
	// Diagnostics the edited source was found to have, when any.
	Diagnostics []Diagnostic
}

// EditedDocument is the edited notation of one document of a model.
type EditedDocument struct {
	// Name is the document's name as the parse gave it: a File's path, a
	// Document's Name, or the position of an inline document named neither.
	Name string
	// Content is the edited notation, byte-identical to the source outside the
	// edited spans.
	Content string
}

// AppliedEdit is one byte range of the original source an edit replaced.
type AppliedEdit struct {
	// Index is the edit's position in the request, so an answer maps back to its ask.
	Index int
	// Target is the element edited, as the request named it.
	Target string
	// Document is the document the bytes belong to, named as in EditedDocument.
	Document string
	// Offset and Length are the bytes replaced; Length is zero for an insertion.
	Offset int
	Length int
	// OldText is what was there, empty for an insertion; NewText what was written.
	OldText string
	NewText string
}

// Referrer is one declaration referring to the target of a refused rename,
// delete or move, with the document declaring it.
type Referrer struct {
	// Name is the referring declaration, as the notation names it.
	Name string
	// Document is the document declaring it, named as in EditedDocument.
	Document string
}

func (c *client) ApplyEdits(ctx context.Context, model *Model, edits ...Edit) (*EditResult, error) {
	return c.ApplyDocumentEdits(ctx, model, "", edits...)
}

func (c *client) requireCapabilities(ctx context.Context, capabilities ...string) error {
	info, err := c.serverInfo(ctx)
	if err != nil {
		return err
	}
	for _, capability := range capabilities {
		if !info.Has(capability) {
			return &StatusError{
				Code:    CodeUnimplemented,
				Message: fmt.Sprintf("capability %q is unavailable", capability),
			}
		}
	}
	return nil
}

func (c *client) ApplyDocumentEdits(ctx context.Context, model *Model, document string, edits ...Edit) (*EditResult, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	// The notation is read from Documents, which only a service with the
	// edit_documents capability answers (one without it ignores a document name).
	if err := c.requireCapabilities(ctx, append(requiredCapabilities(edits), CapabilityEditDocuments)...); err != nil {
		return nil, err
	}
	req := &pb.ApplyEditsRequest{ModelHash: hash, Document: document, AcceptDocuments: true}
	for _, edit := range edits {
		operation, err := editToProto(edit)
		if err != nil {
			return nil, err
		}
		req.Operations = append(req.Operations, operation)
	}
	if err := c.requireCapabilities(ctx, CapabilityApplyEdits); err != nil {
		return nil, err
	}
	resp, err := c.caller.applyEdits(ctx, req)
	if err != nil {
		return nil, err
	}
	diagnostics := diagnosticsFromProto(resp.Diagnostics)
	if resp.Error != "" {
		return nil, &EditError{
			FailureError: FailureError{Op: "ApplyEdits", Message: resp.Error, Diagnostics: diagnostics},
			Failure:      EditFailure(resp.Failure),
			Referring:    append([]string(nil), resp.ReferringElements...),
			Referrers:    referrersFromProto(resp.Referrers),
		}
	}
	result := &EditResult{Diagnostics: diagnostics}
	for _, doc := range resp.Documents {
		result.Documents = append(result.Documents, EditedDocument{Name: doc.Name, Content: doc.Content})
	}
	result.Applied = appliedFromProto(resp.Applied)
	return result, nil
}

// addMemberToProto states a member as the wire does.
func addMemberToProto(operation AddMember) *pb.AddMemberEdit {
	return &pb.AddMemberEdit{
		Owner:            operation.Owner,
		Kind:             operation.Kind,
		Name:             operation.Name,
		Type:             operation.Type,
		Multiplicity:     operation.Multiplicity,
		Value:            operation.Value,
		Specializes:      append([]string(nil), operation.Specializes...),
		IsAbstract:       operation.IsAbstract,
		Redefines:        append([]string(nil), operation.Redefines...),
		IsDefault:        operation.IsDefault,
		Direction:        operation.Direction,
		MetadataPrefixes: append([]string(nil), operation.MetadataPrefixes...),
		BodyExpression:   operation.BodyExpression,
		Doc:              operation.Doc,
	}
}

// appliedFromProto reports what each edit replaced.
func appliedFromProto(edits []*pb.AppliedEdit) []AppliedEdit {
	var out []AppliedEdit
	for _, applied := range edits {
		out = append(out, AppliedEdit{
			Index:    int(applied.OperationIndex),
			Target:   applied.Target,
			Document: applied.Document,
			Offset:   int(applied.Offset),
			Length:   int(applied.Length),
			OldText:  applied.OldText,
			NewText:  applied.NewText,
		})
	}
	return out
}

// requiredCapabilities names the capabilities the edits need the service to
// advertise, in a fixed order.
func requiredCapabilities(edits []Edit) []string {
	required := map[string]bool{}
	for _, operation := range edits {
		switch operation := operation.(type) {
		case AddMember:
			addMemberCapabilities(operation, required)
		case AddConnection:
			required[CapabilityConnectionAuthoring] = true
		case AddSatisfy:
			required[CapabilitySatisfyAuthoring] = true
		case AddRequirementConstraint:
			required[CapabilityRequirementConstraintAuthoring] = true
		case AddTransition:
			required[CapabilityTransitionAuthoring] = true
		case AddVerify:
			required[CapabilityVerificationObjectiveAuthoring] = true
		case AddMetadata:
			required[CapabilityMetadataAuthoring] = true
		case AddMetadataPrefix:
			required[CapabilityMetadataPrefixAuthoring] = true
		case AddSequence:
			required[CapabilitySequenceAuthoring] = true
			if operation.needsActionBodyStatementAuthoring() {
				required[CapabilityActionBodyStatementAuthoring] = true
			}
		case AddImport:
			required[CapabilityImportAuthoring] = true
		case AddDocumentation:
			required[CapabilityDocumentationAuthoring] = true
		case AddComment, AddNote:
			required[CapabilityCommentAuthoring] = true
		case Delete, Move:
		default:
			continue
		}
		required[CapabilityAuthoring] = true
	}
	var names []string
	for _, capability := range []string{
		CapabilityAuthoring, CapabilityConnectionAuthoring,
		CapabilitySatisfyAuthoring, CapabilityRequirementConstraintAuthoring,
		CapabilityMemberModifiers, CapabilityTransitionAuthoring,
		CapabilityVerificationObjectiveAuthoring, CapabilityMetadataAuthoring,
		CapabilityMetadataPrefixAuthoring,
		CapabilitySequenceAuthoring, CapabilityImplicitParameters,
		CapabilityActionBodyStatementAuthoring,
		CapabilityConstraintBodyAuthoring, CapabilityStateActionAuthoring,
		CapabilityImportAuthoring, CapabilityDocumentationAuthoring,
		CapabilityCommentAuthoring,
	} {
		if required[capability] {
			names = append(names, capability)
		}
	}
	return names
}

// addMemberCapabilities marks the capabilities the member's kind and prefixes need.
func addMemberCapabilities(operation AddMember, required map[string]bool) {
	if operation.Kind == "" {
		required[CapabilityImplicitParameters] = true
	}
	if operation.IsAbstract || len(operation.Redefines) > 0 ||
		operation.IsDefault || operation.Direction != "" ||
		operation.Kind == "ref" || operation.Kind == "return" {
		required[CapabilityMemberModifiers] = true
	}
	if operation.Kind == "objective" && operation.Name == "" {
		required[CapabilityVerificationObjectiveAuthoring] = true
	}
	if len(operation.MetadataPrefixes) > 0 {
		required[CapabilityMetadataAuthoring] = true
	}
	if operation.BodyExpression != "" ||
		operation.Kind == "assert" || operation.Kind == "assert not" ||
		operation.Kind == "assert constraint" || operation.Kind == "assert not constraint" {
		required[CapabilityConstraintBodyAuthoring] = true
	}
	switch operation.Kind {
	case "exhibit state", "exhibit", "entry action", "do action", "exit action":
		required[CapabilityStateActionAuthoring] = true
	}
	if operation.Doc != "" {
		required[CapabilityDocumentationAuthoring] = true
	}
}

func referrersFromProto(referrers []*pb.Referrer) []Referrer {
	if len(referrers) == 0 {
		return nil
	}
	out := make([]Referrer, 0, len(referrers))
	for _, r := range referrers {
		out = append(out, Referrer{Name: r.Name, Document: r.Document})
	}
	return out
}

func editToProto(edit Edit) (*pb.EditOperation, error) {
	switch operation := edit.(type) {
	case SetValue:
		return &pb.EditOperation{Operation: &pb.EditOperation_SetValue{SetValue: &pb.SetValueEdit{
			Target: operation.Target,
			Value:  operation.Value,
		}}}, nil
	case Rename:
		return &pb.EditOperation{Operation: &pb.EditOperation_Rename{Rename: &pb.RenameEdit{
			Target:  operation.Target,
			NewName: operation.NewName,
		}}}, nil
	case AddMember:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddMember{AddMember: addMemberToProto(operation)}}, nil
	case AddSatisfy:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddSatisfy{
			AddSatisfy: &pb.AddSatisfyEdit{
				Owner: operation.Owner, Requirement: operation.Requirement,
				SatisfyingFeature: operation.By, IsAsserted: operation.Asserted,
				IsNegated: operation.Negated,
			},
		}}, nil
	case AddRequirementConstraint:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddRequirementConstraint{
			AddRequirementConstraint: &pb.AddRequirementConstraintEdit{
				Owner: operation.Owner, Kind: operation.Kind,
				Expression: operation.Expression, Name: operation.Name,
			},
		}}, nil
	case AddTransition:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddTransition{
			AddTransition: &pb.AddTransitionEdit{
				Owner: operation.Owner, Name: operation.Name, Source: operation.Source,
				Target: operation.Target, Trigger: operation.Trigger, Guard: operation.Guard,
				Effect: operation.Effect, Initial: operation.Initial,
			},
		}}, nil
	case AddVerify:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddVerify{
			AddVerify: &pb.AddVerifyEdit{
				Owner: operation.Owner, Requirement: operation.Requirement,
			},
		}}, nil
	case AddMetadata:
		values := make([]*pb.MetadataFeatureValue, 0, len(operation.Values))
		for _, value := range operation.Values {
			values = append(values, &pb.MetadataFeatureValue{
				Feature: value.Feature, Value: value.Value,
			})
		}
		return &pb.EditOperation{Operation: &pb.EditOperation_AddMetadata{
			AddMetadata: &pb.AddMetadataEdit{
				Owner: operation.Owner, MetadataType: operation.MetadataType,
				Name: operation.Name, About: append([]string(nil), operation.About...),
				Values: values, Shorthand: operation.Shorthand,
			},
		}}, nil
	case AddMetadataPrefix:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddMetadataPrefix{
			AddMetadataPrefix: &pb.AddMetadataPrefixEdit{
				Target: operation.Target, MetadataType: operation.MetadataType,
			},
		}}, nil
	case AddSequence:
		sequence, err := addSequenceToProto(operation, 0)
		if err != nil {
			return nil, err
		}
		return &pb.EditOperation{Operation: &pb.EditOperation_AddSequence{
			AddSequence: sequence,
		}}, nil
	case AddImport:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddImport{
			AddImport: &pb.AddImportEdit{
				Owner: operation.Owner, Visibility: operation.Visibility,
				Target: operation.Target, IsRecursive: operation.Recursive,
				IsImportAll: operation.All, Filters: operation.Filters,
			},
		}}, nil
	case AddDocumentation:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddDocumentation{
			AddDocumentation: &pb.AddDocumentationEdit{
				Target: operation.Target, Body: operation.Body, Name: operation.Name,
				Locale: operation.Locale, Replace: operation.Replace,
			},
		}}, nil
	case AddComment:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddComment{
			AddComment: &pb.AddCommentEdit{
				Owner: operation.Owner, Body: operation.Body, Name: operation.Name,
				About: append([]string(nil), operation.About...), Locale: operation.Locale,
			},
		}}, nil
	case AddNote:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddNote{
			AddNote: &pb.AddNoteEdit{Target: operation.Target, Text: operation.Text},
		}}, nil
	case AddConnection:
		return &pb.EditOperation{Operation: &pb.EditOperation_AddConnection{
			AddConnection: &pb.AddConnectionEdit{
				Owner: operation.Owner, Kind: operation.Kind, FromEnd: operation.From,
				ToEnd: operation.To, Name: operation.Name, Type: operation.Type,
			},
		}}, nil
	case Delete:
		return &pb.EditOperation{Operation: &pb.EditOperation_Delete{Delete: &pb.DeleteEdit{
			Target:  operation.Target,
			Cascade: operation.Cascade,
		}}}, nil
	case Move:
		return &pb.EditOperation{Operation: &pb.EditOperation_Move{Move: &pb.MoveEdit{
			Target: operation.Target,
			Owner:  operation.Owner,
		}}}, nil
	default:
		return nil, &StatusError{Code: CodeInvalidArgument, Message: "unknown edit kind"}
	}
}

func addSequenceToProto(operation AddSequence, depth int) (*pb.AddSequenceEdit, error) {
	if depth > 128 {
		return nil, &StatusError{
			Code: CodeInvalidArgument, Message: "nested action-body items exceed the maximum depth",
		}
	}
	sequence := &pb.AddSequenceEdit{
		Owner: operation.Owner, Keyword: operation.Keyword, Ref: operation.Ref,
		MemberKind: operation.MemberKind, MemberName: operation.MemberName,
		Type: operation.Type, After: operation.After, Condition: operation.Condition,
		Value: operation.Value, Target: operation.Target, Via: operation.Via,
		Until: operation.Until, Multiplicity: operation.Multiplicity,
		Parameter: operation.Parameter,
	}
	for _, item := range operation.Body {
		child, err := addSequenceToProto(item, depth+1)
		if err != nil {
			return nil, err
		}
		sequence.Body = append(sequence.Body, child)
	}
	for _, item := range operation.Else {
		child, err := addSequenceToProto(item, depth+1)
		if err != nil {
			return nil, err
		}
		sequence.ElseBody = append(sequence.ElseBody, child)
	}
	return sequence, nil
}

// experimentalOf reads whether a result is experimental: the stated status decides,
// and the mark alone where the service states none or one this client does not know.
func experimentalOf(stability pb.StabilityStatus, marked bool) bool {
	switch stability {
	case pb.StabilityStatus_STABILITY_STATUS_STABLE:
		return false
	case pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL:
		return true
	default:
		return marked
	}
}
