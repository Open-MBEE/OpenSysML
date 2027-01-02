package opensysml

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	sysmlgrpc "github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// Capability names a client can require of a ServerInfo, re-stated from the
// service so negotiating on them needs no other import. Capabilities are only
// ever added, never renamed or removed with their behaviour intact.
const (
	CapabilityTypeFacts                      = sysmlgrpc.CapabilityTypeFacts
	CapabilityConvert                        = sysmlgrpc.CapabilityConvert
	CapabilityMigrate                        = sysmlgrpc.CapabilityMigrate
	CapabilityMigrateProjectID               = sysmlgrpc.CapabilityMigrateProjectID
	CapabilityVerification                   = sysmlgrpc.CapabilityVerification
	CapabilityVerificationQuestions          = sysmlgrpc.CapabilityVerificationQuestions
	CapabilityVerdictNotes                   = sysmlgrpc.CapabilityVerdictNotes
	CapabilityVerificationArguments          = sysmlgrpc.CapabilityVerificationArguments
	CapabilityQuery                          = sysmlgrpc.CapabilityQuery
	CapabilityOSLCQuery                      = sysmlgrpc.CapabilityOSLCQuery
	CapabilityQueryOrderBy                   = sysmlgrpc.CapabilityQueryOrderBy
	CapabilityDocumentQuery                  = sysmlgrpc.CapabilityDocumentQuery
	CapabilityInlineDocumentQuery            = sysmlgrpc.CapabilityInlineDocumentQuery
	CapabilityQueryResultView                = sysmlgrpc.CapabilityQueryResultView
	CapabilityRenderDocument                 = sysmlgrpc.CapabilityRenderDocument
	CapabilityRenderView                     = sysmlgrpc.CapabilityRenderView
	CapabilityRenderViewForm                 = sysmlgrpc.CapabilityRenderViewForm
	CapabilityRenderNodeShape                = sysmlgrpc.CapabilityRenderNodeShape
	CapabilityRenderViewRoles                = sysmlgrpc.CapabilityRenderViewRoles
	CapabilityExportGraphs                   = sysmlgrpc.CapabilityExportGraphs
	CapabilityInstancePaths                  = sysmlgrpc.CapabilityInstancePaths
	CapabilityInstanceFetch                  = sysmlgrpc.CapabilityInstanceFetch
	CapabilitySymbolMembers                  = sysmlgrpc.CapabilitySymbolMembers
	CapabilitySymbolNameResolution           = sysmlgrpc.CapabilitySymbolNameResolution
	CapabilitySymbolAnnotatingMetadata       = sysmlgrpc.CapabilitySymbolAnnotatingMetadata
	CapabilitySymbolLookupKind               = sysmlgrpc.CapabilitySymbolLookupKind
	CapabilitySymbolMemberDirection          = sysmlgrpc.CapabilitySymbolMemberDirection
	CapabilitySymbolWrittenFacts             = sysmlgrpc.CapabilitySymbolWrittenFacts
	CapabilitySymbolDerivedReads             = sysmlgrpc.CapabilitySymbolDerivedReads
	CapabilityImportData                     = sysmlgrpc.CapabilityImportData
	CapabilityImportDiagram                  = sysmlgrpc.CapabilityImportDiagram
	CapabilityImportDiagramStructure         = sysmlgrpc.CapabilityImportDiagramStructure
	CapabilityCompareResults                 = sysmlgrpc.CapabilityCompareResults
	CapabilityCheck                          = sysmlgrpc.CapabilityCheck
	CapabilityEnumValues                     = sysmlgrpc.CapabilityEnumValues
	CapabilityEvaluateSubject                = sysmlgrpc.CapabilityEvaluateSubject
	CapabilitySymbolAttributes               = sysmlgrpc.CapabilitySymbolAttributes
	CapabilityUnsetValue                     = sysmlgrpc.CapabilityUnsetValue
	CapabilityFeatureValues                  = sysmlgrpc.CapabilityFeatureValues
	CapabilityApplyEdits                     = sysmlgrpc.CapabilityApplyEdits
	CapabilityAuthoring                      = sysmlgrpc.CapabilityAuthoring
	CapabilityConnectionAuthoring            = sysmlgrpc.CapabilityConnectionAuthoring
	CapabilitySatisfyAuthoring               = sysmlgrpc.CapabilitySatisfyAuthoring
	CapabilityRequirementConstraintAuthoring = sysmlgrpc.CapabilityRequirementConstraintAuthoring
	CapabilityMemberModifiers                = sysmlgrpc.CapabilityMemberModifiers
	CapabilityTransitionAuthoring            = sysmlgrpc.CapabilityTransitionAuthoring
	CapabilityVerificationObjectiveAuthoring = sysmlgrpc.CapabilityVerificationObjectiveAuthoring
	CapabilityMetadataAuthoring              = sysmlgrpc.CapabilityMetadataAuthoring
	CapabilityMetadataPrefixAuthoring        = sysmlgrpc.CapabilityMetadataPrefixAuthoring
	CapabilitySequenceAuthoring              = sysmlgrpc.CapabilitySequenceAuthoring
	CapabilityActionBodyStatementAuthoring   = sysmlgrpc.CapabilityActionBodyStatementAuthoring
	CapabilityImplicitParameters             = sysmlgrpc.CapabilityImplicitParameters
	CapabilityConstraintBodyAuthoring        = sysmlgrpc.CapabilityConstraintBodyAuthoring
	CapabilityStateActionAuthoring           = sysmlgrpc.CapabilityStateActionAuthoring
	CapabilityImportAuthoring                = sysmlgrpc.CapabilityImportAuthoring
	CapabilityDocumentationAuthoring         = sysmlgrpc.CapabilityDocumentationAuthoring
	CapabilityCommentAuthoring               = sysmlgrpc.CapabilityCommentAuthoring
	CapabilityEditDocuments                  = sysmlgrpc.CapabilityEditDocuments
	CapabilityInlineLanguage                 = sysmlgrpc.CapabilityInlineLanguage
	CapabilityParseGraphFormats              = sysmlgrpc.CapabilityParseGraphFormats
	CapabilityStrictConformance              = sysmlgrpc.CapabilityStrictConformance
	CapabilityParseSources                   = sysmlgrpc.CapabilityParseSources
	CapabilityComplexValues                  = sysmlgrpc.CapabilityComplexValues
	CapabilityStructuredValues               = sysmlgrpc.CapabilityStructuredValues
	CapabilityMeasurementRefs                = sysmlgrpc.CapabilityMeasurementRefs
	CapabilityFunctionValues                 = sysmlgrpc.CapabilityFunctionValues
	CapabilitySetValues                      = sysmlgrpc.CapabilitySetValues
	CapabilityTensorValues                   = sysmlgrpc.CapabilityTensorValues
	CapabilityMetaobjectValues               = sysmlgrpc.CapabilityMetaobjectValues
	CapabilityDiagnosticCodes                = sysmlgrpc.CapabilityDiagnosticCodes
	CapabilitySchedule                       = sysmlgrpc.CapabilitySchedule
	CapabilityScheduleExplore                = sysmlgrpc.CapabilityScheduleExplore
	CapabilityVerificationVerdicts           = sysmlgrpc.CapabilityVerificationVerdicts
	CapabilityCaseEvaluations                = sysmlgrpc.CapabilityCaseEvaluations
	CapabilityFinalTime                      = sysmlgrpc.CapabilityFinalTime
	CapabilityPerformer                      = sysmlgrpc.CapabilityPerformer
	CapabilityRuns                           = sysmlgrpc.CapabilityRuns
	CapabilitySelfCheck                      = sysmlgrpc.CapabilitySelfCheck
	CapabilityRecordRun                      = sysmlgrpc.CapabilityRecordRun
	CapabilityStateTrace                     = sysmlgrpc.CapabilityStateTrace
	CapabilityActionTrace                    = sysmlgrpc.CapabilityActionTrace
	CapabilityElementProperties              = sysmlgrpc.CapabilityElementProperties
	CapabilityElementPropertiesImplied       = sysmlgrpc.CapabilityElementPropertiesImplied
	CapabilityElementOperations              = sysmlgrpc.CapabilityElementOperations
	CapabilityUnitSystem                     = sysmlgrpc.CapabilityUnitSystem
	CapabilityGraphCutoffWarnings            = sysmlgrpc.CapabilityGraphCutoffWarnings
	CapabilityEngines                        = sysmlgrpc.CapabilityEngines
	CapabilityUndeterminedValue              = sysmlgrpc.CapabilityUndeterminedValue
	CapabilityCoordinateFrameValues          = sysmlgrpc.CapabilityCoordinateFrameValues
	CapabilityBigIntValues                   = sysmlgrpc.CapabilityBigIntValues
	CapabilityRationalValues                 = sysmlgrpc.CapabilityRationalValues
	CapabilityConvertDocuments               = sysmlgrpc.CapabilityConvertDocuments
	CapabilityConvertCompact                 = sysmlgrpc.CapabilityConvertCompact
	CapabilityUserLibrary                    = sysmlgrpc.CapabilityUserLibrary
	CapabilityConvertCheckDiagnostics        = sysmlgrpc.CapabilityConvertCheckDiagnostics
	CapabilityConvertLibraryReferences       = sysmlgrpc.CapabilityConvertLibraryReferences
	CapabilityConvertLibraryStubs            = sysmlgrpc.CapabilityConvertLibraryStubs
	CapabilityConvertInheritedMembers        = sysmlgrpc.CapabilityConvertInheritedMembers
	CapabilityConvertProjection              = sysmlgrpc.CapabilityConvertProjection
	CapabilityParseSourcesAffected           = sysmlgrpc.CapabilityParseSourcesAffected
	CapabilityParseSourcesKeep               = sysmlgrpc.CapabilityParseSourcesKeep
	CapabilityRenderDocumentFileName         = sysmlgrpc.CapabilityRenderDocumentFileName
	CapabilityRenderDocumentHTML             = sysmlgrpc.CapabilityRenderDocumentHTML
	CapabilityRenderDocumentAsciiDoc         = sysmlgrpc.CapabilityRenderDocumentAsciiDoc
	CapabilityEnginesExternal                = sysmlgrpc.CapabilityEnginesExternal
	CapabilityInfinityValue                  = sysmlgrpc.CapabilityInfinityValue
	CapabilityOrderDependence                = sysmlgrpc.CapabilityOrderDependence
)

// ServerInfo describes the implementation answering a Client's calls.
type ServerInfo struct {
	// Version is the build version, informational only: feature decisions
	// belong on Capabilities.
	Version string
	// Capabilities are the named capabilities this implementation supports.
	Capabilities []string
}

// Has reports whether the implementation names the capability. Negotiate on
// capabilities, not on versions; preflight gives a clearer error than waiting
// for a capability-gated request to be refused.
func (si *ServerInfo) Has(capability string) bool {
	return si != nil && slices.Contains(si.Capabilities, capability)
}

// Model is a parsed model, the handle the other calls take. It is data the
// caller owns: mutating it changes nothing in the engine or the service.
type Model struct {
	// Hash is the content-addressed cache key the service assigned the parse.
	Hash string
	// Root is the root namespace of the model's first document.
	Root *Symbol
	// Roots is the root namespace of each document, in the order the parse named
	// them; one entry for a model parsed from a single file or source.
	Roots []*Symbol
	// Diagnostics from parsing and semantic analysis. A syntax error is a
	// diagnostic here, not a failed call.
	Diagnostics []Diagnostic
	// Affected names the documents whose results may differ from the base
	// model's, when ParseDocuments was given WithBaseModel; nil otherwise.
	Affected []string
}

// Errors are the model's diagnostics of severity "error", the ones that make a
// model unusable rather than merely questionable.
func (m *Model) Errors() []Diagnostic {
	if m == nil {
		return nil
	}
	var errs []Diagnostic
	for _, diagnostic := range m.Diagnostics {
		if diagnostic.Severity == SeverityError {
			errs = append(errs, diagnostic)
		}
	}
	return errs
}

// OK reports a model that parsed and analyzed without an error diagnostic.
// Warnings do not make it false; no model at all does.
func (m *Model) OK() bool {
	return m != nil && len(m.Errors()) == 0
}

// Symbol is one element of a parsed model.
type Symbol struct {
	// ID is the fully qualified name, the identifier the other calls take.
	ID   string
	Name string
	// Kind is the declaration keyword kind ("partDef", "attributeUsage", …):
	// the written syntax, not the metaclass ElementProperties reports.
	Kind string
	// Metadata summarises what is written: "type" and "specializes" are the
	// first written edge of each (Specializations has them all), "direction"
	// the direction written on the feature (the derived Feature::direction is
	// ElementProperties' "direction"), plus "multiplicity", "abstract", ….
	Metadata map[string]string
	// ChildIDs are the ids of the element's owned members, each one LookupSymbol takes: a qualified
	// name, a positional id, or the element id of an unnamed end or of a part a transition owns.
	ChildIDs []string
	// Attributes of the element, absent without the symbol_attributes
	// capability.
	Attributes []Attribute
	// Type facts, nil when the element is not a def/usage or the type_facts
	// capability is absent. Declared is the written typing, Types the derived
	// Feature::type (ElementProperties' "type").
	Type *TypeInfo
	// Multiplicity as declared, nil when none is declared.
	Multiplicity *Multiplicity
	// Specializations are every generalization edge written, in declaration
	// order: what ElementProperties' "ownedSpecialization" reflects, without
	// the implied ones the metamodel adds.
	Specializations []Specialization
	// WithheldLibraryAttributes counts attributes inherited from
	// standard-library content, which Attributes leaves out.
	WithheldLibraryAttributes int
	// Members are every member of the element, own then inherited, absent
	// without the symbol_members capability. ChildIDs stays the owned ones.
	Members []SymbolMember
	// WithheldLibraryMembers counts members inherited from standard-library
	// content, which Members leaves out.
	WithheldLibraryMembers int
	// AnnotatingMetadataIDs name the metadata usages annotating the element: its
	// own prefix and body ones, then those naming it with `about` elsewhere.
	AnnotatingMetadataIDs []string
	// ShortName, OwnerID and Metaclass are the element's short name, the id of its owner (empty for a
	// document's top-level element) and its metaclass. These and the fields down to Annotating are what
	// the declaration writes, absent without the symbol_written_facts capability.
	ShortName string
	OwnerID   string
	Metaclass string
	// IsIndividual, IsComposite, IsReference and IsEnd are nil for an element whose metaclass has no such feature.
	IsIndividual *bool
	IsComposite  *bool
	IsReference  *bool
	IsEnd        *bool
	// Value is the value the feature's declaration writes, nil when it writes none.
	Value *DeclaredValue
	// Documentation, Comments and TextualRepresentations are the annotating elements the element owns
	// about itself, in declaration order.
	Documentation          []Annotation
	Comments               []Annotation
	TextualRepresentations []Annotation
	// AnnotatedElementIDs is what a comment, documentation, textual representation or metadata usage
	// annotates; Annotating tells an annotating element that annotates nothing from any other element.
	AnnotatedElementIDs []string
	Annotating          bool
	// Properties are the metamodel properties WithProperties asked for, in that order.
	Properties []ElementProperty
	// ExcludedDocuments are the model's documents Properties leave out, each with why.
	ExcludedDocuments []ExcludedDocument
	// AllSupertypes is every direct and indirect supertype, asked for with WithAllSupertypes.
	AllSupertypes []TypeRef
}

// Property returns the derived property with the given name, nil when WithProperties did not ask for it.
func (s *Symbol) Property(name string) *ElementProperty {
	if s == nil {
		return nil
	}
	for i := range s.Properties {
		if s.Properties[i].Name == name {
			return &s.Properties[i]
		}
	}
	return nil
}

// DeclaredValue is the value part of a feature's declaration (KerML FeatureValue).
type DeclaredValue struct {
	// IsDefault is set for a value written with `default`; unset, the value is bound.
	IsDefault bool
	// IsInitial is set for a value written with `:=`.
	IsInitial bool
	// ExpressionID is the value expression's element id, which LookupSymbol reads with ByElementID.
	ExpressionID string
}

// Annotation is one comment, documentation or textual representation an element owns.
type Annotation struct {
	ID   string
	Body string
	// Locale is the comment's or documentation's locale, Language the textual representation's.
	Locale   string
	Language string
}

// SymbolMember is one member of a symbol, own or inherited.
type SymbolMember struct {
	// ID is the member's fully qualified name.
	ID   string
	Name string
	Kind string
	// Inherited is true when the symbol inherits the member rather than
	// declaring it.
	Inherited bool
	// InheritedFrom is the fully qualified name of the type declaring an
	// inherited member; empty for an own member.
	InheritedFrom string
	// Library is true when the member is declared in standard-library content.
	Library bool
}

// Attribute is one attribute of a symbol, with its declared value.
type Attribute struct {
	Name string
	Type string
	// Value is the declared value, nil when none is declared.
	Value Value
	Unit  string
}

// TypeInfo is the static type of a usage, or the classification of a
// definition, as far as the service derives it without running the model.
// Declared, ResolvedID and ResolvedKind are the typing as written (": T");
// Types is the derived KerML Feature::type, which the typing of every feature
// the usage subsets, references or redefines contributes to.
type TypeInfo struct {
	// Declared is the type name as written; empty when none is declared.
	Declared string
	// ResolvedID is the element id of the resolved written type; empty when unresolved.
	ResolvedID string
	// ResolvedQualifiedName is the qualified name of the resolved written type, for display.
	ResolvedQualifiedName string
	// ResolvedKind is the symbol kind of the resolved written type ("partDef", …).
	ResolvedKind string
	// Primitive is the library scalar the type reduces to ("Boolean",
	// "Integer", "Real", …); empty when it is not a scalar value type.
	Primitive string
	// PrimitiveSource is the origin of Primitive: "declared", "value", or
	// empty.
	PrimitiveSource string
	// Quantity reports that values carry a measurement unit.
	Quantity bool
	// Unit as written when the default value names one ("m/s"), else empty.
	Unit string
	// Types are the derived types, most specific first with redundant
	// supertypes removed; empty for a definition or when none derives.
	Types []TypeRef
}

// TypeRef names one derived type of a feature.
type TypeRef struct {
	// ID is the FQN of the type.
	ID string
	// Kind is the symbol kind of the type ("partDef", "attributeDef", …).
	Kind string
}

// Multiplicity is a declared multiplicity range. A bound the service cannot
// evaluate statically is empty.
type Multiplicity struct {
	Lower string // "0", "1", … or "*"
	Upper string // "1", "*", …
}

// Specialization is one generalization edge an element declares.
type Specialization struct {
	// Kind of relationship: "specializes", "subsets", "redefines", "typing" or
	// "references" (reference subsetting, "::>" and "include").
	Kind string
	// Declared is the target as written ("Engine", "Demo::Engine").
	Declared string
	// TargetID is the element id of the resolved target; empty when unresolved.
	TargetID string
	// TargetQualifiedName is the qualified name of the resolved target, for display.
	TargetQualifiedName string
	// TargetKind is the symbol kind of the resolved target; empty when
	// unresolved.
	TargetKind string
}

// The severities a Diagnostic reports.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
	SeverityInfo    = "info"
)

// Diagnostic is one parse or semantic finding.
type Diagnostic struct {
	// Severity is SeverityError, SeverityWarning or SeverityInfo.
	Severity string
	Message  string
	// Code identifies what was found, stable across message wording ("syntax", a
	// validation code, "choice-point", "guard-unevaluable"); empty when none was assigned.
	Code string
	// Span locates the finding in its source, nil when it has no location.
	Span  *Span
	fixes *[]DiagnosticFix
}

// DiagnosticFix is a suggested set of source edits for a diagnostic.
type DiagnosticFix struct {
	Title     string
	Preferred bool
	Edits     []DiagnosticEdit
}

// DiagnosticEdit replaces a source span with NewText. Span is nil if not supplied.
type DiagnosticEdit struct {
	Span    *Span
	NewText string
}

// Fixes returns a copy of the available fixes, or nil when none were supplied.
func (d Diagnostic) Fixes() []DiagnosticFix {
	if d.fixes == nil {
		return nil
	}
	fixes := slices.Clone(*d.fixes)
	for i := range fixes {
		fixes[i].Edits = slices.Clone(fixes[i].Edits)
		for j := range fixes[i].Edits {
			edit := &fixes[i].Edits[j]
			if edit.Span != nil {
				span := *edit.Span
				edit.Span = &span
			}
		}
	}
	return fixes
}

// String renders the finding as a compiler does, locating it when it has a
// location: "vehicle.sysml:3:5: error: unresolved reference: Engine".
func (d Diagnostic) String() string {
	if d.Span == nil {
		return d.Severity + ": " + d.Message
	}
	return fmt.Sprintf("%s:%d:%d: %s: %s", d.Span.File, d.Span.StartLine, d.Span.StartCol, d.Severity, d.Message)
}

// Span is a source location.
type Span struct {
	File      string
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
}

// Instance is a runtime instance of a part or usage.
type Instance struct {
	// ID names the instance within its Instantiation; an InstanceID value
	// elsewhere in the answer refers to it.
	ID int64
	// TypeSymbolID is the FQN of the def/usage this is an instance of.
	TypeSymbolID string
	// FeatureValues are what the object holds for each feature of its type,
	// by feature name.
	FeatureValues map[string]FeatureValue
	// ReachedBy is how the traversal that produced the Instantiation reached
	// this object: the holding instance, its feature and the path from the
	// root. Nil for the root, and under a service without the instance_paths
	// capability.
	ReachedBy *Reach
	// Generation is the held population the object belongs to; 0 for an object
	// a request made and dropped. A reference carrying it fails once it is gone.
	Generation int64
}

// Reach is how a traversal of an object graph reached one object. The
// traversal is depth-first from the root, over the features of an object in
// name order and the values of a feature in their order, reaching an object
// once; one object may be a value of several features, and InstancePaths
// lists every path to it.
type Reach struct {
	// InstanceID is the object holding this one.
	InstanceID int64
	// FeatureName is the holder's feature, a key of its FeatureValues, and
	// FeatureSymbolID the FQN of the feature as declared.
	FeatureName     string
	FeatureSymbolID string
	// Index is the position among the values of a multi-valued feature,
	// counted from 1 as an object path indexes them; 0 for a single-valued one.
	Index int
	// Path is the path from the root, the feature names joined by dots and
	// indexed within a multi-valued feature (`powertrain.engine.fuelIn`).
	Path string
}

// ObjectRef names an object the service holds for a model: by the id
// Instantiate answered, or by path — the qualified name it was instantiated
// as (`Garage::car`), its id (`#2`), or a path through feature values from
// either (`Garage::car.wheels[2]`; indexes count from 1).
type ObjectRef struct {
	InstanceID int64
	Path       string
	// Generation, when nonzero, is the Instance.Generation the object was answered
	// in; another population's fails with CodeFailedPrecondition.
	Generation int64
}

// InstancePaths is every root-relative path reaching one object.
type InstancePaths struct {
	// Paths, in traversal order: the roots in id order and, from each,
	// depth-first over features in name order and values in their order.
	Paths []InstancePath
	// Truncated reports the paths were cut short: more reach the object than
	// the service lists, or one deeper than it walks.
	Truncated bool
	// Generation is the held population the paths were listed in.
	Generation int64
}

// InstancePath is one root-relative path to an object.
type InstancePath struct {
	// RootInstanceID is the root the path starts from, and RootSymbolID the
	// qualified name it was instantiated as; empty when the name no longer
	// binds it and `#<id>` addresses it.
	RootInstanceID int64
	RootSymbolID   string
	// Path is the steps as an object path; empty when the object is the root.
	Path  string
	Steps []PathStep
}

// PathStep is one feature walked along a path.
type PathStep struct {
	FeatureName     string
	FeatureSymbolID string
	// Index is the position within a multi-valued feature, from 1; 0 for a
	// single-valued one.
	Index int
	// InstanceID is the object the step reaches.
	InstanceID int64
}

// FeatureValue is what an object holds for one feature of its type.
type FeatureValue struct {
	FeatureName string
	// Value for a single-valued feature, nil when Values or Error applies.
	Value Value
	// Values for a multi-valued feature.
	Values []Value
	// Materialized reports whether the value was computed rather than read.
	Materialized bool
	// Error is set when evaluating the feature failed; Value is then nil.
	Error string
}

// Instantiation is the result of instantiating a symbol: the root instance and
// every instance reachable from it, so an InstanceID resolves without another
// call.
type Instantiation struct {
	// Root is the instance of the symbol that was instantiated.
	Root *Instance
	// Instances is every instance reachable from Root, including Root itself,
	// in the order the service reported them.
	Instances []*Instance
	// Diagnostics the answer carried, if any.
	Diagnostics []Diagnostic
}

// Instance resolves an InstanceID a value referred to, nil when this
// instantiation holds no such instance.
func (i *Instantiation) Instance(id InstanceID) *Instance {
	if i == nil {
		return nil
	}
	for _, instance := range i.Instances {
		if instance != nil && instance.ID == int64(id) {
			return instance
		}
	}
	return nil
}

// Language selects what inline content is written in: a notation, or a graph of the model.
type Language string

// The languages ParseSource accepts. LanguageAPIJSON and LanguageTurtle are a graph of the
// model, which the service reads as its notation; they require the parse_graph_formats capability.
const (
	LanguageSysML   Language = "sysml"
	LanguageKerML   Language = "kerml"
	LanguageAPIJSON Language = "api-json"
	LanguageTurtle  Language = "ttl"
)

// isGraph reports whether the language is a graph of the model rather than its notation.
func (l Language) isGraph() bool { return l == LanguageAPIJSON || l == LanguageTurtle }

// isGraphPath reports whether the service reads the file at path as a Turtle graph. A .json
// path is a graph too, but one every service with ParseFile reads, so it needs no capability.
func isGraphPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ttl", ".turtle":
		return true
	}
	return false
}
