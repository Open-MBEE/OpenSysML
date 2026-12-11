package migrate

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/internal/translate/xmi/sysmlv1"
)

// category is the SysML v2 declaration a v1 classifier or package becomes.
type category int

const (
	catNone category = iota
	catPackage
	catPartDef
	catOccurrenceDef
	catPortDef
	catAttributeDef
	catEnumDef
	catConstraintDef
	// catRequirement is a v1 requirement, written as a requirement usage, as a
	// tool's users draw one: a satisfy, verify or refine joins it directly.
	catRequirement
	catConnectionDef
	// catInstance is an instance specification, written as a usage of the
	// kind its classifiers give it, typed by them: a part, an attribute, a
	// connection for a link (migration.instanceKind).
	catInstance
	catVerificationDef
	catItemDef
	// catActionDef is a behavior with a v2 action form: an activity, an
	// operation, or an interaction whose messages are signal sends.
	catActionDef
	// catCalcDef is an opaque or function behavior computing a result.
	catCalcDef
	catStateDef
	// catUseCase is a UML use case, whatever incidental stereotype it carries,
	// written as a use case usage: v2 draws connections between usages, not definitions.
	catUseCase
	// catActor is a UML actor, written as a part usage a use case's connections join.
	catActor
	// catView is a v1 «View», written as a view usage typed by its viewpoints.
	catView
	// catViewpoint is a v1 «Viewpoint», written as a view definition.
	catViewpoint
	// catSimConfig is a simulation tool's run configuration: an action def
	// that instantiates its execution target and performs its behavior.
	catSimConfig
	// catMetadataDef is a user profile's stereotype, written as a metadata def.
	catMetadataDef
	// catLibrary marks standard-profile, bundled-library and modeling-tool
	// content that is not migrated.
	catLibrary
	// catUnmapped marks a classifier this migration has no v2 form for.
	catUnmapped
)

// keyword is the v2 declaration keyword of a category; "" for none.
func (c category) keyword() string {
	switch c {
	case catPackage:
		return "package"
	case catPartDef:
		return "part def"
	case catOccurrenceDef:
		return "occurrence def"
	case catPortDef:
		return "port def"
	case catAttributeDef:
		return "attribute def"
	case catEnumDef:
		return "enum def"
	case catConstraintDef:
		return "constraint def"
	case catRequirement:
		return "requirement"
	case catConnectionDef:
		return "connection def"
	case catInstance:
		return "usage"
	case catVerificationDef:
		return "verification def"
	case catItemDef:
		return "item def"
	case catActionDef:
		return "action def"
	case catCalcDef:
		return "calc def"
	case catStateDef:
		return "state def"
	case catUseCase:
		return "use case"
	case catActor:
		return "part"
	case catView:
		return "view"
	case catViewpoint:
		return "view def"
	case catSimConfig:
		return "action def"
	case catMetadataDef:
		return "metadata def"
	}
	return ""
}

// metaclass is the qualified name of the SysML metaclass a definition of
// category c is an instance of; "" for a category that is not a definition
// (an instance's is the usage metaclass of its kind: migration.metaclassOf).
func (c category) metaclass() string {
	switch c {
	case catPartDef:
		return "SysML::PartDefinition"
	case catOccurrenceDef:
		return "SysML::OccurrenceDefinition"
	case catPortDef:
		return "SysML::PortDefinition"
	case catAttributeDef:
		return "SysML::AttributeDefinition"
	case catEnumDef:
		return "SysML::EnumerationDefinition"
	case catConstraintDef:
		return "SysML::ConstraintDefinition"
	case catRequirement:
		return "SysML::RequirementUsage"
	case catConnectionDef:
		return "SysML::ConnectionDefinition"
	case catVerificationDef:
		return "SysML::VerificationCaseDefinition"
	case catItemDef:
		return "SysML::ItemDefinition"
	case catActionDef, catSimConfig:
		return "SysML::ActionDefinition"
	case catCalcDef:
		return "SysML::CalculationDefinition"
	case catStateDef:
		return "SysML::StateDefinition"
	case catUseCase:
		return "SysML::UseCaseUsage"
	case catActor:
		return "SysML::PartUsage"
	case catMetadataDef:
		return "SysML::MetadataDefinition"
	}
	return ""
}

// usage reports whether a classifier of category c is written as a usage, not
// a definition: an instance, actor, use case, requirement or view.
func (c category) usage() bool {
	switch c {
	case catInstance, catActor, catUseCase, catRequirement, catView:
		return true
	}
	return false
}

// usageKeyword is the keyword of a usage typed by (or, for a category written
// as a usage, subsetting) a classifier of category c; "" when no usage can be.
func (c category) usageKeyword() string {
	switch c {
	case catPartDef, catActor:
		return "part"
	case catOccurrenceDef:
		return "occurrence"
	case catPortDef:
		return "port"
	case catAttributeDef, catEnumDef:
		return "attribute"
	case catConstraintDef:
		return "constraint"
	case catRequirement:
		return "requirement"
	case catConnectionDef:
		return "connection"
	case catVerificationDef:
		return "verification"
	case catItemDef:
		return "item"
	case catActionDef, catSimConfig:
		return "action"
	case catCalcDef:
		return "calc"
	case catStateDef:
		return "state"
	case catUseCase:
		return "use case"
	case catView, catViewpoint:
		return "view"
	}
	return ""
}

// usageMetaclass is the SysML metaclass of a usage of category c's usageKeyword.
func (c category) usageMetaclass() string {
	switch c {
	case catPartDef, catActor:
		return "SysML::PartUsage"
	case catOccurrenceDef:
		return "SysML::OccurrenceUsage"
	case catPortDef:
		return "SysML::PortUsage"
	case catAttributeDef, catEnumDef:
		return "SysML::AttributeUsage"
	case catConstraintDef:
		return "SysML::ConstraintUsage"
	case catRequirement:
		return "SysML::RequirementUsage"
	case catConnectionDef:
		return "SysML::ConnectionUsage"
	case catVerificationDef:
		return "SysML::VerificationCaseUsage"
	case catItemDef:
		return "SysML::ItemUsage"
	case catActionDef, catSimConfig:
		return "SysML::ActionUsage"
	case catCalcDef:
		return "SysML::CalculationUsage"
	case catStateDef:
		return "SysML::StateUsage"
	case catUseCase:
		return "SysML::UseCaseUsage"
	case catView, catViewpoint:
		return "SysML::ViewUsage"
	}
	return ""
}

// isUsage reports whether a classifier of category c is written as a usage,
// which an instance of it subsets rather than is typed by.
func (c category) isUsage() bool {
	switch c {
	case catActor, catUseCase, catRequirement, catView:
		return true
	}
	return false
}

// requirementStereotypes are the SysML profile's requirement stereotypes.
var requirementStereotypes = []string{"Requirement", "AbstractRequirement"}

// scalarValues maps the v1 primitive value type names to the ScalarValues
// library types they correspond to.
var scalarValues = map[string]string{
	"Real":             "Real",
	"Integer":          "Integer",
	"Boolean":          "Boolean",
	"String":           "String",
	"UnlimitedNatural": "Natural",
	"Natural":          "Natural",
	"Complex":          "Complex",
	"Number":           "Number",
	"Rational":         "Rational",
}

// hostScalars maps the machine-level datatypes a modeling tool's own library
// offers, named as a programming language names them, to ScalarValues types.
var hostScalars = map[string]string{
	"float":   "Real",
	"double":  "Real",
	"int":     "Integer",
	"long":    "Integer",
	"short":   "Integer",
	"byte":    "Integer",
	"boolean": "Boolean",
}

// libraryRoots are the names of the SysML, UML and fUML profile and model library
// packages an export carries alongside the user's model.
var libraryRoots = map[string]bool{
	"SysML":                    true,
	"StandardProfile":          true,
	"UML Standard Profile":     true,
	"QUDV":                     true,
	"ISO-80000":                true,
	"SI Definitions":           true,
	"SIDefinitions":            true,
	"PrimitiveTypes":           true,
	"PrimitiveValueTypes":      true,
	"Libraries":                true,
	"FoundationalModelLibrary": true,
	"fUML_Library":             true,
}

// isStandardNamespace matches, by host and path, the OMG SysML and UML profiles,
// Eclipse UML2's UML standard profile and its hostless SysML EPackages, and
// Papyrus' SysML profile; nothing else.
func isStandardNamespace(ns string) bool {
	if sysmlv1.IsSysMLNamespace(ns) {
		return true
	}
	u, err := url.Parse(ns)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	path := u.Path
	switch {
	case host == "omg.org" || strings.HasSuffix(host, ".omg.org"):
		return strings.HasPrefix(path, "/spec/SysML/") || strings.HasPrefix(path, "/spec/UML/")
	case host == "eclipse.org" || strings.HasSuffix(host, ".eclipse.org"):
		return (strings.HasPrefix(path, "/uml2/") && strings.Contains(path, "/UML/Profile/Standard")) ||
			strings.HasPrefix(strings.ToLower(path), "/papyrus/sysml/")
	}
	return false
}

// isMagicDrawCustomization matches the namespace MagicDraw and Cameo give
// their SysML customization profile (…magicdraw.com/spec/Customization/…).
func isMagicDrawCustomization(ns string) bool {
	u, err := url.Parse(ns)
	if err != nil {
		return false
	}
	host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	return (host == "magicdraw.com" || host == "nomagic.com") &&
		strings.HasPrefix(strings.ToLower(u.Path), "/spec/customization/")
}

// The analysis patterns of MagicDraw's SysML customization module, which its simulation
// toolkit fills: a block inherits MonteCarloAnalysis and binds Mean to the value it analyses.
const (
	magicDrawCustomizationModule = "md customization for sysml.mdzip"
	analysisPatternsPackage      = "analysis patterns"
	monteCarloAnalysisBlock      = "MonteCarloAnalysis"
	monteCarloRuns               = "N"
	monteCarloMean               = "Mean"
	monteCarloDeviation          = "Deviation"
	monteCarloOutOfSpec          = "OutOfSpec"
)

// analysisPatternPath is the path under the module's analysis patterns of the element
// a proxy stands for ("MonteCarloAnalysis::Mean"); "" for a proxy of anything else.
func analysisPatternPath(e *sysmlv1.Element) string {
	if e == nil || !e.IsProxy() {
		return ""
	}
	doc := e.Href
	if i := strings.IndexByte(doc, '#'); i >= 0 {
		doc = doc[:i]
	}
	if i := strings.LastIndexAny(doc, "/\\"); i >= 0 {
		doc = doc[i+1:]
	}
	if !strings.EqualFold(strings.ReplaceAll(doc, "_", " "), magicDrawCustomizationModule) {
		return ""
	}
	marker := "::" + analysisPatternsPackage + "::"
	i := strings.Index(e.QualifiedName, marker)
	if i < 0 {
		return ""
	}
	return e.QualifiedName[i+len(marker):]
}

// isMonteCarloAnalysis reports whether e is a proxy for the module's MonteCarloAnalysis block.
func isMonteCarloAnalysis(e *sysmlv1.Element) bool {
	return analysisPatternPath(e) == monteCarloAnalysisBlock
}

// monteCarloFeature names the MonteCarloAnalysis feature e is a proxy for, "" for none.
func monteCarloFeature(e *sysmlv1.Element) string {
	path := analysisPatternPath(e)
	prefix := monteCarloAnalysisBlock + "::"
	if !strings.HasPrefix(path, prefix) || strings.Contains(path[len(prefix):], "::") {
		return ""
	}
	return path[len(prefix):]
}

// isLibrary reports whether e sits in profile or bundled-library content: a
// standard or modeling-tool profile (a user's profile is migrated, see
// userProfile, however the tool marks it: its stereotypes' applications carry
// the user's data), a package the model marks as a library or auxiliary
// resource, or a document root with a library name that sits beside the
// user's Model.
func (m *migration) isLibrary(e *sysmlv1.Element) bool {
	if m.libraries == nil {
		m.libraries = map[*sysmlv1.Element]bool{}
	}
	library := false
	cur := e
	for ; cur != nil; cur = cur.Parent {
		if cached, ok := m.libraries[cur]; ok {
			library = cached
			break
		}
		if cur.Type == "Profile" {
			if !m.userProfile(cur) {
				library = true
				break
			}
			continue
		}
		if has(cur, "ModelLibrary", "modelLibrary", "auxiliaryResource") ||
			cur.Parent == nil && cur.Type != "Model" && libraryRoots[cur.Name] && m.besideUserModel(cur) {
			library = true
			break
		}
	}
	for node := e; node != cur; node = node.Parent {
		m.libraries[node] = library
	}
	if cur != nil {
		m.libraries[cur] = library
	}
	return library
}

// besideUserModel reports whether another root of root's document is a Model
// or a package not named like a library, which the user's content then is.
func (m *migration) besideUserModel(root *sysmlv1.Element) bool {
	for _, r := range m.model.Roots {
		if r == root || r.IsProxy() {
			continue
		}
		if r.Type == "Model" || (r.Type == "Package" && !libraryRoots[r.Name]) {
			return true
		}
	}
	return false
}

// primitiveLibraryHref reports whether an href points into the UML or SysML
// primitive type libraries rather than into another user project.
func primitiveLibraryHref(href string) bool {
	path := href
	if i := strings.IndexByte(href, '#'); i >= 0 {
		path = href[:i]
	}
	for _, lib := range []string{"PrimitiveTypes", "PrimitiveValueTypes", "/spec/UML/", "/spec/SysML/"} {
		if strings.Contains(path, lib) {
			return true
		}
	}
	return false
}

// libraryReference reports whether a proxy points into a standard library or
// profile module: the qualified name the tool records starts in a library
// root, and the document the href names is that library's own module, not a
// used project whose top package happens to share the name.
func libraryReference(t *sysmlv1.Element) bool {
	root := pathRoot(t.QualifiedName)
	return root != "" && libraryRoots[root] && fold(hrefDocument(t.Href)) == fold(root)
}

// modelExtensions are the file extensions a model or module document carries.
var modelExtensions = []string{".mdzip", ".mdxml", ".xmi", ".xml", ".uml", ".zip"}

// hrefDocument is the module an href names: the document without its
// directory, query, fragment or model extension.
func hrefDocument(href string) string {
	doc := href
	if i := strings.IndexAny(doc, "#?"); i >= 0 {
		doc = doc[:i]
	}
	if i := strings.LastIndexAny(doc, "/\\"); i >= 0 {
		doc = doc[i+1:]
	}
	if u, err := url.PathUnescape(doc); err == nil {
		doc = u
	}
	for _, ext := range modelExtensions {
		if len(doc) > len(ext) && strings.EqualFold(doc[len(doc)-len(ext):], ext) {
			return doc[:len(doc)-len(ext)]
		}
	}
	return doc
}

// fold lowers a name and drops the separators tools vary in.
func fold(s string) string {
	return strings.Map(func(r rune) rune {
		switch r {
		case ' ', '_', '-', '.':
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}

// pathRoot is the first segment of a qualified name.
func pathRoot(qualified string) string {
	if i := strings.Index(qualified, "::"); i >= 0 {
		return qualified[:i]
	}
	return qualified
}

// quantityLibraries are the model libraries whose every value type is a
// quantity value: a number stated in a unit.
var quantityLibraries = map[string]bool{"ISO-80000": true}

// quantityValueType reports whether t is a value type of a quantity library.
func (m *migration) quantityValueType(t *sysmlv1.Element) bool {
	if t.IsProxy() {
		return quantityLibraries[pathRoot(t.QualifiedName)] && libraryReference(t)
	}
	return t.Type == "DataType" && m.isLibrary(t) && quantityLibraries[rootOf(t).Name]
}

// quantity reports whether value type e is a magnitude: its «ValueType» names
// a unit or quantity kind and it has no fields of its own.
func quantity(e *sysmlv1.Element) bool {
	vt := stereo(e, "ValueType")
	if vt == nil || len(e.Owned("ownedAttribute")) > 0 {
		return false
	}
	return vt.Tag("unit") != "" || vt.Tag("quantityKind") != ""
}

// scalarBase returns the ScalarValues type the values of type t are, through
// its generalizations; "" when t is structured or its base is unknown.
func (m *migration) scalarBase(t *sysmlv1.Element) string {
	seen := map[*sysmlv1.Element]bool{}
	var walk func(*sysmlv1.Element) string
	walk = func(t *sysmlv1.Element) string {
		if t == nil || seen[t] {
			return ""
		}
		seen[t] = true
		if sv := m.scalarValue(t); sv != "" {
			return sv
		}
		if m.quantityValueType(t) {
			return "Real"
		}
		if t.IsProxy() {
			return ""
		}
		if cat, _ := m.classify(t); cat != catAttributeDef {
			return ""
		}
		structured := false
		for _, g := range t.Owned("generalization") {
			general := m.model.Ref(g, "general")
			if sv := walk(general); sv != "" {
				return sv
			}
			if general != nil && !general.IsProxy() && !m.isLibrary(general) {
				if gc, _ := m.classify(general); gc == catAttributeDef {
					structured = true
				}
			}
		}
		if !structured && quantity(t) {
			return "Real"
		}
		return ""
	}
	return walk(t)
}

// structuredValueType reports whether t is written as a value type with no
// ScalarValues base, one no literal can be a value of.
func (m *migration) structuredValueType(t *sysmlv1.Element) bool {
	if t == nil || t.IsProxy() || m.isLibrary(t) || m.scalarBase(t) != "" {
		return false
	}
	cat, _ := m.classify(t)
	return cat == catAttributeDef || cat == catEnumDef
}

// scalarValue returns the ScalarValues type a v1 type maps to, or "" when the
// type is the user's own: a primitive the UML or SysML libraries define, whether
// referenced by href or bundled in the document, or a tool library's own
// machine-level datatype.
func (m *migration) scalarValue(t *sysmlv1.Element) string {
	if t == nil {
		return ""
	}
	name, ok := scalarValues[t.Name]
	if !ok {
		if name, ok = hostScalars[t.Name]; !ok {
			return ""
		}
	}
	if t.IsProxy() {
		if primitiveLibraryHref(t.Href) || libraryReference(t) {
			return name
		}
		return ""
	}
	if (t.Type == "PrimitiveType" || t.Type == "DataType") && m.isLibrary(t) {
		return name
	}
	return ""
}

// classify decides which v2 declaration a classifier or package becomes, and
// why the choice is only an approximation when it is.
func (m *migration) classify(e *sysmlv1.Element) (category, string) {
	if e.IsProxy() {
		return catNone, ""
	}
	if m.isLibrary(e) {
		return catLibrary, m.libraryReason(e)
	}
	if reason := toolContent(e); reason != "" {
		return catLibrary, reason
	}
	switch e.Type {
	case "Model", "Package", "Profile":
		if has(e, "View") && (e.Type != "Model" || e.Parent != nil) {
			return catView, "a «View» package is written as a view usage holding its members"
		}
		return catPackage, ""
	case "Stereotype":
		return catMetadataDef, ""
	case "Extension":
		return catLibrary, "an extension binds a stereotype to the metaclass it extends; v2 metadata applies to any element"
	case "Class", "Component":
		return classifyClass(e)
	case "Actor":
		return catActor, "a UML actor is written as a part usage"
	case "AssociationClass":
		return catConnectionDef, ""
	case "Association":
		return catConnectionDef, ""
	case "DataType":
		if has(e, "ValueType") {
			return catAttributeDef, ""
		}
		return catAttributeDef, "a UML data type without «ValueType» is written as an attribute def"
	case "PrimitiveType":
		return catAttributeDef, ""
	case "Enumeration":
		return catEnumDef, ""
	case "Signal", "InformationItem":
		return catItemDef, ""
	case "Interface":
		return catPortDef, "a UML interface is written as a port def"
	case "InstanceSpecification":
		return m.classifyInstance(e)
	case "Activity", "OpaqueBehavior", "Interaction", "StateMachine", "FunctionBehavior":
		if has(e, "TestCase") {
			return m.classifyTestCase(e)
		}
		return m.classifyBehavior(e)
	case "Operation":
		return catActionDef, ""
	case "Reception":
		return catUnmapped, "a reception names the signal its owner accepts, which the owner's behaviors carry as accept"
	case "UseCase":
		return catUseCase, ""
	case "Collaboration", "Node", "Device", "ExecutionEnvironment", "Artifact":
		return catUnmapped, "no v2 form for a UML " + e.Type
	case "DurationObservation", "TimeObservation":
		return catUnmapped, m.strayObservation(e)
	}
	return catUnmapped, "no v2 form for a UML " + e.Type
}

// classifyClass decides the definition a UML class or component becomes by
// the SysML v1 stereotype it carries.
func classifyClass(e *sysmlv1.Element) (category, string) {
	switch {
	case simulationConfig(e) != nil:
		return catSimConfig, ""
	case has(e, requirementStereotypes...):
		return catRequirement, ""
	case has(e, "ConstraintBlock"):
		return catConstraintDef, ""
	case has(e, "InterfaceBlock"):
		return catPortDef, ""
	case has(e, "Block"):
		if s := toolBlockStereotype(e); s != nil {
			return catPartDef, "«" + s.Name + "» is the modeling tool's specialization of «Block»; its profile is not in the document, so the generalization is taken from the tool's documented profile"
		}
		return catPartDef, ""
	case has(e, "Stakeholder"):
		return catPartDef, "a v1 «Stakeholder» is written as a part def"
	case has(e, "View") || e.DocGenView():
		return catView, ""
	case has(e, "Viewpoint"):
		return catViewpoint, ""
	}
	return catOccurrenceDef, ""
}

// classifyInstance decides whether an instance specification becomes a usage
// of its classifiers — a link, a connection joining the instances its ends
// hold — or nothing.
func (m *migration) classifyInstance(e *sysmlv1.Element) (category, string) {
	if has(e, "Unit", "QuantityKind") {
		return catUnmapped, "units and quantity kinds are not migrated; use the SI and ISQ libraries"
	}
	if len(m.classifiersOf(e)) == 0 {
		return catUnmapped, joinNotes("an instance specification without a classifier has no v2 form", m.snapshots[e].note)
	}
	if association := m.instanceAssociation(e); association != nil {
		if _, note, ok := m.linkEnds(e, association); !ok {
			return catUnmapped, note
		}
		return catInstance, m.untypedLinkNote(association)
	}
	kind, _, _, note := m.instanceKind(e)
	if kind == catNone {
		return catUnmapped, note
	}
	return catInstance, note
}

func (m *migration) instanceAssociation(e *sysmlv1.Element) *sysmlv1.Element {
	for _, c := range m.classifiersOf(e) {
		if c.Type == "Association" || c.Type == "AssociationClass" {
			return c
		}
	}
	return nil
}

// classifyTestCase decides a «TestCase» behavior: a verification def, whose
// scenario is migrated only from an interaction the writer can read.
func (m *migration) classifyTestCase(e *sysmlv1.Element) (category, string) {
	if e.Type != "Interaction" {
		return catVerificationDef, "the test case's behavior is not migrated; only its verified requirements are"
	}
	if _, note := m.scenario(e, m.subjectName(e)); note != "" {
		return catVerificationDef, "the test case's scenario is not migrated: " + note + "; only its verified requirements are"
	}
	return catVerificationDef, ""
}

// kindOf names the v1 element as its author saw it: its classifying
// stereotype in guillemets, else its UML metaclass.
func kindOf(e *sysmlv1.Element) string {
	if len(e.Stereotypes) > 0 {
		return "«" + e.Stereotypes[0].Name + "»" + " " + e.Type
	}
	return e.Type
}

// qualifiedName joins the v1 names from below the root Model to e, as the
// modeling tools spell a qualified name; the Model is named in the row of its own.
func qualifiedName(e *sysmlv1.Element) string {
	if e.IsProxy() {
		if e.QualifiedName != "" {
			return e.QualifiedName
		}
		if e.Name != "" {
			return e.Name
		}
		return e.Href
	}
	path := e.Path()
	if len(path) > 1 && rootOf(e).Type == "Model" {
		path = path[1:]
	}
	return strings.Join(path, "::")
}

func rootOf(e *sysmlv1.Element) *sysmlv1.Element {
	for e.Parent != nil {
		e = e.Parent
	}
	return e
}

// instanceKind settles the usage an instance specification is written as: the
// kind of its first classifier with a usage form, a part outranking an
// occurrence and either a value type; the definitions it is typed by, the
// usages it subsets, and the note on the classifiers left out.
func (m *migration) instanceKind(e *sysmlv1.Element) (kind category, types, subsets []*sysmlv1.Element, note string) {
	var notes []string
	if snap, ok := m.snapshots[e]; ok && len(m.model.Refs(e, "classifier")) == 0 {
		for _, c := range snap.classifiers {
			notes = append(notes, "classified by "+qualifiedName(c)+", the owner of its slots' defining features, since it names no classifier and is a result snapshot of "+"the run configuration "+describe(snap.config))
		}
	}
	classifiers := m.classifiersOf(e)
	kinds := make([]category, len(classifiers))
	for i, c := range classifiers {
		if c.IsProxy() || m.isLibrary(c) {
			notes = append(notes, classifierSubject+c.Name+" is outside the document or in a library, so it has no v2 type the instance can be typed by")
			continue
		}
		cc, _ := m.classify(c)
		switch {
		case cc.keyword() == "":
			notes = append(notes, classifierSubject+qualifiedName(c)+" is not migrated")
		case cc.usageKeyword() == "":
			notes = append(notes, classifierSubject+qualifiedName(c)+" is written as a "+cc.keyword()+", which no usage is typed by")
		default:
			kinds[i] = cc
			if kind == catNone || instanceRank(cc) > instanceRank(kind) {
				kind = cc
			}
		}
	}
	for i, c := range classifiers {
		switch {
		case kinds[i] == catNone:
		case kinds[i] == catOccurrenceDef && (kind == catPartDef || kind == catItemDef || kind == catActor):
			// A part or item is an occurrence, so an occurrence def types it too.
			types = append(types, c)
		case !instanceFits(kinds[i], kind.usageKeyword()):
			notes = append(notes, classifierSubject+qualifiedName(c)+" is not written: "+kwArticle(kind.usageKeyword())+" cannot be typed by "+article(kinds[i].keyword())+kinds[i].keyword())
		case kinds[i].isUsage():
			subsets = append(subsets, c)
		default:
			types = append(types, c)
		}
	}
	return kind, types, subsets, strings.Join(notes, "; ")
}

// instanceRank orders the kinds an instance's classifiers give it: a part or
// any other kind outranks an occurrence, which outranks a value type.
func instanceRank(kind category) int {
	switch {
	case kind.usageKeyword() == "attribute":
		return 0
	case kind == catOccurrenceDef:
		return 1
	}
	return 2
}

// instanceFits reports whether an instance of the kind can be the value of a
// kw usage: one of the same kind, an occurrence of a part or item, a part of
// an item or actor, or anything of a ref.
func instanceFits(kind category, kw string) bool {
	switch kw {
	case "ref":
		return true
	case "occurrence":
		return kind == catOccurrenceDef || kind == catPartDef || kind == catActor || kind == catItemDef
	case "item":
		return kind == catItemDef || kind == catPartDef || kind == catActor
	case "actor":
		return kind == catPartDef || kind == catActor
	case "part":
		return kind == catPartDef || kind == catActor
	}
	return kind.usageKeyword() == kw
}

// classifiersOf is the classifiers an instance names, or, when it names none
// and is a result snapshot under a run configuration's result location, the
// one its slots prove it of (indexSnapshots). Any other classifier-less instance has none.
func (m *migration) classifiersOf(e *sysmlv1.Element) []*sysmlv1.Element {
	if named := m.model.Refs(e, "classifier"); len(named) > 0 {
		return named
	}
	return m.snapshots[e].classifiers
}
