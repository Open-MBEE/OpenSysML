package bir

import (
	"fmt"
	"reflect"
)

const libraryElementBit ElementRef = 1 << 31

// LibraryElementRef names the 1-based entry in a model's library table.
func LibraryElementRef(index uint32) ElementRef { return libraryElementBit | ElementRef(index) }

// LibraryIndex is the index in the library table, if ref names that table.
func (ref ElementRef) LibraryIndex() (uint32, bool) {
	return uint32(ref &^ libraryElementBit), ref&libraryElementBit != 0
}

// SnapshotMismatchError reports a missing or different library snapshot.
type SnapshotMismatchError struct {
	Want, Got string
}

func (e *SnapshotMismatchError) Error() string {
	return fmt.Sprintf("behavior IR: library snapshot %q required, got %q", e.Want, e.Got)
}

// UnknownLibraryElementError reports an identity the matching snapshot does not have.
type UnknownLibraryElementError struct {
	Snapshot, ID string
}

func (e *UnknownLibraryElementError) Error() string {
	return fmt.Sprintf("behavior IR: library snapshot %q has no element %q", e.Snapshot, e.ID)
}

// LibrarySnapshot is an immutable library-only closure and its stable element identities.
type LibrarySnapshot struct {
	digest string
	refs   map[string]ElementRef
	reader *Reader
}

// Digest names the snapshot on the wire.
func (s *LibrarySnapshot) Digest() string { return s.digest }

// BindLibrary resolves a model's library references before it is read.
func (m *Model) BindLibrary(snapshot *LibrarySnapshot) error {
	if err := snapshot.check(m.Library); err != nil {
		return err
	}
	m.snapshot = snapshot
	return nil
}

// ResolvedLibrary is the snapshot associated with this model, or nil for a local form.
func (m *Model) ResolvedLibrary() *LibrarySnapshot { return m.snapshot }

// NewLibrarySnapshot associates identities, in element table order, with a library-only closure.
// Its caller must not change the closure afterwards; an empty identity leaves an element unnamed.
func NewLibrarySnapshot(digest string, model *Model, ids []string) (*LibrarySnapshot, error) {
	if digest == "" || model == nil || model.Library != nil || len(ids) != len(model.Elements) {
		return nil, fmt.Errorf("%w: invalid library snapshot", ErrMalformed)
	}
	if err := ValidateModel(model); err != nil {
		return nil, err
	}
	s := &LibrarySnapshot{digest: digest, refs: make(map[string]ElementRef, len(ids))}
	for i, id := range ids {
		if id == "" {
			continue
		}
		if s.refs[id] != 0 {
			return nil, fmt.Errorf("%w: repeated library identity %q", ErrMalformed, id)
		}
		s.refs[id] = ElementRef(i + 1) // #nosec G115 -- element table index
	}
	s.reader = NewReader(model)
	return s, nil
}

func (s *LibrarySnapshot) check(refs *LibraryRefs) error {
	if refs == nil {
		return nil
	}
	if s == nil {
		return &SnapshotMismatchError{Want: refs.Snapshot}
	}
	if s.digest != refs.Snapshot {
		return &SnapshotMismatchError{Want: refs.Snapshot, Got: s.digest}
	}
	if uint64(len(refs.Elements))+uint64(len(s.reader.model.Elements)) >= uint64(libraryElementBit) {
		return fmt.Errorf("%w: library element table is too large", ErrMalformed)
	}
	for _, id := range refs.Elements {
		if s.refs[id] == 0 {
			return &UnknownLibraryElementError{Snapshot: s.digest, ID: id}
		}
	}
	return nil
}

func (r *Reader) libraryElement(ref ElementRef) (ElementRef, bool) {
	index, external := ref.LibraryIndex()
	if !external || r.model.snapshot == nil || r.model.Library == nil || index == 0 {
		return 0, external
	}
	if uint64(index) <= uint64(len(r.library)) {
		return r.library[index-1], true
	}
	ref = ElementRef(uint64(index) - uint64(len(r.library))) // #nosec G115 -- index minus table length
	if uint64(ref) > uint64(len(r.model.snapshot.reader.model.Elements)) {
		return 0, true
	}
	return ref, true
}

func (r *Reader) fromLibrary(ref ElementRef) ElementRef {
	if ref == 0 {
		return 0
	}
	if explicit := r.explicit[ref]; explicit != 0 {
		return explicit
	}
	return LibraryElementRef(uint32(len(r.library)) + uint32(ref)) // #nosec G115 -- library index
}

func remapLibraryRecord[T any](r *Reader, rec *T) *T {
	if rec == nil {
		return nil
	}
	out := new(T)
	r.remapLibraryValue(reflect.ValueOf(out).Elem(), reflect.ValueOf(rec).Elem())
	return out
}

func (r *Reader) remapLibraryValue(out, in reflect.Value) {
	switch in.Type() {
	case typeElementRef:
		out.SetUint(uint64(r.fromLibrary(ElementRef(in.Uint())))) // #nosec G115 -- ElementRef is uint32
		return
	case typeScopeRef, typeFlowRef:
		if in.Uint() != 0 {
			out.SetUint(in.Uint() | uint64(libraryElementBit))
		}
		return
	case reflect.TypeFor[ExprRef]():
		ref := in.Interface().(ExprRef)
		ref.Table |= uint32(libraryElementBit)
		out.Set(reflect.ValueOf(ref))
		return
	}
	switch in.Kind() {
	case reflect.Struct:
		for i := range in.NumField() {
			r.remapLibraryValue(out.Field(i), in.Field(i))
		}
	case reflect.Slice:
		if !in.IsNil() {
			out.Set(reflect.MakeSlice(in.Type(), in.Len(), in.Len()))
			for i := range in.Len() {
				r.remapLibraryValue(out.Index(i), in.Index(i))
			}
		}
	case reflect.Pointer:
		if !in.IsNil() {
			out.Set(reflect.New(in.Type().Elem()))
			r.remapLibraryValue(out.Elem(), in.Elem())
		}
	default:
		out.Set(in)
	}
}
