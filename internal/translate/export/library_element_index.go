package export

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// LibraryElementIndexName is the generated file BuildLibraryElementIndex's bytes are
// committed as, beside this package (`make stdlib-element-ids`); never edited by hand.
const LibraryElementIndexName = "stdlib.elementids"

const (
	libraryElementIndexMagic   = "OSYSMLEID"
	libraryElementIndexVersion = 2
	uuidSize                   = 16
	// An element record is an id and the number of its document; a relationship or declaration
	// record is the document's number, the span its notation is written at, and its id.
	libraryElementRecord      = uuidSize + 2
	libraryRelationshipRecord = 2 + 4 + 4 + uuidSize
	libraryDeclarationRecord  = libraryRelationshipRecord
)

// libraryElementIndex names, for the library it was generated from, the document writing each
// element id no catalog derives, the id of each relationship a declaration's notation writes,
// and the id of each declaration among those elements.
type libraryElementIndex struct {
	documents     []string
	numbers       map[string]uint16
	elements      []byte
	relationships []byte
	declarations  []byte
}

// BuildLibraryElementIndex converts every document of src and returns the index of the
// element ids its forms write: a function of the files and of how ids are minted.
func BuildLibraryElementIndex(ctx context.Context, src libs.Source) ([]byte, error) {
	base, published := libs.FrozenLibraryFrom(src)
	index := newLibraryIndex(base, published, nil)
	documents := published.List()
	if len(documents) > 1<<16 {
		return nil, fmt.Errorf("library of %d documents: the index numbers at most %d", len(documents), 1<<16)
	}
	elements := make([][]byte, len(documents))
	relationships := make([][]byte, len(documents))
	declarations := make([][]byte, len(documents))
	failures := make([]error, len(documents))
	next := make(chan int)
	var workers sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		workers.Go(func() {
			for number := range next {
				if failures[number] = ctx.Err(); failures[number] == nil {
					elements[number], relationships[number], declarations[number], failures[number] = index.documentIndexRecords(documents[number], uint16(number)) // #nosec G115 -- the count was held to 1<<16 above
				}
			}
		})
	}
	for number := range documents {
		next <- number
	}
	close(next)
	workers.Wait()
	if err := errors.Join(failures...); err != nil {
		return nil, err
	}
	out := []byte(libraryElementIndexMagic)
	out = binary.AppendUvarint(out, libraryElementIndexVersion)
	out = append(out, libraryDigest(published)...)
	out = binary.AppendUvarint(out, uint64(len(documents)))
	for _, doc := range documents {
		out = binary.AppendUvarint(out, uint64(len(doc)))
		out = append(out, doc...)
	}
	for _, table := range []struct {
		records [][]byte
		size    int
		key     int
	}{
		{elements, libraryElementRecord, uuidSize},
		{relationships, libraryRelationshipRecord, libraryRelationshipRecord - uuidSize},
		{declarations, libraryDeclarationRecord, libraryDeclarationRecord - uuidSize},
	} {
		sorted, err := sortedRecords(bytes.Join(table.records, nil), table.size, table.key)
		if err != nil {
			return nil, err
		}
		out = binary.AppendUvarint(out, uint64(len(sorted)/table.size)) // #nosec G115 -- a count is never negative
		out = append(out, sorted...)
	}
	return out, nil
}

// documentIndexRecords is the records of one library document: an element record for each id
// its form writes that elementDocument does not place, one for each written relationship,
// and one for each declaration among those elements.
func (index *libraryIndex) documentIndexRecords(doc string, number uint16) (elements, relationships, declarations []byte, err error) {
	form, err := index.documentElementForm(doc)
	if err != nil {
		return nil, nil, nil, err
	}
	unplaced := map[string]bool{}
	for _, element := range form.Elements() {
		if _, _, placed := index.elementDocument(element.ID); placed {
			continue
		}
		unplaced[element.ID] = true
		id, ok := uuidBytes(element.ID)
		if !ok {
			return nil, nil, nil, fmt.Errorf("library document %s writes %s %q, which is no UUID and no catalog places", doc, element.Metaclass, element.ID)
		}
		elements = append(elements, id[:]...)
		elements = binary.BigEndian.AppendUint16(elements, number)
	}
	file, root, err := index.parsedDocument(doc)
	if err != nil {
		return nil, nil, nil, err
	}
	res, encoders, err := modelEncodersOf([]ModelDocument{{File: file, Root: root}}, IDUUID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", doc, err)
	}
	ids, err := identityIDsOf(res, encoders, []bool{false})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("%s: %w", doc, err)
	}
	for key, written := range ids.relationshipBySpan {
		id, ok := uuidBytes(written)
		if !ok || key.doc != doc {
			continue
		}
		relationships = append(relationships, relationshipKey(number, key.span)...)
		relationships = append(relationships, id[:]...)
	}
	for key, written := range ids.bySpan {
		id, ok := uuidBytes(written)
		if !ok || key.doc != doc || !unplaced[written] {
			continue
		}
		declarations = append(declarations, relationshipKey(number, key.span)...)
		declarations = append(declarations, id[:]...)
	}
	return elements, relationships, declarations, nil
}

// relationshipKey keys a relationship or declaration record by its document's number and its
// notation's span.
func relationshipKey(number uint16, span source.Span) []byte {
	key := binary.BigEndian.AppendUint16(nil, number)
	// #nosec G115 -- a library file is far smaller than 2^32 bytes
	return binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(key, uint32(span.Offset)), uint32(span.Len))
}

// parsedDocument reads and parses one document of the index's library.
func (index *libraryIndex) parsedDocument(doc string) (*source.SourceFile, *ast.RootNamespace, error) {
	data, err := index.source.Read(doc)
	if err != nil {
		return nil, nil, fmt.Errorf("read the library document %s: %w", doc, err)
	}
	file := source.New(doc, data)
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		return nil, nil, fmt.Errorf("library document %s: %d syntax error(s)", doc, len(p.Diagnostics))
	}
	return file, root, nil
}

// sortedRecords orders fixed-size records by their bytes, refusing two that share their first
// keySize bytes: an id two documents write, or a span two relationships or declarations share.
func sortedRecords(records []byte, size, keySize int) ([]byte, error) {
	chunks := slices.Collect(slices.Chunk(records, size))
	slices.SortFunc(chunks, bytes.Compare)
	chunks = slices.CompactFunc(chunks, bytes.Equal)
	for i := 1; i < len(chunks); i++ {
		if bytes.Equal(chunks[i-1][:keySize], chunks[i][:keySize]) {
			return nil, fmt.Errorf("the library element index keys two records by %x", chunks[i][:keySize])
		}
	}
	return bytes.Join(chunks, nil), nil
}

// libraryDigest identifies a library by the names and bytes of its files.
func libraryDigest(src libs.Source) []byte {
	hash := sha256.New()
	for _, name := range src.List() {
		data, _ := src.Read(name)
		fmt.Fprintf(hash, "%d:%s%d:", len(name), name, len(data))
		hash.Write(data)
	}
	return hash.Sum(nil)
}

var errLibraryElementIndex = errors.New("malformed library element index")

// decodeLibraryElementIndex reads an index generated for the library src holds; nil for one
// generated from other files or in another format, which names none of that library's ids.
func decodeLibraryElementIndex(data []byte, src libs.Source) (*libraryElementIndex, error) {
	rest, ok := bytes.CutPrefix(data, []byte(libraryElementIndexMagic))
	if !ok {
		if len(data) == 0 {
			return nil, nil
		}
		return nil, errLibraryElementIndex
	}
	uvarint := func() (uint64, bool) {
		value, n := binary.Uvarint(rest)
		if n <= 0 {
			return 0, false
		}
		rest = rest[n:]
		return value, true
	}
	version, ok := uvarint()
	if !ok || len(rest) < sha256.Size {
		return nil, errLibraryElementIndex
	}
	digest := rest[:sha256.Size]
	rest = rest[sha256.Size:]
	if version != libraryElementIndexVersion || !bytes.Equal(digest, libraryDigest(src)) {
		return nil, nil
	}
	index := &libraryElementIndex{numbers: map[string]uint16{}}
	count, ok := uvarint()
	if !ok || count > 1<<16 {
		return nil, errLibraryElementIndex
	}
	for range count {
		size, ok := uvarint()
		if !ok || size > uint64(len(rest)) {
			return nil, errLibraryElementIndex
		}
		index.numbers[string(rest[:size])] = uint16(len(index.documents)) // #nosec G115 -- the count was held to 1<<16 above
		index.documents = append(index.documents, string(rest[:size]))
		rest = rest[size:]
	}
	for _, table := range []struct {
		records *[]byte
		size    uint64
	}{{&index.elements, libraryElementRecord}, {&index.relationships, libraryRelationshipRecord}, {&index.declarations, libraryDeclarationRecord}} {
		count, ok := uvarint()
		if !ok || count > uint64(len(rest))/table.size {
			return nil, errLibraryElementIndex
		}
		*table.records = rest[:count*table.size]
		rest = rest[count*table.size:]
	}
	if len(rest) != 0 {
		return nil, errLibraryElementIndex
	}
	return index, nil
}

// elementIndex is the generated index read for the index's library, nil when it has none.
func (index *libraryIndex) elementIndex() *libraryElementIndex {
	if index.elements == nil {
		return nil
	}
	return index.elements()
}

// document names the library document whose form writes the element id.
func (index *libraryElementIndex) document(id string) (string, bool) {
	key, ok := uuidBytes(id)
	if index == nil || !ok {
		return "", false
	}
	record, found := findRecord(index.elements, libraryElementRecord, key[:])
	if !found {
		return "", false
	}
	number := int(binary.BigEndian.Uint16(record[uuidSize:]))
	if number >= len(index.documents) {
		return "", false
	}
	return index.documents[number], true
}

// relationship is the id of the relationship element doc's notation writes at span.
func (index *libraryElementIndex) relationship(doc string, span source.Span) (string, bool) {
	if index == nil {
		return "", false
	}
	number, ok := index.numbers[doc]
	if !ok {
		return "", false
	}
	key := relationshipKey(number, span)
	record, found := findRecord(index.relationships, libraryRelationshipRecord, key)
	if !found {
		return "", false
	}
	return uuidString(record[len(key):]), true
}

// declaration is the id of the element doc's notation declares at span, among those no
// catalog derives.
func (index *libraryElementIndex) declaration(doc string, span source.Span) (string, bool) {
	if index == nil {
		return "", false
	}
	number, ok := index.numbers[doc]
	if !ok {
		return "", false
	}
	key := relationshipKey(number, span)
	record, found := findRecord(index.declarations, libraryDeclarationRecord, key)
	if !found {
		return "", false
	}
	return uuidString(record[len(key):]), true
}

// findRecord is the record of the sorted fixed-size records that opens with key.
func findRecord(records []byte, size int, key []byte) ([]byte, bool) {
	at, found := sort.Find(len(records)/size, func(i int) int {
		return bytes.Compare(key, records[i*size:i*size+len(key)])
	})
	if !found {
		return nil, false
	}
	return records[at*size : (at+1)*size], true
}

func uuidBytes(id string) ([uuidSize]byte, bool) {
	var out [uuidSize]byte
	if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
		return out, false
	}
	_, err := hex.Decode(out[:], []byte(strings.ReplaceAll(id, "-", "")))
	return out, err == nil
}

func uuidString(id []byte) string {
	text := hex.EncodeToString(id)
	return text[:8] + "-" + text[8:12] + "-" + text[12:16] + "-" + text[16:20] + "-" + text[20:]
}

// LibraryRelationshipID is the id the library document doc's own form writes for the
// relationship its notation states at span; none where the index names no such relationship.
func LibraryRelationshipID(doc string, span source.Span) (string, bool) {
	return (*Library)(nil).RelationshipID(doc, span)
}

// RelationshipID looks up a written relationship in this library's generated index.
func (index *libraryIndex) RelationshipID(doc string, span source.Span) (string, bool) {
	return index.orShared().elementIndex().relationship(doc, span)
}

// LibraryDeclarationID is the id the library document doc's own form writes for the element its
// notation declares at span, when no catalog derives it; none where the index names no such one.
func LibraryDeclarationID(doc string, span source.Span) (string, bool) {
	return (*Library)(nil).DeclarationID(doc, span)
}

// DeclarationID looks up a written declaration in this library's generated index.
func (index *libraryIndex) DeclarationID(doc string, span source.Span) (string, bool) {
	return index.orShared().elementIndex().declaration(doc, span)
}
