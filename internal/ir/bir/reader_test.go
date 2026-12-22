package bir

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

func TestReaderResolvesLibraryRecords(t *testing.T) {
	base := readerModel()
	base.Elements[3].Name = "base"
	base.Shapes = []Shape{{Element: 2, Features: []ShapeFeature{{Name: "x", Element: 4}}}}
	snapshot, err := NewLibrarySnapshot("snapshot", base, []string{"one", "two", "three", "four", "five", "six"})
	if err != nil {
		t.Fatal(err)
	}
	two, four := LibraryElementRef(1), LibraryElementRef(2)
	model := &Model{Version: ModelVersion, Elements: []Element{{Name: "local"}},
		Library:   &LibraryRefs{Snapshot: "snapshot", Elements: []string{"two", "four"}},
		Relations: []Relations{{Element: 1, Specializes: []ElementRef{two}}},
	}
	form, err := EncodeModel(model)
	if err != nil {
		t.Fatal(err)
	}
	if err := birschema.ValidateModel(form); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeModel(form, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EncodeModel(decoded)
	if err != nil || !bytes.Equal(form, again) {
		t.Fatalf("resolved form did not round-trip: %v", err)
	}
	reader := NewReader(decoded)
	if !reader.Conforms(1, four) || reader.Relations(two).Specializes[0] != four ||
		reader.Shape(two).Features[0].Element != four || reader.Element(four).Name != "base" {
		t.Fatal("reader did not resolve the external general or shape")
	}
	member, ok := reader.Member(1, "base")
	if !ok || member == 0 || reader.Element(member) != &base.Elements[5] {
		t.Fatalf("reader did not reach the inherited member: %d, %t", member, ok)
	}
	var mismatch *SnapshotMismatchError
	if _, err := DecodeModel(form); !errors.As(err, &mismatch) || mismatch.Want != "snapshot" {
		t.Errorf("missing snapshot: %v", err)
	}
	if _, err := DecodeModel(bytes.Replace(form, []byte(`"snapshot": "snapshot"`), []byte(`"snapshot": "other"`), 1), snapshot); !errors.As(err, &mismatch) || mismatch.Got != "snapshot" || mismatch.Want != "other" {
		t.Errorf("snapshot mismatch: %v", err)
	}
	var unknown *UnknownLibraryElementError
	if _, err := DecodeModel(bytes.Replace(form, []byte(`"four"`), []byte(`"unknown"`), 1), snapshot); !errors.As(err, &unknown) || unknown.ID != "unknown" {
		t.Errorf("unknown identity: %v", err)
	}
}

// readerModel relates five elements: 1 specializes 2 and 3, which both specialize 4; 5
// references 1 and redefines 3, which redefines 4.
func readerModel() *Model {
	return &Model{
		Version:    ModelVersion,
		Elements:   make([]Element, 6),
		Metadata:   []Metadata{{Element: 2, Annotations: []Annotation{{Type: 4, Owned: true}}}},
		Connectors: []Connector{{Element: 5, Ends: []End{{Name: "source", Named: true}, {Name: "target", Named: true}}}},
		Traits:     []Traits{{Element: 2, Abstract: true, Types: []ElementRef{4}}},
		Relations: []Relations{
			{Element: 1, Specializes: []ElementRef{2, 3}, Members: []Member{{Name: "own", Element: 6}, {Name: "hidden"}}},
			{Element: 2, Specializes: []ElementRef{4}, Members: []Member{{Name: "left", Element: 6}}},
			{Element: 3, Specializes: []ElementRef{4}, Redefines: []ElementRef{4}, Members: []Member{{Name: "left", Element: 5}, {Name: "hidden", Element: 6}}},
			{Element: 4, Specializes: []ElementRef{1}, Members: []Member{{Name: "base", Element: 6}}},
			{Element: 5, References: 1, Redefines: []ElementRef{3, 4}},
		},
	}
}

func TestReaderClosesWhatAnElementSpecializesAndRedefines(t *testing.T) {
	t.Parallel()
	r := NewReader(readerModel())
	// Breadth first, each general once, and not itself though 4 specializes it back.
	if got, want := r.Supertypes(1), []ElementRef{2, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("1 specializes %v, want %v", got, want)
	}
	if got := r.Supertypes(6); got != nil {
		t.Errorf("an element of no record specializes %v", got)
	}
	if !r.Conforms(1, 4) || !r.Conforms(1, 1) || r.Conforms(1, 5) {
		t.Error("1 conforms to itself and to 4, not to 5")
	}
	// Depth first: 3, what 3 redefines, then 4 again is not repeated.
	if got, want := r.Redefined(5), []ElementRef{3, 4}; !slices.Equal(got, want) {
		t.Errorf("5 redefines %v, want %v", got, want)
	}
}

func TestReaderFindsAMemberStatedOrInherited(t *testing.T) {
	t.Parallel()
	r := NewReader(readerModel())
	for _, tc := range []struct {
		element ElementRef
		name    string
		want    ElementRef
	}{
		{1, "own", 6},    // stated
		{1, "left", 6},   // the first general to have one
		{1, "base", 6},   // through a general's general
		{1, "hidden", 0}, // stated as none, though a general has one
		{1, "absent", 0}, // nobody has one; the cycle through 4 ends
		{5, "left", 6},   // through the feature it references
		{6, "own", 0},    // an element of no record
	} {
		got, ok := r.Member(tc.element, tc.name)
		if got != tc.want || ok != (tc.want != 0) {
			t.Errorf("%d has %d (%v) under %q, want %d", tc.element, got, ok, tc.name, tc.want)
		}
	}
	if r.Relations(5).References != 1 || r.Relations(6) != nil || r.Shape(1) != nil {
		t.Error("a record is read by its element")
	}
}

func TestReaderAnswersTheTraitsOfAnElement(t *testing.T) {
	t.Parallel()
	r := NewReader(readerModel())
	if got := r.Traits(2); !got.Abstract || !slices.Equal(got.Types, []ElementRef{4}) {
		t.Errorf("2 has the traits %+v, want abstract and typed by 4", got)
	}
	if got := r.Connector(5); got == nil || len(got.Ends) != 2 || got.Ends[1].Name != "target" {
		t.Errorf("5 attaches the ends %+v, want source and target", got)
	}
	if got := r.Metadata(2); len(got) != 1 || got[0].Type != 4 || !got[0].Owned {
		t.Errorf("2 has the metadata %+v, want one owned annotation of 4", got)
	}
	if got := r.Metadata(1); got != nil {
		t.Errorf("1, which nothing annotates, has the metadata %+v", got)
	}
	if got := r.Connector(1); got != nil {
		t.Errorf("1, no connector, attaches the ends %+v", got)
	}
	// An element the model states no trait of has none, and the record still names it.
	if got := r.Traits(1); !got.Empty() || got.Element != 1 {
		t.Errorf("1 has the traits %+v, want none", got)
	}
}
