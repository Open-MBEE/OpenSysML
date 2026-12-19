package passes

import "testing"

// A library feature is subsetted from any context (as the pilot has it) only while no standalone
// `featuring` declaration of the model gives it a featuring type (KerML 8.3.3.3.10).
func TestSubsettingALibraryFeatureFollowsItsStandaloneFeaturing(t *testing.T) {
	const code = "subsetting-featuring-types"
	cases := []struct {
		name, src string
		want      []string
	}{
		{"an unrelated type is rejected", `package P {
			classifier T;
			featuring Base::things by T;
			class B { feature v subsets Base::things; }
		}`, []string{"Base::things"}},
		{"a specialization of the declared type is accepted", `package P {
			classifier T;
			featuring Base::things by T;
			class B specializes T { feature v subsets Base::things; }
		}`, nil},
		{"no standalone featuring leaves every context accepted", `package P {
			classifier T;
			class B { feature v subsets Base::things; }
			feature w subsets Base::things;
		}`, nil},
		{"a nested library feature with a declared type is rejected outside its types", `package P {
			classifier T;
			featuring Occurrences::Occurrence::snapshots by T;
			classifier B { feature v subsets Occurrences::Occurrence::snapshots; }
			classifier C specializes T { feature v subsets Occurrences::Occurrence::snapshots; }
		}`, []string{"Occurrences::Occurrence::snapshots", "Occurrences::Occurrence::snapshots"}},
		{"a nested library feature with a declared type is accepted within all its types", `package P {
			classifier T;
			featuring Occurrences::Occurrence::snapshots by T;
			classifier D specializes T, Occurrences::Occurrence { feature v subsets Occurrences::Occurrence::snapshots; }
		}`, nil},
		{"a nested library feature without one stays accepted from any context", `package P {
			classifier B { feature v subsets Occurrences::Occurrence::snapshots; }
		}`, nil},
		{"a declaration naming Base::Anything restricts nothing", `package P {
			featuring Occurrences::Occurrence::snapshots by Base::Anything;
			featuring Base::things by Base::Anything;
			classifier B { feature v subsets Occurrences::Occurrence::snapshots; feature w subsets Base::things; }
		}`, nil},
		{"a declared type beside Base::Anything still restricts", `package P {
			classifier T;
			featuring Base::things by Base::Anything;
			featuring Base::things by T;
			class B { feature v subsets Base::things; }
		}`, []string{"Base::things"}},
		{"a model classifier named Base::Anything restricts", `package P {
			package Base { classifier Anything; }
			featuring Occurrences::Occurrence::snapshots by P::Base::Anything;
			classifier B { feature v subsets Occurrences::Occurrence::snapshots; }
		}`, []string{"Occurrences::Occurrence::snapshots"}},
		{"an alias of Base::Anything restricts nothing", `package P {
			alias Top for Base::Anything;
			featuring Base::things by Top;
			class B { feature v subsets Base::things; }
		}`, nil},
		{"a declaration naming another library feature changes nothing", `package P {
			classifier T;
			featuring Base::things by T;
			classifier B { feature v subsets Occurrences::Occurrence::snapshots; }
		}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := only(constraintDiagsKerML(t, tc.src), code)
			if len(diags) != len(tc.want) {
				t.Fatalf("got %v, want %d %s", diags, len(tc.want), code)
			}
			for i, want := range tc.want {
				if got := spanText(tc.src, diags[i]); got != want {
					t.Errorf("diagnostic %d at %q, want %q", i, got, want)
				}
			}
		})
	}
}
