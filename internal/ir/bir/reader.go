package bir

// Reader answers questions from the model and its resolved library snapshot.
type Reader struct {
	model     *Model
	library   []ElementRef
	explicit  map[ElementRef]ElementRef
	shapes    map[ElementRef]*Shape
	relations map[ElementRef]*Relations
	traits    map[ElementRef]*Traits
	ends      map[ElementRef]*Connector
	metadata  map[ElementRef]*Metadata
	members   map[ElementRef]map[string]ElementRef
}

// NewReader indexes model, which it reads and does not change.
func NewReader(model *Model) *Reader {
	r := &Reader{
		model:     model,
		shapes:    make(map[ElementRef]*Shape, len(model.Shapes)),
		relations: make(map[ElementRef]*Relations, len(model.Relations)),
		traits:    make(map[ElementRef]*Traits, len(model.Traits)),
		ends:      make(map[ElementRef]*Connector, len(model.Connectors)),
		metadata:  make(map[ElementRef]*Metadata, len(model.Metadata)),
		members:   make(map[ElementRef]map[string]ElementRef, len(model.Relations)),
	}
	if model.snapshot != nil && model.Library != nil {
		r.library = make([]ElementRef, len(model.Library.Elements))
		r.explicit = make(map[ElementRef]ElementRef, len(r.library))
		for i, id := range model.Library.Elements {
			ref := model.snapshot.refs[id]
			r.library[i] = ref
			r.explicit[ref] = LibraryElementRef(uint32(i + 1)) // #nosec G115 -- library index
		}
	}
	for i := range model.Shapes {
		r.shapes[model.Shapes[i].Element] = &model.Shapes[i]
	}
	for i := range model.Connectors {
		r.ends[model.Connectors[i].Element] = &model.Connectors[i]
	}
	for i := range model.Metadata {
		r.metadata[model.Metadata[i].Element] = &model.Metadata[i]
	}
	for i := range model.Traits {
		r.traits[model.Traits[i].Element] = &model.Traits[i]
	}
	for i := range model.Relations {
		rec := &model.Relations[i]
		r.relations[rec.Element] = rec
		if len(rec.Members) == 0 {
			continue
		}
		named := make(map[string]ElementRef, len(rec.Members))
		for _, m := range rec.Members {
			named[m.Name] = m.Element
		}
		r.members[rec.Element] = named
	}
	return r
}

// Element is the declaration record named by ref, or nil if it names none.
func (r *Reader) Element(ref ElementRef) *Element {
	if source, external := r.libraryElement(ref); external {
		if source == 0 {
			return nil
		}
		return r.model.snapshot.reader.Element(source)
	}
	if ref == 0 || uint64(ref) > uint64(len(r.model.Elements)) {
		return nil
	}
	return &r.model.Elements[ref-1]
}

// LibraryRef is the reader's reference for a stable library identity, or zero if absent.
func (r *Reader) LibraryRef(id string) ElementRef {
	if r.model.snapshot == nil {
		return 0
	}
	return r.fromLibrary(r.model.snapshot.refs[id])
}

// Scope is the scope record named by ref, or nil if it names none.
func (r *Reader) Scope(ref ScopeRef) *Scope {
	if ref&ScopeRef(libraryElementBit) != 0 && r.model.snapshot != nil {
		source := r.model.snapshot.reader.Scope(ref &^ ScopeRef(libraryElementBit))
		return remapLibraryRecord(r, source)
	}
	if ref == 0 || uint64(ref) > uint64(len(r.model.Scopes)) {
		return nil
	}
	return &r.model.Scopes[ref-1]
}

// Expression is the expression record named by ref, or nil if it names none.
func (r *Reader) Expression(ref ExprRef) *Expr {
	if ref.Table&uint32(libraryElementBit) != 0 && r.model.snapshot != nil {
		ref.Table &^= uint32(libraryElementBit)
		return remapLibraryRecord(r, r.model.snapshot.reader.Expression(ref))
	}
	if ref.Table == 0 || uint64(ref.Table) > uint64(len(r.model.Expressions)) {
		return nil
	}
	table := r.model.Expressions[ref.Table-1]
	if ref.ID == 0 || uint64(ref.ID) > uint64(len(table)) {
		return nil
	}
	return &table[ref.ID-1]
}

// Shape is what an object of element holds; nil for an element whose objects hold nothing.
func (r *Reader) Shape(element ElementRef) *Shape {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		return remapLibraryRecord(r, r.model.snapshot.reader.Shape(ref))
	}
	return r.shapes[element]
}

// Relations is how element stands to the others; nil for one that is no type or feature.
func (r *Reader) Relations(element ElementRef) *Relations {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		return remapLibraryRecord(r, r.model.snapshot.reader.Relations(ref))
	}
	return r.relations[element]
}

// Traits is what element is declared or classified as; the zero record for an element
// the model states none for.
func (r *Reader) Traits(element ElementRef) Traits {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		rec := r.model.snapshot.reader.Traits(ref)
		return *remapLibraryRecord(r, &rec)
	}
	if rec := r.traits[element]; rec != nil {
		return *rec
	}
	return Traits{Element: element}
}

// Metadata is the annotations of element, those stated about it included, in the order
// `.metadata` reads them; none for an element nothing annotates.
func (r *Reader) Metadata(element ElementRef) []Annotation {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		if rec := remapLibraryRecord(r, r.model.snapshot.reader.metadata[ref]); rec != nil {
			return rec.Annotations
		}
	}
	if rec := r.metadata[element]; rec != nil {
		return rec.Annotations
	}
	return nil
}

// Connector is the ends an object of element attaches; nil for an element that is no
// connector usage.
func (r *Reader) Connector(element ElementRef) *Connector {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		return remapLibraryRecord(r, r.model.snapshot.reader.Connector(ref))
	}
	return r.ends[element]
}

// Supertypes is every element that element specializes, directly or through its
// generals: breadth first over each one's direct generals in order, each once, element
// itself left out.
func (r *Reader) Supertypes(element ElementRef) []ElementRef {
	var out []ElementRef
	seen := map[ElementRef]bool{element: true}
	queue := r.specializes(element)
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		if seen[cur] {
			continue
		}
		seen[cur] = true
		out = append(out, cur)
		queue = append(queue, r.specializes(cur)...)
	}
	return out
}

// Conforms reports whether element is general or specializes it.
func (r *Reader) Conforms(element, general ElementRef) bool {
	if element == general {
		return true
	}
	for _, super := range r.Supertypes(element) {
		if super == general {
			return true
		}
	}
	return false
}

// Redefined is every feature that element redefines, itself or through the features it
// redefines: depth first over each one's own in order, each once, element itself left out.
func (r *Reader) Redefined(element ElementRef) []ElementRef {
	var out []ElementRef
	seen := map[ElementRef]bool{element: true}
	var visit func(ElementRef)
	visit = func(e ElementRef) {
		rec := r.Relations(e)
		if rec == nil {
			return
		}
		for _, target := range rec.Redefines {
			if seen[target] {
				continue
			}
			seen[target] = true
			out = append(out, target)
			visit(target)
		}
	}
	visit(element)
	return out
}

// Member is the member element has under name: the one its record states, else the one
// of the first of its generals in order, and then of the feature it references, to have one.
func (r *Reader) Member(element ElementRef, name string) (ElementRef, bool) {
	return r.member(element, name, map[ElementRef]bool{})
}

func (r *Reader) member(element ElementRef, name string, asking map[ElementRef]bool) (ElementRef, bool) {
	if ref, external := r.libraryElement(element); external && ref != 0 {
		found, ok := r.model.snapshot.reader.Member(ref, name)
		return r.fromLibrary(found), ok
	}
	if stated, ok := r.members[element][name]; ok {
		return stated, stated != 0
	}
	rec := r.relations[element]
	if rec == nil || rec.CompleteMembers || asking[element] {
		return 0, false
	}
	asking[element] = true
	defer delete(asking, element)
	for _, general := range rec.Specializes {
		if found, ok := r.member(general, name, asking); ok {
			return found, true
		}
	}
	if rec.References != 0 {
		return r.member(rec.References, name, asking)
	}
	return 0, false
}

func (r *Reader) specializes(element ElementRef) []ElementRef {
	if source, external := r.libraryElement(element); external && source != 0 {
		refs := r.model.snapshot.reader.specializes(source)
		out := make([]ElementRef, len(refs))
		for i, ref := range refs {
			out[i] = r.fromLibrary(ref)
		}
		return out
	}
	if rec := r.relations[element]; rec != nil {
		return rec.Specializes
	}
	return nil
}
