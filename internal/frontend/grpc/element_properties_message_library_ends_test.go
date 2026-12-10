package grpc

import (
	"slices"
	"testing"
)

const messageLibraryEndsModel = `package P {
    item def Sig;
    part def Tank { out item fuelOut : Sig; }
    part def Engine { in item fuelIn : Sig; }
    part def Vehicle {
        part tank : Tank;
        part engine : Engine;
        message msg of Sig from tank to engine;
        message bare of Sig;
        flow f of Sig from tank.fuelOut to engine.fuelIn;
    }
}`

// A message owns no ends, so it inherits those of Flows::messages; a flow stating its ends owns
// them and subsets Flows::flows (SysML v2 §8.4.12.2 checkFlowUsageFlowSpecialization).
func TestElementPropertiesAMessageInheritsTheEndsOfMessages(t *testing.T) {
	for _, implied := range []bool{false, true} {
		r := parseForElementProperties(t, messageLibraryEndsModel)
		r.implied = implied
		for element, want := range map[string][]string{
			"P__Vehicle__msg":  {"Flows::messages::source", "Flows::messages::target"},
			"P__Vehicle__bare": {"Flows::messages::source", "Flows::messages::target"},
			"P__Vehicle__f":    {"P::Vehicle::f::source", "P::Vehicle::f::target"},
		} {
			for _, property := range []string{"endFeature", "connectorEnd"} {
				got := r.property(element, property)
				if got.Unsupported != "" || !slices.Equal(elementNames(got.Values), want) {
					t.Errorf("implied=%v: %s.%s = %v (%q), want %v", implied, element, property, elementNames(got.Values), got.Unsupported, want)
				}
			}
		}
		// A message stating its events answers what it inherits in both views, as one stating none does.
		for _, element := range []string{"P__Vehicle__msg", "P__Vehicle__bare"} {
			for _, property := range []string{"inheritedFeature", "feature"} {
				if got := r.property(element, property); got.Unsupported != "" || len(got.Values) == 0 {
					t.Errorf("implied=%v: %s.%s has %d values (%q), want it answered", implied, element, property, len(got.Values), got.Unsupported)
				}
			}
		}
		if !implied {
			continue
		}
		for element, want := range map[string]string{
			"P__Vehicle__msg":  "Flows::messages",
			"P__Vehicle__bare": "Flows::messages",
			"P__Vehicle__f":    "Flows::flows",
		} {
			var subsetted []string
			for _, subsetting := range r.property(element, "ownedSubsetting").Values {
				subsetted = append(subsetted, elementNames(r.property(subsetting.GetElement().GetId(), "subsettedFeature").Values)...)
			}
			if !slices.Contains(subsetted, want) || (want != "Flows::flows" && slices.Contains(subsetted, "Flows::flows")) {
				t.Errorf("%s subsets %v, want %s", element, subsetted, want)
			}
		}
		for end, want := range map[string]string{
			"P__Vehicle__f_pend0": "Flows::flows::source",
			"P__Vehicle__f_pend1": "Flows::flows::target",
		} {
			if got := impliedRedefinedFeatures(r, end); !slices.Equal(got, []string{want}) {
				t.Errorf("%s redefines %v, want %s", end, got, want)
			}
		}
	}
}

// A message's `from` and `to` events are its parameters and redefine those of Flows::Message
// (SysML v2 §8.4.12.2; KerML checkFeatureParameterRedefinition).
func TestElementPropertiesAMessageEventRedefinesTheMessageParameter(t *testing.T) {
	for _, implied := range []bool{false, true} {
		r := parseForElementProperties(t, messageLibraryEndsModel)
		r.implied = implied
		for _, event := range []struct{ id, name, redefined, referenced string }{
			{"P__Vehicle__msg_pend0", "sourceEvent", "Flows::Message::sourceEvent", "P::Vehicle::tank"},
			{"P__Vehicle__msg_pend1", "targetEvent", "Flows::Message::targetEvent", "P::Vehicle::engine"},
		} {
			if name := r.property(event.id, "name"); len(name.Values) != 1 || name.Values[0].GetStringValue() != event.name {
				t.Errorf("implied=%v: %s.name = %v, want %s", implied, event.id, name.Values, event.name)
			}
			// An event is a parameter of the message, so its direction is in (KerML 8.3.4.6.4 parameterDirection).
			if direction := r.property(event.id, "direction").GetValues(); len(direction) != 1 || direction[0].GetStringValue() != "in" {
				t.Errorf("implied=%v: %s.direction = %v, want in", implied, event.id, direction)
			}
			// Owned by the message, an occurrence, the event varies in time (SysML v2 §8.3.6.4 deriveUsageMayTimeVary).
			for _, property := range []string{"mayTimeVary", "isVariable"} {
				if varies := r.property(event.id, property).GetValues(); len(varies) != 1 || !varies[0].GetBoolValue() {
					t.Errorf("implied=%v: %s.%s = %v, want true", implied, event.id, property, varies)
				}
			}
			var referenced []string
			for _, subsetting := range r.property(event.id, "ownedReferenceSubsetting").Values {
				referenced = append(referenced, elementNames(r.property(subsetting.GetElement().GetId(), "referencedFeature").Values)...)
			}
			if !slices.Equal(referenced, []string{event.referenced}) {
				t.Errorf("implied=%v: %s references %v, want %s", implied, event.id, referenced, event.referenced)
			}
			var want []string
			if implied {
				want = []string{event.redefined}
			}
			if got := impliedRedefinedFeatures(r, event.id); !slices.Equal(got, want) {
				t.Errorf("implied=%v: %s redefines %v, want %v", implied, event.id, got, want)
			}
		}
		inputs := elementNames(r.property("P__Vehicle__msg", "input").Values)
		for _, event := range []string{"P::Vehicle::msg::sourceEvent", "P::Vehicle::msg::targetEvent"} {
			if !slices.Contains(inputs, event) {
				t.Errorf("implied=%v: msg.input = %v, want %s among them", implied, inputs, event)
			}
		}
		owned := elementNames(r.property("P__Vehicle__bare", "ownedFeature").Values)
		if !slices.Equal(owned, []string{"P::Vehicle::bare::payload"}) {
			t.Errorf("implied=%v: bare owns %v, want its payload alone", implied, owned)
		}
	}
}

func impliedRedefinedFeatures(r *elementPropertiesReader, id string) []string {
	var redefined []string
	for _, redefinition := range r.property(id, "ownedRedefinition").Values {
		redefined = append(redefined, elementNames(r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values)...)
	}
	return redefined
}
