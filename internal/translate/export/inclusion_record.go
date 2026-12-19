package export

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf/ontology"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// The vocabularies of an inclusion record: W3C PROV-O, Dublin Core, and this tool's terms for what PROV leaves open.
const (
	provNS      = "http://www.w3.org/ns/prov#"
	dctermsNS   = "http://purl.org/dc/terms/"
	inclusionNS = "urn:opensysml:provenance:"

	// InclusionRecordSuffix is what the name of an export's inclusion record adds to the export's.
	InclusionRecordSuffix = ".prov.ttl"

	// InclusionFormatTurtle and InclusionFormatAPIJSON name the forms an including export is written in.
	InclusionFormatTurtle  = "ttl"
	InclusionFormatAPIJSON = "api-json"
)

// InclusionSource is one document the written model was read from, at the digest of its bytes.
type InclusionSource struct {
	Name, Digest string
}

// InclusionRun is what one run including implied relationships used beside the model.
type InclusionRun struct {
	// Tool and ToolVersion identify the program that ran, Format the form of its export.
	Tool, ToolVersion, Format string
	// LibraryVersion is the standard library the model was analyzed against (libs.Version), set by NewInclusionRecord.
	LibraryVersion string
	Sources        []InclusionSource
}

// InclusionEntry is why one implied relationship is in an export: the constraint that requires it,
// the specification the constraint was read from, and the element the constraint is stated of.
type InclusionEntry struct {
	// Element is the relationship's IRI and ID its elementId.
	Element, ID string
	// Constraint is the semantic constraint requiring the relationship, or empty where the specification
	// requires it in the prose of Clause alone; an entry states exactly one of the two.
	Constraint, Clause string
	// Specification is KerML or SysML, at SpecificationVersion.
	Specification, SpecificationVersion string
	Constrained                         string
}

// InclusionRecord is the provenance of one run that included implied relationships (KerML 8.3.2.1),
// bound by digest to the export it was written beside. Every digest is `sha256:` and hexadecimal.
type InclusionRecord struct {
	InclusionRun
	// ExportDigest is of the export's bytes; ModelDigest of the statements the export reads as with what
	// inclusion added left out; RelationshipsDigest of the statements inclusion added.
	ExportDigest, ModelDigest, RelationshipsDigest string
	// SpecificationTag is the pilot release the specifications' tables were read at.
	SpecificationTag string
	Relationships    []InclusionEntry
}

// InclusionMismatchError reports an export that is not the one an inclusion record was written for.
type InclusionMismatchError struct {
	// What names the part that differs, Recorded what the record states and Found what the export holds.
	What, Recorded, Found string
}

func (e *InclusionMismatchError) Error() string {
	return fmt.Sprintf("the inclusion record does not describe this export: %s is %s, and the record states %s", e.What, e.Found, e.Recorded)
}

// attribution reports an entry that does not state exactly one of a constraint and a clause.
func (e InclusionEntry) attribution() error {
	switch {
	case e.Constraint == "" && e.Clause == "":
		return fmt.Errorf("the inclusion record states neither a semanticConstraint nor a specificationClause of <%s>", e.Element)
	case e.Constraint != "" && e.Clause != "":
		return fmt.Errorf("the inclusion record states both a semanticConstraint and a specificationClause of <%s>", e.Element)
	}
	return nil
}

// digestPrefix names the algorithm of a recorded digest.
const digestPrefix = "sha256:"

func sha256Digest(data []byte) string {
	sum := sha256.Sum256(data)
	return digestPrefix + hex.EncodeToString(sum[:])
}

// SourceDigest is the digest an inclusion record states of a source document's bytes.
func SourceDigest(data []byte) string { return sha256Digest(data) }

// includedParts is what an including export reads as: its statements apart from those inclusion
// added, and the relationships among the elements inclusion added.
type includedParts struct {
	model, relationships string
	members              []string
	// elements is the digest of the statements inclusion added, by the IRI of the element they are of.
	elements map[string]string
	// subjects is each element of the export by its id (scopedID), as the export's form reads back.
	subjects map[string]string
}

// scopedID is the id an element is written under in every form: its project scope and local id.
func scopedID(iri string) string { return rdf.ReferenceID(rdf.Term{}, rdf.IRI(iri)) }

// readIncludingExport reads an export in format and tells what inclusion added to it from the rest.
func readIncludingExport(exported []byte, format string) (*includedParts, error) {
	var graph *rdf.Graph
	var err error
	switch format {
	case InclusionFormatTurtle:
		graph, err = rdf.ParseTurtle(exported)
	case InclusionFormatAPIJSON:
		graph, err = ReadAPIJSON(exported)
	default:
		return nil, fmt.Errorf("an inclusion record describes a %s or %s export, not %q", InclusionFormatTurtle, InclusionFormatAPIJSON, format)
	}
	if err != nil {
		return nil, fmt.Errorf("reading the export for its inclusion record: %w", err)
	}
	all := statementLines(graph)
	metaclasses := map[string]string{}
	for _, subject := range graph.Subjects() {
		if class, ok := graph.Object(subject, rdf.RDFType); ok {
			metaclasses[subject.Value] = rdf.LocalName(class.Value)
		}
	}
	written, err := WrittenModel(graph)
	if err != nil {
		return nil, err
	}
	kept := statementLines(written)
	parts := &includedParts{model: linesDigest(kept), relationships: linesDigest(linesWithout(all, kept)), subjects: map[string]string{}}
	for iri := range metaclasses {
		parts.subjects[scopedID(iri)] = iri
	}
	for _, subject := range written.Subjects() {
		if written.HasProperty(subject, rdf.RDFType) {
			delete(metaclasses, subject.Value)
		}
	}
	for iri, metaclass := range metaclasses {
		if ontology.IsAncestorOrSelf(metaclass, "Relationship") {
			parts.members = append(parts.members, iri)
		}
	}
	parts.elements = addedDigests(graph, kept)
	slices.Sort(parts.members)
	return parts, nil
}

// addedDigests is the digest of the statements of graph that are not among kept (sorted lines), by subject.
func addedDigests(graph *rdf.Graph, kept []string) map[string]string {
	lines := map[string][]string{}
	for _, t := range graph.Triples() {
		statement := "<" + t.Predicate.Value + "> " + canonicalTerm(t.Object)
		if _, ok := slices.BinarySearch(kept, "<"+t.Subject.Value+"> "+statement+" ."); !ok {
			lines[t.Subject.Value] = append(lines[t.Subject.Value], statement)
		}
	}
	out := make(map[string]string, len(lines))
	for iri, of := range lines {
		slices.Sort(of)
		out[iri] = linesDigest(of)
	}
	return out
}

// statementLines is each statement of graph as a canonical N-Triples line, sorted.
func statementLines(graph *rdf.Graph) []string {
	lines := make([]string, 0, len(graph.Triples()))
	for _, t := range graph.Triples() {
		lines = append(lines, "<"+t.Subject.Value+"> <"+t.Predicate.Value+"> "+canonicalTerm(t.Object)+" .")
	}
	slices.Sort(lines)
	return lines
}

// canonicalTerm is a term in canonical N-Triples (RDF 1.1 N-Triples, section 4).
func canonicalTerm(term rdf.Term) string {
	if term.IsIRI() {
		return "<" + term.Value + ">"
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range term.Value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	switch {
	case term.Lang() != "":
		b.WriteString("@" + term.Lang())
	case term.Datatype() != "" && term.Datatype() != rdf.XSD+"string":
		b.WriteString("^^<" + term.Datatype() + ">")
	}
	return b.String()
}

// linesWithout is the sorted lines of all that kept does not account for, one for one.
func linesWithout(all, kept []string) []string {
	var out []string
	i := 0
	for _, line := range all {
		for i < len(kept) && kept[i] < line {
			i++
		}
		if i < len(kept) && kept[i] == line {
			i++
			continue
		}
		out = append(out, line)
	}
	return out
}

func linesDigest(lines []string) string {
	h := sha256.New()
	for _, line := range lines {
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	return digestPrefix + hex.EncodeToString(h.Sum(nil))
}

// NewInclusionRecord is the record of the run that wrote exported, an export including the implied
// relationships records attribute. A relationship the export includes that none attributes is refused.
func NewInclusionRecord(exported []byte, records []ImpliedRecord, run InclusionRun) (*InclusionRecord, error) {
	parts, err := readIncludingExport(exported, run.Format)
	if err != nil {
		return nil, err
	}
	byElement := make(map[string]ImpliedRecord, len(records))
	for _, record := range records {
		byElement[scopedID(record.Element)] = record
	}
	out := &InclusionRecord{
		InclusionRun: run, ExportDigest: sha256Digest(exported), ModelDigest: parts.model,
		RelationshipsDigest: parts.relationships, SpecificationTag: ontology.SourceTag,
	}
	out.Sources = slices.Clone(run.Sources)
	out.LibraryVersion = libs.Version()
	for _, member := range parts.members {
		record, ok := byElement[scopedID(member)]
		if !ok {
			return nil, &UnsupportedError{
				What: "the implied relationship <" + member + ">",
				Note: "the export includes it and nothing attributes it to a semantic constraint, so its provenance would be incomplete",
			}
		}
		// The API's JSON has one id space, so an element is named as the export reads back.
		constrained, ok := parts.subjects[scopedID(record.Constrained)]
		if !ok {
			constrained = record.Constrained
		}
		out.Relationships = append(out.Relationships, InclusionEntry{
			Element: member, ID: rdf.LocalName(member), Constraint: record.Constraint.Name, Clause: record.Constraint.Clause,
			Specification:        record.Constraint.Specification.String(),
			SpecificationVersion: record.Constraint.Specification.Version(), Constrained: constrained,
		})
	}
	for _, entry := range out.Relationships {
		if err := entry.attribution(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Verify reports whether exported is the export r was written for and still holds the written model and
// the implied relationships r describes; a difference is an *InclusionMismatchError.
func (r *InclusionRecord) Verify(exported []byte) error {
	if err := r.VerifyModel(exported); err != nil {
		return err
	}
	if found := sha256Digest(exported); r.ExportDigest != found {
		return &InclusionMismatchError{What: "the digest of the export", Recorded: r.ExportDigest, Found: found}
	}
	return nil
}

// VerifyModel checks what identifies the export r describes: the digests of the written model and of
// the implied relationship set. The digest of the export's bytes, which Verify adds, is advisory.
func (r *InclusionRecord) VerifyModel(exported []byte) error {
	parts, err := readIncludingExport(exported, r.Format)
	if err != nil {
		return err
	}
	recorded := make([]string, 0, len(r.Relationships))
	for _, entry := range r.Relationships {
		if err := entry.attribution(); err != nil {
			return err
		}
		recorded = append(recorded, entry.Element)
	}
	slices.Sort(recorded)
	for _, check := range []struct{ what, recorded, found string }{
		{"the digest of the written model", r.ModelDigest, parts.model},
		{"the digest of the implied relationships", r.RelationshipsDigest, parts.relationships},
		{"the set of implied relationships", memberSummary(recorded, parts.members), memberSummary(parts.members, recorded)},
	} {
		if check.recorded != check.found {
			return &InclusionMismatchError{What: check.what, Recorded: check.recorded, Found: check.found}
		}
	}
	return nil
}

// memberSummary is how many members a set has and the first that other lacks.
func memberSummary(members, other []string) string {
	for _, member := range members {
		if _, ok := slices.BinarySearch(other, member); !ok {
			return fmt.Sprintf("%d relationships, <%s> among them", len(members), member)
		}
	}
	return fmt.Sprintf("%d relationships", len(members))
}

func digestHex(digest string) string { return strings.TrimPrefix(digest, digestPrefix) }

func inclusionTerm(name string) rdf.Term { return rdf.IRI(inclusionNS + name) }

func provTerm(name string) rdf.Term { return rdf.IRI(provNS + name) }

// specificationTerm names a specification at a version.
func specificationTerm(name, version string) rdf.Term {
	return rdf.IRI("urn:opensysml:specification:" + name + ":" + url.PathEscape(version))
}

// Turtle is the record as a PROV-O document: one activity for the run, what it used, the tool it is
// associated with, and the set of implied relationships it generated with one entity for each.
func (r *InclusionRecord) Turtle() []byte {
	g := rdf.NewGraph()
	for prefix, namespace := range map[string]string{
		"prov": provNS, "dcterms": dctermsNS, "rdfs": rdf.RDFS, "osprov": inclusionNS, "rdf": rdf.RDFNS,
	} {
		g.Prefixes[prefix] = namespace
	}
	a, label := rdf.IRI(rdf.RDFType), rdf.IRI(rdf.RDFS+"label")
	digest, version := inclusionTerm("digest"), inclusionTerm("version")
	run := rdf.IRI("urn:opensysml:inclusion:run:" + digestHex(r.ExportDigest))
	export := rdf.IRI("urn:opensysml:inclusion:export:" + digestHex(r.ExportDigest))
	model := rdf.IRI("urn:opensysml:inclusion:model:" + digestHex(r.ModelDigest))
	set := rdf.IRI("urn:opensysml:inclusion:relationships:" + digestHex(r.RelationshipsDigest))
	library := rdf.IRI("urn:opensysml:library:" + url.PathEscape(r.LibraryVersion))
	tool := rdf.IRI("urn:opensysml:tool:" + url.PathEscape(r.Tool) + ":" + url.PathEscape(r.ToolVersion))
	specifications := []semantics.Specification{semantics.KerML, semantics.SysML}

	g.Add(run, a, provTerm("Activity"))
	g.Add(run, a, inclusionTerm("ImpliedInclusion"))
	g.Add(run, provTerm("used"), model)
	g.Add(run, provTerm("used"), library)
	for _, spec := range specifications {
		g.Add(run, provTerm("used"), specificationTerm(spec.String(), spec.Version()))
	}
	g.Add(run, provTerm("wasAssociatedWith"), tool)

	g.Add(tool, a, provTerm("SoftwareAgent"))
	g.Add(tool, label, rdf.String(r.Tool))
	g.Add(tool, version, rdf.String(r.ToolVersion))

	g.Add(model, a, provTerm("Entity"))
	g.Add(model, a, inclusionTerm("WrittenModel"))
	g.Add(model, digest, rdf.String(r.ModelDigest))
	for _, source := range r.Sources {
		g.Add(model, provTerm("wasDerivedFrom"), sourceTerm(source))
	}
	for _, source := range r.Sources {
		term := sourceTerm(source)
		g.Add(term, a, provTerm("Entity"))
		g.Add(term, a, inclusionTerm("SourceDocument"))
		g.Add(term, label, rdf.String(source.Name))
		g.Add(term, digest, rdf.String(source.Digest))
	}

	g.Add(library, a, provTerm("Entity"))
	g.Add(library, a, inclusionTerm("StandardLibrary"))
	g.Add(library, version, rdf.String(r.LibraryVersion))
	for _, spec := range specifications {
		term := specificationTerm(spec.String(), spec.Version())
		g.Add(term, a, provTerm("Entity"))
		g.Add(term, a, inclusionTerm("Specification"))
		g.Add(term, label, rdf.String(spec.String()))
		g.Add(term, version, rdf.String(spec.Version()))
		g.Add(term, inclusionTerm("pilotTag"), rdf.String(r.SpecificationTag))
	}

	g.Add(export, a, provTerm("Entity"))
	g.Add(export, a, inclusionTerm("IncludingExport"))
	g.Add(export, digest, rdf.String(r.ExportDigest))
	g.Add(export, inclusionTerm("format"), rdf.String(r.Format))
	g.Add(export, provTerm("wasGeneratedBy"), run)
	g.Add(export, provTerm("wasDerivedFrom"), model)

	g.Add(set, a, provTerm("Collection"))
	g.Add(set, a, inclusionTerm("ImpliedRelationshipSet"))
	g.Add(set, digest, rdf.String(r.RelationshipsDigest))
	g.Add(set, provTerm("wasGeneratedBy"), run)
	g.Add(set, provTerm("wasDerivedFrom"), model)
	for _, entry := range r.Relationships {
		g.Add(set, provTerm("hadMember"), rdf.IRI(entry.Element))
	}
	for _, entry := range r.Relationships {
		subject := rdf.IRI(entry.Element)
		g.Add(subject, a, provTerm("Entity"))
		g.Add(subject, rdf.IRI(dctermsNS+"identifier"), rdf.String(entry.ID))
		if entry.Clause != "" {
			g.Add(subject, inclusionTerm("specificationClause"), rdf.String(entry.Clause))
		} else {
			g.Add(subject, inclusionTerm("semanticConstraint"), rdf.String(entry.Constraint))
		}
		g.Add(subject, inclusionTerm("specification"), specificationTerm(entry.Specification, entry.SpecificationVersion))
		g.Add(subject, inclusionTerm("constrainedElement"), rdf.IRI(entry.Constrained))
	}
	return rdf.WriteTurtle(g)
}

// sourceTerm names a source document by its name and the digest of its bytes.
func sourceTerm(source InclusionSource) rdf.Term {
	return rdf.IRI("urn:opensysml:inclusion:source:" + digestHex(source.Digest) + ":" + url.PathEscape(source.Name))
}

// ParseInclusionRecord reads a record Turtle wrote. A document that is not one inclusion run's is an error.
func ParseInclusionRecord(data []byte) (*InclusionRecord, error) {
	g, err := rdf.ParseTurtle(data)
	if err != nil {
		return nil, fmt.Errorf("reading the inclusion record: %w", err)
	}
	typed := func(class rdf.Term) []rdf.Term {
		var out []rdf.Term
		for _, subject := range g.Subjects() {
			if slices.Contains(g.ObjectsView(subject, rdf.RDFType), class) {
				out = append(out, subject)
			}
		}
		return out
	}
	var failure error
	one := func(class string) rdf.Term {
		found := typed(inclusionTerm(class))
		if len(found) != 1 && failure == nil {
			failure = fmt.Errorf("the inclusion record states %d osprov:%s, and one run has exactly one", len(found), class)
		}
		if len(found) == 0 {
			return rdf.Term{}
		}
		return found[0]
	}
	text := func(subject, predicate rdf.Term) string {
		value, ok := g.Lexical(subject, predicate.Value)
		if !ok && failure == nil && subject.Value != "" {
			failure = fmt.Errorf("the inclusion record states no %s of <%s>", rdf.LocalName(predicate.Value), subject.Value)
		}
		return value
	}
	label, digest, version := rdf.IRI(rdf.RDFS+"label"), inclusionTerm("digest"), inclusionTerm("version")
	run, export, model := one("ImpliedInclusion"), one("IncludingExport"), one("WrittenModel")
	set, library := one("ImpliedRelationshipSet"), one("StandardLibrary")
	out := &InclusionRecord{
		ExportDigest: text(export, digest), ModelDigest: text(model, digest), RelationshipsDigest: text(set, digest),
	}
	out.Format, out.LibraryVersion = text(export, inclusionTerm("format")), text(library, version)
	if tool, ok := g.Object(run, provNS+"wasAssociatedWith"); ok {
		out.Tool, out.ToolVersion = text(tool, label), text(tool, version)
	} else if failure == nil {
		failure = fmt.Errorf("the inclusion record names no tool its run is associated with")
	}
	for _, source := range g.Objects(model, provNS+"wasDerivedFrom") {
		out.Sources = append(out.Sources, InclusionSource{Name: text(source, label), Digest: text(source, digest)})
	}
	for _, spec := range typed(inclusionTerm("Specification")) {
		out.SpecificationTag = text(spec, inclusionTerm("pilotTag"))
	}
	for _, member := range g.Objects(set, provNS+"hadMember") {
		spec, _ := g.Object(member, inclusionNS+"specification")
		constrained, ok := g.Object(member, inclusionNS+"constrainedElement")
		if !ok && failure == nil {
			failure = fmt.Errorf("the inclusion record states no constrainedElement of <%s>", member.Value)
		}
		entry := InclusionEntry{
			Element: member.Value, ID: text(member, rdf.IRI(dctermsNS+"identifier")),
			Specification: text(spec, label), SpecificationVersion: text(spec, version), Constrained: constrained.Value,
		}
		// An entry states one of the two, so neither is required alone.
		entry.Constraint, _ = g.Lexical(member, inclusionNS+"semanticConstraint")
		entry.Clause, _ = g.Lexical(member, inclusionNS+"specificationClause")
		if err := entry.attribution(); err != nil && failure == nil {
			failure = err
		}
		out.Relationships = append(out.Relationships, entry)
	}
	if failure != nil {
		return nil, failure
	}
	return out, nil
}
