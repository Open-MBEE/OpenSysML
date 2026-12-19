package apijson

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// oursExport is one corpus root exported through this repository's writer.
type oursExport struct {
	Elements []*element
	// Refused counts the files the parser could not read whole; a converted
	// graph would silently miss what the parser skipped, so they are left out
	// the way `sysml -convert` refuses them.
	Refused int
	// Separate reports that the root did not convert as one model and each
	// document was converted alone, so its cross-file references stay unresolved.
	Separate bool
	// Unconvertible counts the documents the writer refused when converted alone.
	Unconvertible int
	// WithoutImplied counts the documents the writer converts alone but refuses with their
	// implied relationships included, which are compared as written.
	WithoutImplied int
	// Skipped counts the files left out because the pilot failed on them;
	// Colliding the documents converted alone for declaring an element another
	// document of the root declares.
	Skipped   int
	Colliding int
	// Duplicates counts identical copies dropped; Ambiguous the elements two of
	// which computed the same key but differ; Shared names the first such keys.
	Duplicates int
	Ambiguous  int
	Shared     []string
	// Unkeyable counts the elements no key could address, Unkeyed per metaclass.
	Unkeyable int
	Unkeyed   map[string]int
	// Files keeps our side's share of each file's summary: its flags and diagnostics.
	Files map[string]*FileSummary
	// libraryKeys keys the library elements the writer refers to by normative id
	// but never writes, by the keys the pilot gave the same ids.
	libraryKeys idKeys
}

// exportOurs converts a root's files together, less skip (the pilot's failures) and
// the documents whose ids collide, which are converted alone; see the project record.
func exportOurs(dir string, files []string, skip map[string]bool, libraryKeys idKeys) (*oursExport, error) {
	result := &oursExport{Unkeyed: make(map[string]int), Files: make(map[string]*FileSummary), libraryKeys: libraryKeys}
	documents, err := result.parseDocuments(dir, files, skip)
	if err != nil {
		return nil, err
	}
	if len(documents) == 0 {
		return result, nil
	}
	alone, asWritten := result.declaredAlone(documents)
	colliding := collidingIDs(alone)
	withRoot := result.includedWithRoot(documents, alone, colliding, asWritten)
	// together is every document converted with the others, shared the ones of them that
	// include their implied relationships, and written the files of the rest.
	var together, shared []export.ModelDocument
	written := make(map[string]bool)
	for i, document := range documents {
		switch {
		case alone[i] == nil:
		case colliding[i]:
			result.Colliding++
			result.file(document.File.Name()).OursColliding = true
			if err := result.keyAlone(document, !asWritten[i]); err != nil {
				return nil, err
			}
		case asWritten[i]:
			together = append(together, document)
			written[document.File.Name()] = true
		default:
			together = append(together, document)
			shared = append(shared, document)
		}
	}
	separate := func(documents []export.ModelDocument, implied bool) error {
		return result.keySeparately(documents, implied, withRoot)
	}
	// writtenKeys keys the elements of the documents compared as written, for the others' references to them.
	writtenKeys := make(idKeys)
	if len(written) > 0 {
		// As before implied relationships were compared: the documents are converted with the
		// rest of the root, so their references across files resolve, and only theirs are kept.
		if raw, err := convertOurs(together, false); err == nil {
			kept := len(result.Elements)
			result.key(raw, soleFile(together), written)
			for _, e := range result.Elements[kept:] {
				writtenKeys[e.id] = e.Key
			}
		} else {
			if err := separate(writtenOf(together, written), false); err != nil {
				return nil, err
			}
		}
	}
	if len(shared) > 0 {
		// The documents compared as written are analyzed with the others and not written again,
		// so a reference into one resolves to the element kept above.
		analyzed := slices.Clone(shared)
		for _, document := range together {
			if written[document.File.Name()] {
				document.Referenced = true
				analyzed = append(analyzed, document)
			}
		}
		if raw, err := convertOurs(analyzed, true); err == nil {
			maps.Copy(writtenKeys, result.libraryKeys)
			elements, unkeyable := keyOurs(raw, soleFile(shared), nil, result.Unkeyed, writtenKeys)
			result.add(elements, unkeyable)
		} else if err := separate(shared, true); err != nil {
			return nil, err
		}
	}
	result.dropAmbiguous()
	return result, nil
}

// keySeparately converts each of documents alone, with its implied relationships if implied.
func (r *oursExport) keySeparately(documents []export.ModelDocument, implied bool, withRoot map[string]bool) error {
	r.Separate = true
	for _, document := range documents {
		r.file(document.File.Name()).OursSeparate = true
		// A document refused by itself is not converted alone with its implied relationships.
		if err := r.keyAlone(document, implied && !withRoot[document.File.Name()]); err != nil {
			return err
		}
	}
	return nil
}

// writtenOf is the documents of together that are compared as written.
func writtenOf(together []export.ModelDocument, written map[string]bool) []export.ModelDocument {
	var held []export.ModelDocument
	for _, document := range together {
		if written[document.File.Name()] {
			held = append(held, document)
		}
	}
	return held
}

// dropAmbiguous drops the elements whose key is not theirs alone and counts them per file.
func (r *oursExport) dropAmbiguous() {
	var duplicates, ambiguous map[string]int
	r.Elements, duplicates, ambiguous, r.Shared = dropAmbiguous(r.Elements)
	for file, count := range duplicates {
		r.Duplicates += count
		r.file(file).DuplicateElements.Ours += count
	}
	for file, count := range ambiguous {
		r.Ambiguous += count
		r.file(file).AmbiguousKeys.Ours += count
	}
}

// file is our side's share of one source file's summary.
func (r *oursExport) file(name string) *FileSummary {
	summary := r.Files[name]
	if summary == nil {
		summary = &FileSummary{}
		r.Files[name] = summary
	}
	return summary
}

// parseDocuments reads and parses the root's files, counting the skipped ones
// and those the parser refuses.
func (r *oursExport) parseDocuments(dir string, files []string, skip map[string]bool) ([]export.ModelDocument, error) {
	documents := make([]export.ModelDocument, 0, len(files))
	for _, rel := range files {
		if skip[rel] {
			r.Skipped++
			continue
		}
		// #nosec G304 -- the corpus root to compare is named on the command line.
		content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", rel, err)
		}
		file := source.New(rel, content)
		p := parser.New(file)
		root := p.ParseFile()
		if len(p.Diagnostics) > 0 {
			r.Refused++
			r.file(rel).OursRefused = true
			continue
		}
		documents = append(documents, export.ModelDocument{File: file, Root: root})
	}
	return documents, nil
}

// declaredAlone is the ids each document declares when converted by itself, nil for an
// unconvertible one, which is counted. Only the ids are held: a root's conversions together
// do not fit in memory once each states its implied relationships. asWritten marks, and counts,
// a document the writer converts but refuses with its implied relationships included.
func (r *oursExport) declaredAlone(documents []export.ModelDocument) (alone [][]string, asWritten []bool) {
	alone = make([][]string, len(documents))
	asWritten = make([]bool, len(documents))
	for i, document := range documents {
		raw, err := convertOurs([]export.ModelDocument{document}, true)
		if err != nil {
			if raw, err = convertOurs([]export.ModelDocument{document}, false); err == nil {
				asWritten[i] = true
				r.WithoutImplied++
				r.file(document.File.Name()).OursWithoutImplied = true
			}
		}
		if err != nil {
			r.Unconvertible++
			r.file(document.File.Name()).OursUnconvertible = true
			continue
		}
		ids := make([]string, 0, len(raw))
		for _, el := range raw {
			if id, ok := el["@id"].(string); ok {
				ids = append(ids, id)
			}
		}
		alone[i] = ids
	}
	return alone, asWritten
}

// includedWithRoot retries each document refused by itself with the root's other documents
// analyzed beside it, which resolves what it names in them: one the writer then converts with
// its implied relationships is no longer marked or counted as written, and is returned by name.
// A document whose ids collide is converted alone either way and is not retried.
func (r *oursExport) includedWithRoot(documents []export.ModelDocument, alone [][]string, colliding, asWritten []bool) map[string]bool {
	withRoot := make(map[string]bool)
	for i, document := range documents {
		if !asWritten[i] || colliding[i] {
			continue
		}
		analyzed := []export.ModelDocument{document}
		for j, other := range documents {
			if j != i && alone[j] != nil && !colliding[j] {
				other.Referenced = true
				analyzed = append(analyzed, other)
			}
		}
		if _, err := convertOurs(analyzed, true); err != nil {
			continue
		}
		asWritten[i] = false
		withRoot[document.File.Name()] = true
		r.WithoutImplied--
		r.file(document.File.Name()).OursWithoutImplied = false
	}
	return withRoot
}

// keyAlone keys a document's conversion by itself, which declaredAlone found convertible
// with its implied relationships or without.
func (r *oursExport) keyAlone(document export.ModelDocument, implied bool) error {
	raw, err := convertOurs([]export.ModelDocument{document}, implied)
	if err != nil {
		return fmt.Errorf("convert %s alone: %w", document.File.Name(), err)
	}
	r.key(raw, document.File.Name(), nil)
	return nil
}

// collidingIDs marks the documents whose elements declare an id another
// document declares too.
func collidingIDs(alone [][]string) []bool {
	declaring := make(map[string][]int)
	for i, ids := range alone {
		for _, id := range ids {
			declaring[id] = append(declaring[id], i)
		}
	}
	colliding := make([]bool, len(alone))
	for _, indexes := range declaring {
		if len(indexes) > 1 {
			for _, i := range indexes {
				colliding[i] = true
			}
		}
	}
	return colliding
}

// key adds the writer's elements of one conversion, keyed: all of them, or those of the files in only.
func (r *oursExport) key(raw []map[string]any, file string, only map[string]bool) {
	r.add(keyOurs(raw, file, only, r.Unkeyed, r.libraryKeys))
}

// add keeps one conversion's keyed elements and counts its unkeyable ones per file.
func (r *oursExport) add(elements []*element, unkeyable map[string]int) {
	r.Elements = append(r.Elements, elements...)
	for file, count := range unkeyable {
		r.Unkeyable += count
		r.file(file).UnkeyableElements.Ours += count
	}
}

// soleFile names a root's one document, whose writer states no sysx:sourceDocument.
func soleFile(documents []export.ModelDocument) string {
	if len(documents) == 1 {
		return documents[0].File.Name()
	}
	return ""
}

// convertOurs writes the documents as one API-JSON array, with their implied relationships
// included or as written, and decodes it.
func convertOurs(documents []export.ModelDocument, implied bool) ([]map[string]any, error) {
	var graph *rdf.Graph
	var err error
	if implied {
		graph, _, err = export.ModelElementGraphIncludingImplied(documents, export.IDQualifiedName)
	} else {
		graph, err = export.ModelElementGraphWith(documents, export.IDQualifiedName)
	}
	if err != nil {
		return nil, err
	}
	encoded, err := export.WriteAPIJSONWithOptions(graph, export.APIJSONOptions{InheritedMembers: true})
	if err != nil {
		return nil, fmt.Errorf("write api-json: %w", err)
	}
	var raw []map[string]any
	if err := json.Unmarshal(encoded, &raw); err != nil {
		return nil, fmt.Errorf("parse our api-json: %w", err)
	}
	return raw, nil
}

// ourKeyer computes stable keys over this repository's raw elements, memoized.
type ourKeyer struct {
	byID  map[string]map[string]any
	keys  idKeys
	files map[string]string
	// soleFile is the one document of a root exported alone, which states none.
	soleFile string
	// unkeyed counts the unkeyable elements per metaclass, for the report.
	unkeyed map[string]int
	// rootOrdinal counts the ownerless elements already keyed per (file, type).
	rootOrdinal map[string]int
	visiting    map[string]bool
	// referrers lists, per element, the elements whose properties refer to it, in
	// document order; an ownerless tree stating no document is filed with one (adoptedFile).
	referrers map[string][]string
	filing    map[string]bool
}

// keyOurs keys the writer's elements the way the pilot bridge keys its own (a named
// element by qualified name, an unnamed one from its owner) and counts the unkeyable per file.
// A non-nil only keeps the elements of its files; the others still key what refers to them.
func keyOurs(raw []map[string]any, soleFile string, only map[string]bool, unkeyed map[string]int, libraryKeys idKeys) ([]*element, map[string]int) {
	k := &ourKeyer{
		soleFile:    soleFile,
		unkeyed:     unkeyed,
		byID:        make(map[string]map[string]any, len(raw)),
		keys:        make(idKeys, len(raw)+len(libraryKeys)),
		files:       make(map[string]string, len(raw)),
		rootOrdinal: make(map[string]int),
		visiting:    make(map[string]bool),
		referrers:   make(map[string][]string),
		filing:      make(map[string]bool),
	}
	for _, object := range raw {
		if id, _ := object["@id"].(string); id != "" {
			k.byID[id] = object
		}
	}
	k.indexReferrers(raw)
	for id, key := range libraryKeys {
		if _, written := k.byID[id]; !written {
			k.keys[id] = key
		}
	}
	unkeyable := make(map[string]int)
	for _, object := range raw {
		id, _ := object["@id"].(string)
		if k.keyOf(id) == "" {
			if only != nil && !only[k.fileOf(id)] {
				continue
			}
			unkeyable[k.fileOf(id)]++
			typ, _ := object["@type"].(string)
			k.unkeyed[typ]++
		}
	}
	return k.keyed(raw, only), unkeyable
}

// indexReferrers records, per element, the elements whose properties refer to it, in document order.
func (k *ourKeyer) indexReferrers(raw []map[string]any) {
	for _, object := range raw {
		referrer, _ := object["@id"].(string)
		seen := make(map[string]bool)
		for _, property := range sortedKeys(object) {
			for _, referenced := range append(refIDs(object[property]), refID(object[property])) {
				if referenced != "" && referenced != referrer && !seen[referenced] {
					seen[referenced] = true
					k.referrers[referenced] = append(k.referrers[referenced], referrer)
				}
			}
		}
	}
}

// keyed is the keyed elements of raw, their references normalized to keys; a non-nil only
// keeps the elements of its files.
func (k *ourKeyer) keyed(raw []map[string]any, only map[string]bool) []*element {
	elements := make([]*element, 0, len(raw))
	for _, object := range raw {
		id, _ := object["@id"].(string)
		key := k.keys[id]
		if key == "" {
			continue
		}
		file := k.fileOf(id)
		if only != nil && !only[file] {
			continue
		}
		typ, _ := object["@type"].(string)
		e := &element{Key: key, Type: typ, File: file, id: id, Props: make(map[string]any, len(object))}
		for property, value := range object {
			if property == "@id" || property == "@type" {
				continue
			}
			e.Props[property] = normalizeValue(property, value, k.keys)
		}
		elements = append(elements, e)
	}
	return elements
}

func (k *ourKeyer) keyOf(id string) string {
	if key, ok := k.keys[id]; ok {
		return key
	}
	object := k.byID[id]
	if object == nil || k.visiting[id] {
		return ""
	}
	k.visiting[id] = true
	defer delete(k.visiting, id)
	key := k.compute(id, object)
	k.keys[id] = key
	return key
}

func (k *ourKeyer) compute(id string, object map[string]any) string {
	if name, _ := object["qualifiedName"].(string); name != "" && !positional(name) {
		return canonicalKey(name)
	}
	typ, _ := object["@type"].(string)
	ownerID := holderID(object)
	if ownerID == "" {
		file := k.fileOf(id)
		slot := file + "\x00" + typ
		ordinal := k.rootOrdinal[slot]
		k.rootOrdinal[slot]++
		return "/" + file + "/" + typ + "#" + fmt.Sprint(ordinal)
	}
	ownerKey := k.keyOf(ownerID)
	owner := k.byID[ownerID]
	if ownerKey == "" || owner == nil {
		return ""
	}
	// A relationship its owner holds through a membership (a connector) is an owned element of it.
	var siblings []string
	if isRelationship(object) {
		siblings = refIDs(owner["ownedRelationship"])
	} else {
		siblings = k.ownedElements(owner)
	}
	index := 0
	for _, sibling := range siblings {
		if sibling == id {
			return ownerKey + "/" + typ + "[" + fmt.Sprint(index) + "]"
		}
		if other := k.byID[sibling]; other != nil {
			if otherType, _ := other["@type"].(string); otherType == typ {
				index++
			}
		}
	}
	return ""
}

// positional reports a qualified name the writer spells for an unnamed element
// from its position (Demo::@1, Legacy::@4::@trigger); the metamodel derives no
// qualifiedName for such an element, so it is keyed structurally like the pilot's.
func positional(name string) bool {
	for _, segment := range strings.Split(name, "::") {
		if strings.HasPrefix(segment, "@") {
			return true
		}
	}
	return false
}

// ownedElements lists an owner's owned elements in order: the stated
// ownedElement when the writer emits it, else each owned relationship's owned
// related elements in relationship order, which is how the metamodel derives it.
func (k *ourKeyer) ownedElements(owner map[string]any) []string {
	if stated := refIDs(owner["ownedElement"]); len(stated) > 0 {
		return stated
	}
	var owned []string
	for _, relationship := range refIDs(owner["ownedRelationship"]) {
		if object := k.byID[relationship]; object != nil {
			owned = append(owned, refIDs(object["ownedRelatedElement"])...)
		}
	}
	return owned
}

// fileOf is the document stated up an element's owner chain; an ownerless top that
// states none takes its members' (the writer's root Namespace) or its referrer's.
func (k *ourKeyer) fileOf(id string) string {
	if file, ok := k.files[id]; ok {
		return file
	}
	file := k.soleFile
	for current, depth := id, 0; current != "" && depth < 1<<16; depth++ {
		object := k.byID[current]
		if object == nil {
			break
		}
		if stated := statedDocument(object); stated != "" {
			file = stated
			break
		}
		owner := holderID(object)
		if owner == "" {
			for _, member := range k.ownedElements(object) {
				if stated := statedDocument(k.byID[member]); stated != "" {
					file = stated
					break
				}
			}
			if file == "" {
				file = k.adoptedFile(current)
			}
			break
		}
		current = owner
	}
	// A file found while another tree's filing is pending may still be
	// adopted by it, so only a settled answer is kept.
	if file != "" || len(k.filing) == 0 {
		k.files[id] = file
	}
	return file
}

// adoptedFile is the file of the first element outside an ownerless tree that refers
// to its top; the tree's own members are passed over, as is a tree already being filed.
func (k *ourKeyer) adoptedFile(top string) string {
	if k.filing[top] {
		return ""
	}
	k.filing[top] = true
	defer delete(k.filing, top)
	for _, referrer := range k.referrers[top] {
		if k.topOf(referrer) == top {
			continue
		}
		if file := k.fileOf(referrer); file != "" {
			return file
		}
	}
	return ""
}

// topOf is the ownerless element an element's owner chain ends at.
func (k *ourKeyer) topOf(id string) string {
	for depth := 0; depth < 1<<16; depth++ {
		object := k.byID[id]
		if object == nil {
			return id
		}
		owner := holderID(object)
		if owner == "" {
			return id
		}
		id = owner
	}
	return id
}

// holderID is the element an element is keyed and filed under: its owner, or for a relationship owned
// directly, which has none (KerML 8.3.2.1 deriveElementOwner), its owningRelatedElement, as the pilot's keys.
func holderID(object map[string]any) string {
	if owner := refID(object["owner"]); owner != "" {
		return owner
	}
	if isRelationship(object) {
		return refID(object["owningRelatedElement"])
	}
	return ""
}

// statedDocument is the document an element names (sysx:sourceDocument), if any.
func statedDocument(object map[string]any) string {
	stated, _ := object["sysx:sourceDocument"].(string)
	return stated
}

// isRelationship recognizes a relationship element by the properties only the
// Relationship metaclass carries.
func isRelationship(object map[string]any) bool {
	for _, property := range []string{"relatedElement", "owningRelatedElement", "ownedRelatedElement", "source", "target"} {
		if _, ok := object[property]; ok {
			return true
		}
	}
	return false
}
