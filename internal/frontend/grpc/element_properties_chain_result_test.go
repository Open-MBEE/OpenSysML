package grpc

import "testing"

// A feature chain expression instantiates the '.' operator function and its result has the
// target feature's types, its kind's when it is untyped (KerML 8.3.4.8.4).
func TestGetElementPropertiesTypesAFeatureChainExpression(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package Example {
		part def M { attribute id : ScalarValues::String; attribute n : ScalarValues::Integer; }
		part def W {
			part machine : M { attribute :>> id = "123"; }
			attribute targetId : ScalarValues::String = machine.id;
			attribute untyped = machine.id;
			attribute grouped = (machine).id;
			part line { part station : M; }
			attribute nested = line.station.n;
			part special : S;
			attribute inherited = special.id;
			part plain { part inner; attribute text; part sub { part deep; attribute note; } }
			ref nestedUntypedPart = plain.sub.deep;
			attribute nestedUntypedAttribute = plain.sub.note;
			ref untypedPart = plain.inner;
			attribute untypedAttribute = plain.text;
		}
		part def S :> M;
	}`)
	for _, tc := range []struct{ element, property, want string }{
		{"Example__W__targetId_pvalue", "instantiatedType", "ControlFunctions::."},
		{"Example__W__targetId_pvalue", "function", "ControlFunctions::."},
		{"Example__W__targetId_pvalue", "targetFeature", "Example::W::machine::id"},
		{"Example__W__targetId_pvalue_pout", "type", "ScalarValues::String"},
		{"Example__W__untyped_pvalue", "instantiatedType", "ControlFunctions::."},
		{"Example__W__untyped_pvalue_pout", "type", "ScalarValues::String"},
		{"Example__W__grouped_pvalue", "instantiatedType", "ControlFunctions::."},
		{"Example__W__grouped_pvalue_pout", "type", "ScalarValues::String"},
		{"Example__W__nested_pvalue", "instantiatedType", "ControlFunctions::."},
		{"Example__W__nested_pvalue_pout", "type", "ScalarValues::Integer"},
		{"Example__W__inherited_pvalue_pout", "type", "ScalarValues::String"},
		{"Example__W__untypedPart_pvalue", "instantiatedType", "ControlFunctions::."},
		{"Example__W__untypedPart_pvalue_pout", "type", "Parts::Part"},
		{"Example__W__untypedAttribute_pvalue_pout", "type", "Base::DataValue"},
		{"Example__W__nestedUntypedPart_pvalue_pout", "type", "Parts::Part"},
		{"Example__W__nestedUntypedAttribute_pvalue_pout", "type", "Base::DataValue"},
	} {
		t.Run(tc.element+"/"+tc.property, func(t *testing.T) {
			resp := r.read(tc.element, tc.property)
			if resp.Error != "" {
				t.Fatal(resp.Error)
			}
			if len(resp.Properties) != 1 || len(resp.Properties[0].Values) != 1 || resp.Properties[0].Values[0].GetElement() == nil {
				t.Fatalf("%s = %v, want the single element %s", tc.property, resp.Properties, tc.want)
			}
			if got := resp.Properties[0].Values[0].GetElement().QualifiedName; got != tc.want {
				t.Errorf("%s = %s, want %s", tc.property, got, tc.want)
			}
		})
	}
}

// The result of an index or select expression has its first operand's types, the operand's
// kind's when it is untyped (KerML 8.3.4.8.6, 8.3.4.8.18).
func TestGetElementPropertiesTypesAnIndexOrSelectResultByItsOperand(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package Example {
		part def M { attribute n : ScalarValues::Integer; }
		part def W {
			part plain { part inner; part typed : M; attribute text; item thing; }
			part bare;
			ref idx = plain.inner#(1);
			ref idxTyped = plain.typed#(1);
			attribute idxAttribute = plain.text#(1);
			ref idxItem = plain.thing#(1);
			ref idxReference = bare#(1);
			ref idxGrouped = (plain.inner)#(1);
			ref idxTwice = plain.inner#(1)#(1);
			ref selected = plain.inner.?{true};
			ref selectedTyped = plain.typed.?{true};
			attribute selectedAttribute = plain.text.?{true};
			ref selectedReference = bare.?{true};
			ref selectedIndexed = plain.inner.?{true}#(1);
		}
	}`)
	for _, tc := range []struct{ element, want string }{
		{"idx", "Parts::Part"},
		{"idxTyped", "Example::M"},
		{"idxAttribute", "Base::DataValue"},
		{"idxItem", "Items::Item"},
		{"idxReference", "Parts::Part"},
		{"idxGrouped", "Parts::Part"},
		{"idxTwice", "Parts::Part"},
		{"selected", "Parts::Part"},
		{"selectedTyped", "Example::M"},
		{"selectedAttribute", "Base::DataValue"},
		{"selectedReference", "Parts::Part"},
		{"selectedIndexed", "Parts::Part"},
	} {
		t.Run(tc.element, func(t *testing.T) {
			resp := r.read("Example__W__"+tc.element+"_pvalue_pout", "type")
			if resp.Error != "" {
				t.Fatal(resp.Error)
			}
			if len(resp.Properties) != 1 || len(resp.Properties[0].Values) != 1 || resp.Properties[0].Values[0].GetElement() == nil {
				t.Fatalf("type = %v, want the single element %s", resp.Properties, tc.want)
			}
			if got := resp.Properties[0].Values[0].GetElement().QualifiedName; got != tc.want {
				t.Errorf("type = %s, want %s", got, tc.want)
			}
		})
	}
}
