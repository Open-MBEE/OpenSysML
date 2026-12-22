package runtime

import "testing"

func TestConvertQuantityKeepsCustomMembers(t *testing.T) {
	ctx := libraryContextOver(t, `package Demo {
		private import SI::*;
		private import ScalarValues::*;
		private import QuantityCalculations::*;
		attribute def TaggedLength :> ISQ::LengthValue { attribute tag : String = "survey"; }
		attribute exact : TaggedLength { :>> num = 3; :>> mRef = km; }
		attribute real : TaggedLength { :>> num = 3.5; :>> mRef = km; }
		attribute def RenamedLength :> TaggedLength { attribute value redefines num; }
		attribute def SingleLength :> RenamedLength { attribute magnitude[1] redefines value; }
		attribute renamed : RenamedLength { :>> value = 3; :>> mRef = km; }
		attribute single : SingleLength { :>> magnitude = 3.5; :>> mRef = km; }
		attribute def TaggedTemperature :> ISQ::ThermodynamicTemperatureValue {
			attribute tag : String = "sensor";
		}
		attribute kelvin : TaggedTemperature { :>> num = 293.15; :>> mRef = K; }
	}`)
	scope := lookupOne(t, ctx.Resolver().Index(), "Demo").Scope
	for _, tc := range []struct{ name, number string }{
		{"exact", "3000.0"},
		{"real", "3500.0"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, check := range []struct{ expr, want string }{
				{tc.name + ".tag", `"survey"`},
				{"ConvertQuantity(" + tc.name + ", m).num", tc.number},
				{"ConvertQuantity(" + tc.name + ", m).tag", `"survey"`},
			} {
				got, err := evalIn(t, ctx, scope, check.expr)
				if err != nil || FormatValue(got) != check.want {
					t.Errorf("%s = %s, %v; want %s", check.expr, FormatValue(got), err, check.want)
				}
			}
		})
	}
	for _, check := range []struct{ expr, want string }{
		{"ConvertQuantity(renamed, m).value", "[3000.0]"},
		{"ConvertQuantity(single, m).magnitude", "3500.0"},
		{"ConvertQuantity(single, m).tag", `"survey"`},
		{"ConvertQuantity(kelvin, SI::'°C_abs').num", "20.0"},
		{"ConvertQuantity(kelvin, SI::'°C_abs').tag", `"sensor"`},
		{"ConvertQuantity(ConvertQuantity(kelvin, SI::'°C_abs'), K).num", "293.15"},
		{"ConvertQuantity(ConvertQuantity(kelvin, SI::'°C_abs'), K).tag", `"sensor"`},
	} {
		got, err := evalIn(t, ctx, scope, check.expr)
		if err != nil || FormatValue(got) != check.want {
			t.Errorf("%s = %s, %v; want %s", check.expr, FormatValue(got), err, check.want)
		}
	}
}
