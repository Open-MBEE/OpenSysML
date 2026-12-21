package bir

// Reader answers questions of a model's elements from its tables alone.
type Reader struct {
	model     *Model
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

// Shape is what an object of element holds; nil for an element whose objects hold nothing.
func (r *Reader) Shape(element ElementRef) *Shape { return r.shapes[element] }

// Relations is how element stands to the others; nil for one that is no type or feature.
func (r *Reader) Relations(element ElementRef) *Relations { return r.relations[element] }

// Traits is what element is declared or classified as; the zero record for an element
// the model states none for.
func (r *Reader) Traits(element ElementRef) Traits {
	if rec := r.traits[element]; rec != nil {
		return *rec
	}
	return Traits{Element: element}
}

// Metadata is the annotations of element, those stated about it included, in the order
// `.metadata` reads them; none for an element nothing annotates.
func (r *Reader) Metadata(element ElementRef) []Annotation {
	if rec := r.metadata[element]; rec != nil {
		return rec.Annotations
	}
	return nil
}

// Connector is the ends an object of element attaches; nil for an element that is no
// connector usage.
func (r *Reader) Connector(element ElementRef) *Connector {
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
		rec := r.relations[e]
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
	if stated, ok := r.members[element][name]; ok {
		return stated, stated != 0
	}
	rec := r.relations[element]
	if rec == nil || asking[element] {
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
	if rec := r.relations[element]; rec != nil {
		return rec.Specializes
	}
	return nil
}
