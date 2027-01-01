package bir

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/birschema"
)

// sampleModel is the sample action and the sample machine as two behaviors of one model,
// with a behavior that failed to lower and the shape of the element they name.
func sampleModel() *Model {
	action, machine := sampleAction(), sampleMachine()
	return &Model{
		Version:     ModelVersion,
		Elements:    action.Elements,
		Scopes:      action.Scopes,
		Expressions: action.Expressions,
		Flows:       action.Flows,
		Shapes: []Shape{{Element: 1, Features: []ShapeFeature{{
			Name:           "x",
			Element:        1,
			Owner:          1,
			Multiplicity:   Range{Lower: Bound{Value: 1, Known: true}, Upper: Bound{Infinite: true, Known: true}},
			Value:          &ExprRef{Table: 1, ID: 3},
			ValueElement:   1,
			ValueScope:     1,
			ValueIsDefault: true,
			Unique:         true,
		}}}},
		Relations: []Relations{{
			Element:     1,
			Owner:       1,
			Specializes: []ElementRef{1},
			References:  1,
			Redefines:   []ElementRef{1},
			Members:     []Member{{Name: "x", Element: 1}, {Name: "y"}},
		}},
		Traits: []Traits{{
			Element: 1, Direction: "in", Abstract: true, Held: true, LiteralOf: 1, VariantOf: 1,
			LiteralValue: &ExprRef{Table: 1, ID: 3}, LiteralScope: 1,
			Literals: []ElementRef{1}, Variants: []ElementRef{1}, Types: []ElementRef{1}, Unions: []ElementRef{1},
		}},
		Connectors: []Connector{{Element: 1, Scope: 1, Ends: []End{
			{Name: "source", Named: true, Feature: 1, Declared: 1, Attachment: &ExprRef{Table: 1, ID: 1}},
			{Attachment: &ExprRef{Table: 1, ID: 1}, Index: &ExprRef{Table: 1, ID: 1}, Selection: &ExprRef{Table: 1, ID: 1}},
		}}},
		Metadata: []Metadata{{Element: 1, Annotations: []Annotation{
			{Type: 1, Owned: true, Values: []AnnotationValue{
				{Feature: "x", Value: &ExprRef{Table: 1, ID: 1}, Scope: 1},
				{Feature: "y", Nested: []AnnotationValue{{Feature: "z"}}},
			}},
			{Type: 1, About: true},
		}}},
		Units: []Unit{
			{Element: 1, Kind: KindAction, Root: 1},
			{Element: 1, Kind: KindStateMachine, Machine: machine.Machine},
			{Element: 1, Kind: KindStateMachine, Invalid: "no initial state"},
		},
	}
}

func TestModelRoundTripsThroughDecode(t *testing.T) {
	form, err := EncodeModel(sampleModel())
	if err != nil {
		t.Fatal(err)
	}
	if err := birschema.ValidateModel(form); err != nil {
		t.Errorf("the published schema refuses the model: %v", err)
	}
	decoded, err := DecodeModel(form)
	if err != nil {
		t.Fatal(err)
	}
	again, err := EncodeModel(decoded)
	if err != nil || !bytes.Equal(form, again) {
		t.Errorf("the decoded model encodes differently (%v)", err)
	}
	if _, err := Decode(form); err == nil {
		t.Error("a model's form decoded as one artifact")
	}
	empty, err := EncodeModel(&Model{Version: ModelVersion})
	if err != nil {
		t.Fatalf("a model of no behavior: %v", err)
	}
	for _, table := range []string{`"elements": []`, `"shapes": []`, `"relations": []`, `"behaviors": []`} {
		if !strings.Contains(string(empty), table) {
			t.Errorf("a model of no behavior leaves out %s", table)
		}
	}
	if err := birschema.ValidateModel(empty); err != nil {
		t.Errorf("the published schema refuses a model of no behavior: %v", err)
	}
}

func TestValidateModelRefusesWhatItCannotRun(t *testing.T) {
	var refErr *RefError
	var versionErr *VersionError
	cases := []struct {
		name   string
		change func(*Model)
		ref    bool
	}{
		{"an action with a machine", func(m *Model) { m.Units[0].Machine = &Machine{} }, false},
		{"a machine with a root", func(m *Model) { m.Units[1].Root = 1 }, false},
		{"a behavior of no kind", func(m *Model) { m.Units[0].Kind = "" }, false},
		{"an invalid behavior with a flow", func(m *Model) { m.Units[2].Root = 1 }, false},
		{"an invalid behavior of no kind", func(m *Model) { m.Units[2].Kind = "calculation" }, false},
		{"two records relating one element", func(m *Model) { m.Relations = []Relations{{Element: 1}, {Element: 1}} }, false},
		{"a member of no name", func(m *Model) { m.Relations = []Relations{{Element: 1, Members: []Member{{Element: 1}}}} }, false},
		{"two members under one name", func(m *Model) {
			m.Relations = []Relations{{Element: 1, Members: []Member{{Name: "x", Element: 1}, {Name: "x"}}}}
		}, false},
		{"a relation to no element", func(m *Model) {
			m.Relations = []Relations{{Element: 1, Specializes: []ElementRef{ElementRef(len(m.Elements) + 1)}}}
		}, true},
		{"a member that is no element", func(m *Model) {
			m.Relations = []Relations{{Element: 1, Members: []Member{{Name: "x", Element: ElementRef(len(m.Elements) + 1)}}}}
		}, true},
		{"relations of no element", func(m *Model) { m.Relations = []Relations{{}} }, true},
		{"two records classifying one element", func(m *Model) {
			m.Traits = []Traits{{Element: 1, Abstract: true}, {Element: 1, End: true}}
		}, false},
		{"traits that state nothing", func(m *Model) { m.Traits = []Traits{{Element: 1}} }, false},
		{"traits that state lists of nothing", func(m *Model) {
			m.Traits = []Traits{{Element: 1, Literals: []ElementRef{}, Variants: []ElementRef{}, Types: []ElementRef{}, Unions: []ElementRef{}}}
		}, false},
		{"a literal's value of no literal", func(m *Model) {
			m.Traits = []Traits{{Element: 1, LiteralValue: &ExprRef{Table: 1, ID: 1}, LiteralScope: 1}}
		}, false},
		{"a literal's value read in no scope", func(m *Model) {
			m.Traits = []Traits{{Element: 1, LiteralOf: 1, LiteralValue: &ExprRef{Table: 1, ID: 1}}}
		}, false},
		{"a literal that names no element", func(m *Model) {
			m.Traits = []Traits{{Element: 1, Literals: []ElementRef{0}}}
		}, true},
		{"a variant outside the elements", func(m *Model) {
			m.Traits = []Traits{{Element: 1, Variants: []ElementRef{ElementRef(len(m.Elements) + 1)}}}
		}, true},
		{"two records stating the ends of one element", func(m *Model) {
			m.Connectors = []Connector{{Element: 1, Ends: []End{{}}}, {Element: 1, Ends: []End{{}}}}
		}, false},
		{"a connector of no end", func(m *Model) { m.Connectors = []Connector{{Element: 1}} }, false},
		{"an end with a name that is not named", func(m *Model) {
			m.Connectors = []Connector{{Element: 1, Ends: []End{{Name: "source"}}}}
		}, false},
		{"an indexed end with no selection", func(m *Model) {
			m.Connectors = []Connector{{Element: 1, Ends: []End{{Attachment: &ExprRef{Table: 1, ID: 1}, Index: &ExprRef{Table: 1, ID: 1}}}}}
		}, false},
		{"an end feature outside the elements", func(m *Model) {
			m.Connectors = []Connector{{Element: 1, Ends: []End{{Feature: ElementRef(len(m.Elements) + 1)}}}}
		}, true},
		{"an end read outside the expressions", func(m *Model) {
			m.Connectors = []Connector{{Element: 1, Ends: []End{{Attachment: &ExprRef{Table: uint32(len(m.Expressions) + 1), ID: 1}}}}}
		}, true},
		{"two records stating the metadata of one element", func(m *Model) {
			m.Metadata = append(m.Metadata, Metadata{Element: 1, Annotations: []Annotation{{Type: 1}}})
		}, false},
		{"metadata of no annotation", func(m *Model) { m.Metadata = []Metadata{{Element: 1}} }, false},
		{"a bound value of no feature", func(m *Model) { m.Metadata[0].Annotations[0].Values[1].Nested[0].Feature = "" }, false},
		{"a bound value of no scope", func(m *Model) { m.Metadata[0].Annotations[0].Values[0].Scope = 0 }, false},
		{"a value's scope of no bound value", func(m *Model) { m.Metadata[0].Annotations[0].Values[1].Scope = 1 }, false},
		{"metadata of no element", func(m *Model) { m.Metadata[0].Element = 0 }, true},
		{"an annotation of no type", func(m *Model) { m.Metadata[0].Annotations[1].Type = 0 }, true},
		{"a bound value outside the expressions", func(m *Model) {
			m.Metadata[0].Annotations[0].Values[0].Value = &ExprRef{Table: uint32(len(m.Expressions) + 1), ID: 1}
		}, true},
		{"ends of no element", func(m *Model) { m.Connectors = []Connector{{Ends: []End{{}}}} }, true},
		{"traits of no element", func(m *Model) { m.Traits = []Traits{{Abstract: true}} }, true},
		{"an operator of no value", func(m *Model) { m.Shapes[0].Features[0].Value = nil }, false},
		{"a value's scope of no value", func(m *Model) {
			f := &m.Shapes[0].Features[0]
			f.Value, f.ValueIsDefault, f.ValueElement = nil, false, 0
		}, false},
		{"a behavior of no element", func(m *Model) { m.Units[0].Element = 0 }, true},
		{"a shape of no element", func(m *Model) { m.Shapes[0].Element = 0 }, true},
		{"a shape of an element past the table", func(m *Model) { m.Shapes[0].Element = 9 }, true},
		{"a feature typed past the table", func(m *Model) { m.Shapes[0].Features[0].Type = 9 }, true},
		{"a value in no table", func(m *Model) { m.Shapes[0].Features[0].Value.Table = 9 }, true},
		{"a root past the flows", func(m *Model) { m.Units[0].Root = 9 }, true},
		{"a state past its own machine's", func(m *Model) { m.Units[1].Machine.Initial = 9 }, true},
		{"a state past its own machine's, in a state's record", func(m *Model) {
			m.Units[1].Machine.States[0].RunToCompletion = &RunToCompletion{Scope: 3}
		}, true},
	}
	for _, c := range cases {
		m := sampleModel()
		c.change(m)
		err := ValidateModel(m)
		if err == nil {
			t.Errorf("%s: validated", c.name)
			continue
		}
		if c.ref != errors.As(err, &refErr) {
			t.Errorf("%s: %v", c.name, err)
		}
		if _, err := EncodeModel(m); err == nil {
			t.Errorf("%s: encoded", c.name)
		}
	}
	m := sampleModel()
	m.Version = Version
	if err := ValidateModel(m); !errors.As(err, &versionErr) || versionErr.Got != Version || versionErr.Want != ModelVersion {
		t.Errorf("version %d: %v", Version, err)
	}
	if err := ValidateModel(nil); !errors.Is(err, ErrMalformed) {
		t.Errorf("no model: %v", err)
	}
	if _, err := DecodeModel(fmt.Appendf(nil, `{"version": %d}`, Version)); !errors.As(err, &versionErr) || versionErr.Got != Version || versionErr.Want != ModelVersion {
		t.Errorf("decode of version %d: %v", Version, err)
	}
	if _, err := DecodeModel(fmt.Appendf(nil, `{"version": %d, "Elements": []}`, ModelVersion)); !errors.Is(err, ErrMalformed) {
		t.Errorf("a member spelled in another case: %v", err)
	}
}
