// Package convert is the entry point of `sysml -convert`, `%save` and the
// service's Export: it names the formats a model is read from and written to
// and drives each conversion, parsing notation and migrating SysML v1 XMI
// before handing the tree or graph to internal/translate/export.
package convert

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/format"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
)

// Format is one of the representations a model can be read from or written to.
type Format int

const (
	// FormatSysML is SysML v2 / KerML textual notation.
	FormatSysML Format = iota
	// FormatTurtle is RDF in Turtle syntax.
	FormatTurtle
	// FormatXMI is SysML v1 as UML XMI 2.5.1, the OMG SysML profile applied, or
	// a .mdzip archive holding it. It is an input format only.
	FormatXMI
	// FormatAPIJSON is the OMG SysML v2 API element form: JSON objects with
	// "@type", "@id" and the metamodel properties as keys, over the same graph
	// the Turtle mapping builds.
	FormatAPIJSON
	// FormatFMU is a Functional Mock-up Unit: a zip archive whose
	// modelDescription.xml imports as a calc def computed by the `fmi` tool.
	// It is input only.
	FormatFMU
)

const sysmlExt = ".sysml"

func (f Format) String() string {
	switch f {
	case FormatTurtle:
		return "ttl"
	case FormatXMI:
		return "xmi"
	case FormatAPIJSON:
		return "api-json"
	case FormatFMU:
		return "fmu"
	}
	return "sysml"
}

// Writable reports whether models can be written in the format.
func (f Format) Writable() bool {
	return f != FormatXMI && f != FormatFMU
}

// formatNames are the names accepted on the command line for each format.
var formatNames = map[string]Format{
	"sysml":    FormatSysML,
	"kerml":    FormatSysML,
	"text":     FormatSysML,
	"ttl":      FormatTurtle,
	"turtle":   FormatTurtle,
	"rdf":      FormatTurtle,
	"xmi":      FormatXMI,
	"uml":      FormatXMI,
	"mdzip":    FormatXMI,
	"api-json": FormatAPIJSON,
	"json":     FormatAPIJSON,
	"fmu":      FormatFMU,
}

// FormatList is the wording every surface lists the format names in.
const FormatList = "sysml, kerml, ttl, turtle, rdf, api-json, fmu or xmi/uml/mdzip (input only)"

// FormatNames returns every name ParseFormat accepts, sorted.
func FormatNames() []string {
	names := make([]string, 0, len(formatNames))
	for name := range formatNames {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// ParseFormat resolves a format name, as given to `-convert`/`-from`.
func ParseFormat(name string) (Format, error) {
	if f, ok := formatNames[strings.ToLower(strings.TrimSpace(name))]; ok {
		return f, nil
	}
	return 0, fmt.Errorf("unknown format %q: expected %s", name, FormatList)
}

// NotWritableError reports a request to write a format that is only read.
// Migrating is set when the request was a migration, so the remedy names that verb.
type NotWritableError struct {
	Format    Format
	Migrating bool
}

func (e *NotWritableError) Error() string {
	verb := "convert"
	if e.Migrating {
		verb = "migrate"
	}
	return fmt.Sprintf("cannot write %s: it is read and imported, never written; %s to sysml or ttl", e.Format, verb)
}

// UnknownFormatError reports that a path does not say which format to write.
// The remedy differs by surface — the command line has -convert/-from, the REPL only
// has the file name — so the caller supplies it with Advise.
type UnknownFormatError struct {
	Path string
	// NoExtension distinguishes a path with no extension from one whose
	// extension names a format we do not write.
	NoExtension bool
	// Advice is the surface's remedy, appended as "…, so <advice>".
	Advice string
}

func (e *UnknownFormatError) Error() string {
	reason := "expected .sysml, .kerml, .ttl or .json"
	if e.NoExtension {
		reason = "it has no extension"
	}
	msg := fmt.Sprintf("cannot tell the format of %q: %s", e.Path, reason)
	if e.Advice != "" {
		msg += ", so " + e.Advice
	}
	return msg
}

// ExtensionAdvice is the remedy every surface shares: the file name says which
// format to write. A surface with a format flag names it alongside this.
const ExtensionAdvice = "name the file with a .sysml, .kerml, .ttl, .json or .fmu extension"

// Advise returns err with the surface's remedy attached when it is an
// *UnknownFormatError, and unchanged otherwise.
func Advise(err error, advice string) error {
	var unknown *UnknownFormatError
	if errors.As(err, &unknown) {
		return &UnknownFormatError{Path: unknown.Path, NoExtension: unknown.NoExtension, Advice: advice}
	}
	return err
}

// FormatOfPath infers the format from a file extension, so that the common case
// needs no -from. A path that names no format yields an
// *UnknownFormatError carrying no advice; pass it through Advise to add the
// remedy the calling surface offers.
func FormatOfPath(path string) (Format, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case sysmlExt, ".kerml":
		return FormatSysML, nil
	case ".ttl", ".turtle":
		return FormatTurtle, nil
	case ".json":
		return FormatAPIJSON, nil
	case ".fmu":
		return FormatFMU, nil
	case ".xmi", ".uml", ".mdzip":
		return FormatXMI, nil
	case "":
		return 0, &UnknownFormatError{Path: path, NoExtension: true}
	default:
		return 0, &UnknownFormatError{Path: path}
	}
}

// ModelSource is the notation of a model file whose name says it holds a graph: a .json
// (API JSON) or .ttl/.turtle (Turtle) file as ModelNotation reads it. Any other file is
// returned unchanged, with no language.
func ModelSource(name string, data []byte, warn func(string)) (text []byte, language string, err error) {
	from, err := FormatOfPath(name)
	if err != nil || (from != FormatAPIJSON && from != FormatTurtle) {
		return data, "", nil
	}
	return ModelNotation(name, data, from, warn)
}

// ModelNotation reads data, a model in a graph format (FormatAPIJSON or FormatTurtle), as
// the notation the parser takes, and names the grammar of that notation: "sysml" or "kerml".
func ModelNotation(name string, data []byte, from Format, warn func(string)) (text []byte, language string, err error) {
	return ModelNotationWithLibrary(name, data, from, warn, nil)
}

// ModelNotationWithLibrary reads a model graph over a library snapshot.
func ModelNotationWithLibrary(name string, data []byte, from Format, warn func(string), library *export.Library) (text []byte, language string, err error) {
	var graph *rdf.Graph
	switch from {
	case FormatAPIJSON:
		text, language, err = export.APIJSONToNotationWithLibrary(data, warn, library)
		var readErr *export.APIJSONReadError
		if errors.As(err, &readErr) {
			err = &SyntaxError{Name: name, Messages: []string{readErr.Error()}}
		}
		return text, language, err
	case FormatTurtle:
		graph, err = ReadTurtle(name, data)
	default:
		err = fmt.Errorf("%s is %s, which is not a graph format: expected api-json or ttl", name, from)
	}
	if err != nil {
		return nil, "", err
	}
	return export.ToNotationWithLibrary(graph, warn, library)
}

// SyntaxError reports that the input could not be read as its format. It lists
// every syntax error rather than only the first, so one conversion attempt
// shows everything that needs fixing.
type SyntaxError = parser.SyntaxError

// Options carries the conversion settings a caller may change from their
// defaults.
type Options struct {
	Library *export.Library
	// ID is the form derived element ids are written in; the zero value is
	// qualified-name-derived ids.
	ID   export.IDForm
	Warn func(string)
	// Compact, when set, writes the API's JSON element form as the compact
	// document (export.WriteAPIJSONCompact) rather than the standard array.
	Compact *export.CompactAPIJSONOptions
	// IncludeLibraryStubs restores ownerless standard-library stubs for legacy readers.
	IncludeLibraryStubs bool
	// LibraryReferences receives the API JSON output's standard-library name table.
	LibraryReferences func([]export.APIJSONLibraryReference)
	// InheritedMembers has the API JSON output repeat each Namespace's and Type's inherited
	// members (export.APIJSONOptions.InheritedMembers); off, it holds the owned structure.
	InheritedMembers bool
	// Projection writes only the api-json elements the caller names; nil writes the whole model.
	Projection *export.APIJSONProjection
	// ProjectionGraph is the full model the projection selects against when the
	// written graph is document-filtered.
	ProjectionGraph *rdf.Graph
	// Interchange has the API JSON output hold each element as the normative SysML.json
	// describes it (export.APIJSONOptions.Interchange).
	Interchange bool
	// IncludeImplied writes each implied relationship as an element stating isImplied (KerML 8.3.2.1);
	// output in the notation, which has no form for one, leaves them out (ImpliedOmittedNotice).
	IncludeImplied bool
	// InclusionRecord receives the provenance record of a Turtle or API JSON output written with
	// IncludeImplied, after the output: a PROV-O document bound to it by digest (export.InclusionRecord).
	InclusionRecord func(record []byte) error
	// Tool and ToolVersion identify the program converting, for the inclusion record.
	Tool, ToolVersion string
	// Inclusion checks a Turtle or API JSON input that includes implied relationships against its
	// inclusion record; nil reads the input as it is.
	Inclusion *InclusionInput
	// KeepLineBreaks keeps the input's line breaks on notation → notation (a
	// save or echo); otherwise each statement of a body gets its own line.
	KeepLineBreaks bool
	// Layout is the indentation, line ending and final newline notation →
	// notation writes; the zero value is the formatter's defaults. Its
	// BreakStatements is KeepLineBreaks' to set, and KeptLines is unused. The
	// spacing between tokens is canonical and has no option.
	Layout format.Options
	// Profile is the convention Turtle output states metamodel properties in; the zero value is Flexo's.
	Profile RDFProfile
	// Grammar is the grammar notation input is read in when its name's extension does not say,
	// as for a model parsed from a graph (export.ElementIDReader reads its ids the same way).
	Grammar source.Kind
}

// notationFile is notation input as a source file: in the grammar its name gives it, or the
// one the options name when the name gives none.
func (opts Options) notationFile(name string, data []byte) *source.SourceFile {
	if source.KindOf(name) == source.KindUnknown {
		return source.NewWithKind(name, data, opts.Grammar)
	}
	return source.New(name, data)
}

// Convert reads data in the from format and writes it in the to format. name is
// used in diagnostics and needs no relation to a file on disk.
//
// Converting between two formats requires the input to be syntactically valid:
// a model with syntax errors is rejected, because the tree the parser recovers
// from broken input does not hold the declarations it could not read, and a
// graph built from it would be quietly missing them.
func Convert(name string, data []byte, from, to Format) ([]byte, error) {
	return ConvertWith(name, data, from, to, Options{})
}

// Input is one named document of a model converted as a whole.
type Input struct {
	Name string
	Data []byte
}

// ConvertModel converts the notation of several documents, one model, to one
// graph written in to (Turtle or the API's JSON element form): a reference
// from one document to an element another declares links it, as within one
// document. A document that does not parse fails the conversion.
func ConvertModel(inputs []Input, to Format, opts Options) ([]byte, error) {
	var out output
	if err := ConvertModelTo(&out, inputs, to, opts); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// output collects a conversion written in pieces. Unlike a bytes.Buffer it never
// copies what it holds to grow, and Bytes is exactly as long as what was written.
type output struct {
	pieces [][]byte
	size   int
}

const (
	outputFirstPiece = 4 << 10
	outputPiece      = 1 << 20
)

func (o *output) Write(data []byte) (int, error) {
	o.size += len(data)
	for rest := data; len(rest) > 0; {
		last := len(o.pieces) - 1
		if last < 0 || len(o.pieces[last]) == cap(o.pieces[last]) {
			// A piece is as large as all before it, up to outputPiece, so a short output stays small.
			o.pieces = append(o.pieces, make([]byte, 0, max(len(rest), min(outputPiece, max(outputFirstPiece, o.size)))))
			last++
		}
		fits := min(len(rest), cap(o.pieces[last])-len(o.pieces[last]))
		o.pieces[last] = append(o.pieces[last], rest[:fits]...)
		rest = rest[fits:]
	}
	return len(data), nil
}

// Bytes returns what was written and lets go of the pieces; the output is empty afterwards.
func (o *output) Bytes() []byte {
	if o.size == 0 {
		return nil
	}
	if len(o.pieces) == 1 && len(o.pieces[0]) == cap(o.pieces[0]) {
		whole := o.pieces[0]
		*o = output{}
		return whole
	}
	whole := make([]byte, 0, o.size)
	for i, piece := range o.pieces {
		whole = append(whole, piece...)
		o.pieces[i] = nil
	}
	*o = output{}
	return whole
}

// RDFProfile is the convention a Turtle output states metamodel properties in.
type RDFProfile int

const (
	// ProfileFlexo states each property under its unqualified name (sysml:declaredName), as Flexo's
	// SysML v2 graphs do. It is the default and the only profile read.
	ProfileFlexo RDFProfile = iota
	// ProfileOntology states each property under the IRI of the metaclass declaring it
	// (sysml:Element_declaredName), as the SysML v2 OWL ontology names it. It is written, never read.
	ProfileOntology
)

// ParseRDFProfile is the profile of a name: flexo or ontology.
func ParseRDFProfile(name string) (RDFProfile, error) {
	switch name {
	case "flexo":
		return ProfileFlexo, nil
	case "ontology":
		return ProfileOntology, nil
	}
	return ProfileFlexo, fmt.Errorf("unknown RDF profile %q: expected flexo or ontology", name)
}

func (p RDFProfile) String() string {
	if p == ProfileOntology {
		return "ontology"
	}
	return "flexo"
}

// ErrOntologyProfileIncludesImplied refuses the ontology profile with implied relationships included:
// their provenance record is bound to the output as it reads back, and the profile is not read.
var ErrOntologyProfileIncludesImplied = errors.New("the ontology profile does not combine with included implied relationships: " +
	"their record is checked against the output as it reads back, and a graph in the ontology profile is not read")

// ErrOntologyProfileInput refuses a graph in the ontology profile as input.
var ErrOntologyProfileInput = errors.New("the graph states properties under metaclass-qualified IRIs (sysml:Element_declaredName), " +
	"the ontology profile, which is written and not read; convert from the model or from its Turtle in the default profile")

// ReadTurtle parses a model graph from Turtle, refusing one in the ontology profile.
func ReadTurtle(name string, data []byte) (*rdf.Graph, error) {
	graph, err := rdf.ParseTurtle(data)
	if err != nil {
		return nil, &SyntaxError{Name: name, Messages: []string{err.Error()}}
	}
	if ontology.IsProfiled(graph) {
		return nil, fmt.Errorf("%s: %w", name, ErrOntologyProfileInput)
	}
	return graph, nil
}

// ErrInterchangeIncludesImplied refuses the interchange form with implied relationships included:
// it carries no marker, so the document would read back as an external writer's, not as written.
var ErrInterchangeIncludesImplied = errors.New("-interchange does not combine with -include-implied: the interchange form leaves out " +
	"the marker that tells included implied relationships from authored ones, so the document would not read back as the model as written")

// ConvertModelTo is ConvertModel writing to out; the API's JSON element array is
// written an element at a time rather than built whole.
func ConvertModelTo(out io.Writer, inputs []Input, to Format, opts Options) error {
	if to != FormatTurtle && to != FormatAPIJSON {
		return fmt.Errorf("a model of several documents converts to %s or %s, not %s", FormatTurtle, FormatAPIJSON, to)
	}
	if opts.IncludeImplied && opts.Interchange {
		return ErrInterchangeIncludesImplied
	}
	return opts.modelTo(out, inputs, to, to == FormatTurtle || opts.WritesLibraryStubs())
}

// modelTo writes the model of inputs: whole, or for the API's JSON form the elements alone.
func (opts Options) modelTo(out io.Writer, inputs []Input, to Format, whole bool) error {
	documents, err := modelDocuments(inputs)
	if err != nil {
		return err
	}
	var graph *rdf.Graph
	var records []export.ImpliedRecord
	switch {
	case whole && opts.IncludeImplied:
		graph, records, err = export.ModelToRDFIncludingImplied(documents, opts.ID)
	case whole:
		graph, err = export.ModelToRDFWith(documents, opts.ID)
	case opts.IncludeImplied:
		graph, records, err = export.ModelElementGraphIncludingImplied(documents, opts.ID)
	default:
		graph, err = export.ModelElementGraphWith(documents, opts.ID)
	}
	if err != nil {
		return err
	}
	return opts.writeIncluding(out, graph, to, records, inputs)
}

// writeIncluding writes graph as FromGraphTo does and, for an output including implied relationships
// whose record is asked for, hands the record of what records attribute to opts.InclusionRecord.
func (opts Options) writeIncluding(out io.Writer, graph *rdf.Graph, to Format, records []export.ImpliedRecord, inputs []Input) error {
	if !opts.IncludeImplied || opts.InclusionRecord == nil {
		return FromGraphTo(out, graph, to, opts)
	}
	// The record's digests are of the output as it reads back, so the output is whole before it is written.
	var exported bytes.Buffer
	if err := FromGraphTo(&exported, graph, to, opts); err != nil {
		return err
	}
	run := export.InclusionRun{Tool: opts.Tool, ToolVersion: opts.ToolVersion, Format: to.String()}
	for _, input := range inputs {
		run.Sources = append(run.Sources, export.InclusionSource{Name: filepath.ToSlash(input.Name), Digest: export.SourceDigest(input.Data)})
	}
	record, err := export.NewInclusionRecord(exported.Bytes(), records, run)
	if err != nil {
		return err
	}
	if _, err := out.Write(exported.Bytes()); err != nil {
		return err
	}
	return opts.InclusionRecord(record.Turtle())
}

// WholeModelTo writes the graph ModelGraph returns, every element of the model in either form,
// and reports the record of the implied relationships it includes as ConvertModelTo does.
func WholeModelTo(out io.Writer, inputs []Input, to Format, opts Options) error {
	return opts.modelTo(out, inputs, to, true)
}

// ModelGraph parses several documents as one model and returns its RDF graph,
// the one ConvertModel writes out as Turtle; ids are spelled as opts.ID says.
func ModelGraph(inputs []Input, opts Options) (*rdf.Graph, error) {
	documents, err := modelDocuments(inputs)
	if err != nil {
		return nil, err
	}
	if opts.IncludeImplied {
		graph, _, err := export.ModelToRDFIncludingImplied(documents, opts.ID)
		return graph, err
	}
	return export.ModelToRDFWith(documents, opts.ID)
}

func modelDocuments(inputs []Input) ([]export.ModelDocument, error) {
	documents := make([]export.ModelDocument, 0, len(inputs))
	for _, input := range inputs {
		file := source.New(input.Name, input.Data)
		p := parser.New(file)
		root := p.ParseFile()
		if err := syntaxError(input.Name, file, p); err != nil {
			return nil, err
		}
		documents = append(documents, export.ModelDocument{File: file, Root: root})
	}
	return documents, nil
}

// WritesLibraryStubs reports an api-json conversion that writes the library stubs as
// elements, so its graph has to state every one before the writer orders them.
func (opts Options) WritesLibraryStubs() bool {
	return opts.IncludeLibraryStubs || (opts.Compact != nil && opts.Compact.IncludeLibraryStubs)
}

// ConvertWith is Convert under non-default options.
func ConvertWith(name string, data []byte, from, to Format, opts Options) ([]byte, error) {
	out, _, err := convert(name, data, from, to, false, opts)
	return out, err
}

// ConvertTolerant is Convert with one difference: notation converted back to
// notation is written even when the parser could not read all of it, and its
// syntax errors are returned as a warning instead of an error. That direction
// re-indents the input rather than building anything from the parse tree, so the
// output is exactly as valid as the input and refusing it would only strand
// work that exists nowhere else — which is why the REPL's `%save` uses it for a
// session buffer. Every other direction builds a graph from the tree, where
// declarations the parser could not read would be silently missing, so a broken
// model is still rejected.
func ConvertTolerant(name string, data []byte, from, to Format) ([]byte, *SyntaxError, error) {
	return ConvertTolerantWith(name, data, from, to, Options{})
}

// ConvertTolerantWith is ConvertTolerant under non-default options.
func ConvertTolerantWith(name string, data []byte, from, to Format, opts Options) ([]byte, *SyntaxError, error) {
	return convert(name, data, from, to, true, opts)
}

// ErrNoNotation reports an element no notation can be written for: one the
// document holds no source of, as a symbol read from an index cache is.
var ErrNoNotation = errors.New("no notation to write")

// SysMLElement writes the notation of one element of a document: the source at
// span, through the same writer a whole-document notation save goes through, so
// what one surface writes cannot drift from what another writes. Syntax errors
// are tolerated and returned as a warning, as ConvertTolerant does, since the
// span comes from a buffer that is written back as typed.
//
// Trailing comments are dropped: a declaration's span ends where the next token
// begins, so it runs over the notes written for whatever follows it.
func SysMLElement(file *source.SourceFile, span source.Span) ([]byte, *SyntaxError, error) {
	if file == nil || span.Len <= 0 || span.Offset < 0 || span.End() > file.Len() {
		return nil, nil, ErrNoNotation
	}
	text := trimTrailingTrivia(file.Text(span))
	if text == "" {
		return nil, nil, ErrNoNotation
	}
	return convert(file.Name(), []byte(text), FormatSysML, FormatSysML, true, Options{KeepLineBreaks: true})
}

// trimTrailingTrivia cuts source at its last token that is neither whitespace
// nor a comment or note, and drops the whitespace before its first one.
func trimTrailingTrivia(text string) string {
	lx := lexer.New(source.New("element", []byte(text)))
	end := 0
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.IsTrivia() || tok.Kind == lexer.RegularComment {
			continue
		}
		end = tok.Span.End()
	}
	return strings.TrimSpace(text[:end])
}

// ConvertTo is ConvertWith writing to out; the API's JSON element array is written
// an element at a time rather than built whole.
func ConvertTo(out io.Writer, name string, data []byte, from, to Format, opts Options) error {
	_, err := convertTo(out, name, data, from, to, false, opts)
	return err
}

// ConvertTolerantTo is ConvertTolerantWith writing to out.
func ConvertTolerantTo(out io.Writer, name string, data []byte, from, to Format, opts Options) (*SyntaxError, error) {
	return convertTo(out, name, data, from, to, true, opts)
}

func convert(name string, data []byte, from, to Format, tolerateSyntaxErrors bool, opts Options) ([]byte, *SyntaxError, error) {
	var out output
	syntax, err := convertTo(&out, name, data, from, to, tolerateSyntaxErrors, opts)
	if err != nil {
		return nil, nil, err
	}
	return out.Bytes(), syntax, nil
}

func convertTo(out io.Writer, name string, data []byte, from, to Format, tolerateSyntaxErrors bool, opts Options) (*SyntaxError, error) {
	written := func(data []byte, err error) (*SyntaxError, error) {
		if err == nil {
			_, err = out.Write(data)
		}
		return nil, err
	}
	switch {
	case !to.Writable():
		return nil, &NotWritableError{Format: to}

	case from == FormatXMI:
		return written(migrateTo(name, data, to))

	case from == FormatSysML && to == FormatSysML:
		// Notation to notation: keep every lexeme, fix the indentation and,
		// unless the caller keeps the input's line breaks, lay the statements out.
		syntax := checkSyntax(opts.notationFile(name, data))
		if syntax != nil && !tolerateSyntaxErrors {
			return nil, syntax
		}
		layout := opts.Layout
		layout.BreakStatements, layout.KeptLines = !opts.KeepLineBreaks, nil
		if _, err := written(format.Source(name, data, layout)); err != nil {
			return nil, err
		}
		return syntax, nil

	case from == FormatSysML && to == FormatTurtle:
		graph, records, err := sysmlToGraph(name, data, opts, true)
		if err != nil {
			return nil, err
		}
		return nil, opts.writeIncluding(out, graph, to, records, []Input{{Name: name, Data: data}})

	case from == FormatSysML && to == FormatAPIJSON:
		if opts.IncludeImplied && opts.Interchange {
			return nil, ErrInterchangeIncludesImplied
		}
		graph, records, err := sysmlToGraph(name, data, opts, opts.WritesLibraryStubs())
		if err != nil {
			return nil, err
		}
		return nil, opts.writeIncluding(out, graph, to, records, []Input{{Name: name, Data: data}})

	case from == FormatAPIJSON:
		if to == FormatSysML {
			if opts.Inclusion != nil {
				// A document that does not read is reported by the conversion below.
				if graph, err := export.ReadAPIJSONWithLibrary(data, opts.Library); err == nil {
					if err := opts.checkInclusion(name, data, graph, from); err != nil {
						return nil, err
					}
				}
			}
			notation, err := export.APIJSONToSysMLWithLibrary(data, opts.Warn, opts.Library)
			var readErr *export.APIJSONReadError
			if errors.As(err, &readErr) {
				return nil, &SyntaxError{Name: name, Messages: []string{readErr.Error()}}
			}
			return written(notation, err)
		}
		// The input is the API element form; api-json to api-json normalizes it
		// as Turtle to Turtle does.
		graph, err := readAPIJSON(name, data, opts.Library)
		if err != nil {
			return nil, err
		}
		if err := opts.checkInclusion(name, data, graph, from); err != nil {
			return nil, err
		}
		return nil, FromGraphTo(out, graph, to, opts)

	case from == FormatFMU:
		notation, err := fmuToNotation(name, data)
		if err != nil {
			return nil, err
		}
		syntax, err := convertTo(out, name+sysmlExt, notation, FormatSysML, to, tolerateSyntaxErrors, opts)
		if err != nil {
			return nil, fmt.Errorf("the imported notation could not be written: %w", err)
		}
		return syntax, nil

	default:
		// The input is a graph: Turtle parsed, or one read from a repository.
		graph, err := ReadTurtle(name, data)
		if err != nil {
			return nil, err
		}
		if err := opts.checkInclusion(name, data, graph, from); err != nil {
			return nil, err
		}
		return nil, FromGraphTo(out, graph, to, opts)
	}
}

// FromGraph writes a graph in the to format, so a graph that did not come
// from a Turtle file — a repository branch read as RDF — converts alike.
func FromGraph(graph *rdf.Graph, to Format) ([]byte, error) {
	return FromGraphWith(graph, to, Options{})
}

// FromGraphWith writes a graph in the to format with conversion options.
func FromGraphWith(graph *rdf.Graph, to Format, opts Options) ([]byte, error) {
	var out output
	if err := FromGraphTo(&out, graph, to, opts); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// FromGraphTo is FromGraphWith writing to out.
func FromGraphTo(out io.Writer, graph *rdf.Graph, to Format, opts Options) error {
	if to == FormatAPIJSON && opts.Interchange && export.IncludesImplied(graph) {
		return ErrInterchangeIncludesImplied
	}
	var data []byte
	var err error
	switch {
	case to == FormatSysML:
		data, err = export.ToSysMLWithLibrary(graph, opts.Warn, opts.Library)
	case to == FormatTurtle && opts.Profile == ProfileOntology:
		if export.IncludesImplied(graph) {
			return ErrOntologyProfileIncludesImplied
		}
		profiled, _ := ontology.Profile(graph)
		data = rdf.WriteTurtle(profiled)
	case to == FormatTurtle:
		data = rdf.WriteTurtle(graph)
	case to == FormatAPIJSON && opts.Compact != nil:
		compact := *opts.Compact
		compact.Library = opts.Library
		compact.IncludeLibraryStubs = compact.IncludeLibraryStubs || opts.IncludeLibraryStubs
		compact.InheritedMembers = compact.InheritedMembers || opts.InheritedMembers
		compact.Projection = opts.Projection
		compact.ProjectionGraph = opts.ProjectionGraph
		if opts.LibraryReferences != nil {
			inner := compact.LibraryReferences
			compact.LibraryReferences = func(refs []export.APIJSONLibraryReference) {
				if inner != nil {
					inner(refs)
				}
				opts.LibraryReferences(refs)
			}
		}
		data, err = export.WriteAPIJSONCompact(graph, compact)
	case to == FormatAPIJSON:
		return export.WriteAPIJSONTo(out, graph, export.APIJSONOptions{
			Library:             opts.Library,
			IncludeLibraryStubs: opts.IncludeLibraryStubs, LibraryReferences: opts.LibraryReferences,
			InheritedMembers: opts.InheritedMembers, Interchange: opts.Interchange,
			Projection: opts.Projection, ProjectionGraph: opts.ProjectionGraph,
		})
	default:
		return &NotWritableError{Format: to}
	}
	if err != nil {
		return err
	}
	_, err = out.Write(data)
	return err
}

// readAPIJSON parses the API element form, reporting a malformed document as a
// syntax error of the input the way a Turtle parse failure is.
func readAPIJSON(name string, data []byte, library *export.Library) (*rdf.Graph, error) {
	graph, err := export.ReadAPIJSONWithLibrary(data, library)
	if err != nil {
		return nil, &SyntaxError{Name: name, Messages: []string{err.Error()}}
	}
	return graph, nil
}

// SysMLToRDF parses SysML notation and converts it to a graph.
func SysMLToRDF(name string, data []byte) (*rdf.Graph, error) {
	return sysmlToRDFWith(name, data, export.IDQualifiedName)
}

// sysmlToRDFWith is SysMLToRDF under a non-default id form.
func sysmlToRDFWith(name string, data []byte, form export.IDForm) (*rdf.Graph, error) {
	graph, _, err := sysmlToGraph(name, data, Options{ID: form}, true)
	return graph, err
}

// sysmlToGraph parses notation and returns its graph, whole or the one only the element form is written
// from, with what requires each implied relationship opts includes.
func sysmlToGraph(name string, data []byte, opts Options, whole bool) (*rdf.Graph, []export.ImpliedRecord, error) {
	file := opts.notationFile(name, data)
	p := parser.New(file)
	root := p.ParseFile()
	if err := syntaxError(name, file, p); err != nil {
		return nil, nil, err
	}
	if opts.Library != nil {
		return export.DocumentGraph(file, root, opts.ID, whole, opts.IncludeImplied, opts.Library)
	}
	var graph *rdf.Graph
	var records []export.ImpliedRecord
	var err error
	switch {
	case whole && opts.IncludeImplied:
		graph, records, err = export.ToRDFIncludingImplied(file, root, opts.ID)
	case whole:
		graph, err = export.ToRDFWith(file, root, opts.ID)
	case opts.IncludeImplied:
		graph, records, err = export.ElementGraphIncludingImplied(file, root, opts.ID)
	default:
		graph, err = export.ElementGraphWith(file, root, opts.ID)
	}
	return graph, records, err
}

// checkSyntax reports the notation's syntax errors, if any.
func checkSyntax(file *source.SourceFile) *SyntaxError {
	p := parser.New(file)
	p.ParseFile()
	return syntaxError(file.Name(), file, p)
}

// syntaxError turns a parse's diagnostics into a SyntaxError, or nil when the
// input parsed clean.
func syntaxError(name string, file *source.SourceFile, p *parser.Parser) *SyntaxError {
	return SyntaxErrorOf(name, file, p.Diagnostics)
}

// SyntaxErrorOf reports a document's parser diagnostics as a SyntaxError, or
// nil when there are none: a graph built from a tree the parser could not read
// whole would silently miss what it skipped.
func SyntaxErrorOf(name string, file *source.SourceFile, diags []parser.Diagnostic) *SyntaxError {
	return parser.SyntaxErrorOf(name, file, diags)
}
