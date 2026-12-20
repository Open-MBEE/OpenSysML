package grpc

import (
	"slices"
	"testing"
)

// A succession's source end written without a reference (a `then`, a transition's `first`) refers to the
// feature before it through an implied ReferenceSubsetting: checkTransitionUsageSuccessionSourceSpecialization
// for a transition (SysML 8.3.17.9), the preceding occurrence usage for a `then` (SysML 7.17.4). An element
// holds every implied relationship or none (KerML 8.3.2.1 isImpliedIncluded), so the end owns it only when
// the request includes the implied relationships, and states isImpliedIncluded then.
func TestElementPropertiesIncludeImpliedSuccessionSourceEnd(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P {
	attribute def Sig;
	action def Named { action a1; action a2; succession s first a1 then a2; }
	action def Shorthand { action a1; action a2; first a1; then a2; }
	action def NodeEnds { action a1; first a1; then accept Sig; then action a3; }
	action def Guarded { action a1; decide d; succession g first d if true then a1; }
	state def Machine { state s1; state s2; transition t first s1 accept Sig then s2; }
}`)
	implied := *r
	implied.implied = true
	// Per owner, each succession's ends as the features they reference: "" an unnamed one, "-" none.
	for _, tc := range []struct {
		owner         string
		stated, whole [][]string
	}{
		{"P::Named", [][]string{{"a1", "a2"}}, [][]string{{"a1", "a2"}}},
		{"P::Shorthand", [][]string{{"-", "a2"}}, [][]string{{"a1", "a2"}}},
		{"P::NodeEnds", [][]string{{"-", ""}, {"-", "a3"}}, [][]string{{"a1", ""}, {"", "a3"}}},
		{"P::Guarded", [][]string{{"-", "a1"}}, [][]string{{"d", "a1"}}},
		{"P::Machine", [][]string{{"-", "s2"}}, [][]string{{"s1", "s2"}}},
	} {
		for _, mode := range []struct {
			name   string
			reader *elementPropertiesReader
			want   [][]string
		}{{"stated", r, tc.stated}, {"implied included", &implied, tc.whole}} {
			var got [][]string
			for _, succession := range successionsUnder(mode.reader, tc.owner) {
				var ends []string
				for _, end := range propertyElementIDs(mode.reader.property(succession, "connectorEnd").Values) {
					if included := mode.reader.property(end, "isImpliedIncluded").Values; len(included) != 1 || included[0].GetBoolValue() != mode.reader.implied {
						t.Errorf("%s, %s: end %s isImpliedIncluded = %v, want %t", tc.owner, mode.name, end, included, mode.reader.implied)
					}
					ends = append(ends, referencedFeatureName(mode.reader, end))
				}
				got = append(got, ends)
			}
			if !slices.EqualFunc(got, mode.want, slices.Equal[[]string]) {
				t.Errorf("%s, %s: succession ends reference %q, want %q", tc.owner, mode.name, got, mode.want)
			}
		}
	}
}

// successionsUnder is the ids of the successions owner holds, a transition's being the one it owns.
func successionsUnder(r *elementPropertiesReader, owner string) []string {
	r.t.Helper()
	var successions []string
	for _, member := range r.property(owner, "ownedMember").Values {
		element := member.GetElement()
		switch element.GetMetaclass() {
		case "SuccessionAsUsage":
			successions = append(successions, element.GetId())
		case "TransitionUsage":
			successions = append(successions, propertyElementIDs(r.property(element.GetId(), "succession").Values)...)
		}
	}
	return successions
}

// referencedFeatureName names the feature end's owned ReferenceSubsetting references: "" unnamed, "-" no subsetting.
func referencedFeatureName(r *elementPropertiesReader, end string) string {
	r.t.Helper()
	subsetting := propertyElementIDs(r.property(end, "ownedReferenceSubsetting").Values)
	if len(subsetting) == 0 {
		return "-"
	}
	referenced := r.property(subsetting[0], "referencedFeature").Values
	if len(referenced) != 1 {
		r.t.Fatalf("%s references %d features, want one", subsetting[0], len(referenced))
	}
	names := r.property(referenced[0].GetElement().GetId(), "declaredName").Values
	if len(names) == 0 {
		return ""
	}
	return names[0].GetStringValue()
}

// A standard-library element is read from its own library document's form in either mode: that form holds
// no implied relationship, and the element says so itself (KerML 8.3.2.1 states isImpliedIncluded per element).
func TestElementPropertiesIncludeImpliedLeavesLibraryElementsStated(t *testing.T) {
	t.Parallel()
	r := parseForElementProperties(t, `package P { action def A; }`)
	implied := *r
	implied.implied = true
	for _, reader := range []*elementPropertiesReader{r, &implied} {
		included := reader.property("Actions::Action", "isImpliedIncluded").Values
		if len(included) != 1 || included[0].GetBoolValue() {
			t.Errorf("implied %t: Actions::Action isImpliedIncluded = %v, want false", reader.implied, included)
		}
	}
}
