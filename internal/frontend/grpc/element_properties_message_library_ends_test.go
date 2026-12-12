package grpc

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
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

// The parameters a message's events redefine are the library's, whatever a workspace package named Flows declares.
func TestElementPropertiesAMessageEventRedefinesTheLibraryParameterBesideAWorkspaceFlows(t *testing.T) {
	r := parseForElementProperties(t, messageLibraryEndsModel+`
package Flows {
    part def Message { part sourceEvent; part targetEvent; }
}`)
	r.implied = true
	for id, want := range map[string]string{
		"P__Vehicle__msg_pend0": "Flows::Message::sourceEvent",
		"P__Vehicle__msg_pend1": "Flows::Message::targetEvent",
	} {
		var names, metaclasses []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				names = append(names, feature.GetElement().GetQualifiedName())
				metaclasses = append(metaclasses, feature.GetElement().GetMetaclass())
			}
		}
		// The library's parameter is an event occurrence usage; the workspace's namesake is a part.
		if !slices.Equal(names, []string{want}) || !slices.Equal(metaclasses, []string{"EventOccurrenceUsage"}) {
			t.Errorf("%s redefines %v (%v), want the library's %s alone", id, names, metaclasses, want)
		}
	}
}

// A message specializing another has that message for its general, so its events redefine the general's
// events rather than the parameters of Flows::Message past it (KerML checkFeatureParameterRedefinition).
func TestElementPropertiesASpecializingMessageEventRedefinesTheGeneralsEvent(t *testing.T) {
	r := parseForElementProperties(t, `package I {
    item def Sig;
    part def Sys {
        part a; part b; part c;
        message base of Sig from a to b;
        message sub :> base from b to c;
    }
    part def Sys2 :> Sys { message redef :>> base from b to a; }
}`)
	r.implied = true
	for id, want := range map[string]string{
		"I__Sys__base_pend0":   "Flows::Message::sourceEvent",
		"I__Sys__base_pend1":   "Flows::Message::targetEvent",
		"I__Sys__sub_pend0":    "I::Sys::base::sourceEvent",
		"I__Sys__sub_pend1":    "I::Sys::base::targetEvent",
		"I__Sys2__redef_pend0": "I::Sys::base::sourceEvent",
		"I__Sys2__redef_pend1": "I::Sys::base::targetEvent",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
	for _, message := range []string{"I__Sys__sub", "I__Sys2__redef"} {
		var events []string
		for _, name := range elementNames(r.property(message, "feature").Values) {
			if strings.HasSuffix(name, "::sourceEvent") || strings.HasSuffix(name, "::targetEvent") {
				events = append(events, name)
			}
		}
		if len(events) != 2 {
			t.Errorf("%s has the events %v among its features, want its own two alone", message, events)
		}
	}
}

// A general that renames an event by redefining it in its body still has it at that position.
func TestElementPropertiesAMessageEventRedefinesTheGeneralsRenamedEvent(t *testing.T) {
	r := parseForElementProperties(t, `package I {
    item def Sig;
    part def Sys {
        part b; part c;
        message base of Sig { in event occurrence src :>> sourceEvent; }
        message sub :> base from b to c;
    }
}`)
	r.implied = true
	for id, want := range map[string]string{
		"I__Sys__sub_pend0": "I::Sys::base::src",
		"I__Sys__sub_pend1": "Flows::Message::targetEvent",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
}

// A message's events redefine the event at their position in each general it declares, as any parameter
// does: the one a general inherits where it states none, and those of both generals where it declares two.
func TestElementPropertiesAMessageEventRedefinesTheEventOfEachDeclaredGeneral(t *testing.T) {
	r := parseForElementProperties(t, `package D {
    item def Sig;
    part def Sys {
        part a; part b; part c;
        message base of Sig from a to b;
        message sub :> base from b to c;
        message noev :> base;
        message viaNoev :> noev from a to c;
        message diamond :> sub, base from a to c;
    }
}`)
	r.implied = true
	for id, want := range map[string][]string{
		"D__Sys__viaNoev_pend0": {"D::Sys::base::sourceEvent"},
		"D__Sys__viaNoev_pend1": {"D::Sys::base::targetEvent"},
		"D__Sys__diamond_pend0": {"D::Sys::sub::sourceEvent", "D::Sys::base::sourceEvent"},
		"D__Sys__diamond_pend1": {"D::Sys::sub::targetEvent", "D::Sys::base::targetEvent"},
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// A message typed by a flow definition that has no events (a MessageAction) takes them from the base its kind
// implies, Flows::messages.
func TestElementPropertiesAMessageEventOfAFlowDefinitionRedefinesTheMessageParameter(t *testing.T) {
	r := parseForElementProperties(t, `package T {
		part p;
		abstract flow def F;
		message m : F from p to p;
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"T__m_pend0": "Flows::Message::sourceEvent",
		"T__m_pend1": "Flows::Message::targetEvent",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
		if name := r.property(id, "name").Values; len(name) != 1 || !strings.HasSuffix(want, "::"+name[0].GetStringValue()) {
			t.Errorf("%s.name = %v, want that of %s", id, name, want)
		}
	}
}

// A general stating no events passes on the event its generals leave visible: the one of the more specific
// general, which redefines the other's, whatever order it declares them in.
func TestElementPropertiesAMessageEventRedefinesTheEventItsGeneralInherits(t *testing.T) {
	for _, generals := range []string{"base, sub", "sub, base"} {
		r := parseForElementProperties(t, `package M {
			item def Sig;
			part def Sys {
				part a; part b; part c;
				message base of Sig from a to b;
				message sub :> base from b to c;
				message noev :> `+generals+`;
				message child :> noev from a to c;
			}
		}`)
		r.implied = true
		for id, want := range map[string]string{
			"M__Sys__child_pend0": "M::Sys::sub::sourceEvent",
			"M__Sys__child_pend1": "M::Sys::sub::targetEvent",
		} {
			if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
				t.Errorf("noev :> %s: %s redefines %v, want %s", generals, id, got, want)
			}
		}
	}
}

// A message typed by a flow definition also subsets Flows::messages, so its event redefines the parameter at
// its position in both: the event the definition declares, or inherits, and the library's.
func TestElementPropertiesAMessageEventRedefinesTheEventOfItsFlowDefinitionAndTheLibrarys(t *testing.T) {
	r := parseForElementProperties(t, `package Q {
		flow def FE :> Flows::Message { in event occurrence s :>> sourceEvent; }
		flow def FE2 :> FE;
		abstract flow def F;
		part p; part q;
		message m1 : FE from p to q;
		message m2 : FE2 from p to q;
		message m3 : F, FE from p to q;
	}`)
	r.implied = true
	for _, message := range []string{"m1", "m2", "m3"} {
		for i, want := range [][]string{{"Q::FE::s", "Flows::Message::sourceEvent"}, {"Flows::Message::targetEvent"}} {
			id := fmt.Sprintf("Q__%s_pend%d", message, i)
			if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
				t.Errorf("%s redefines %v, want %v", id, got, want)
			}
		}
	}
}

// A general's parameters are the ones it owns, in the order it declares them, then the ones it inherits. Where
// a general redeclares only its target event, that event is its first parameter and redefines the source
// event by position too, so it is the general's only parameter and a `to` event has none to redefine.
func TestElementPropertiesAMessageEventRedefinesTheParameterAtItsPositionInTheGeneral(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message rtgt of Sig { in event occurrence tgt :>> targetEvent; }
			message rswap of Sig { in event occurrence tgt :>> targetEvent; in event occurrence src :>> sourceEvent; }
			message rOnBase :> base { in event occurrence te :>> targetEvent; }
			message subTgt :> rtgt from b to c;
			message subSwap :> rswap from b to c;
			message viaROnBase :> rOnBase from b to c;
		}
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"K__Sys__subTgt_pend0":     {"K::Sys::rtgt::tgt"},
		"K__Sys__subTgt_pend1":     nil,
		"K__Sys__subSwap_pend0":    {"K::Sys::rswap::tgt"},
		"K__Sys__subSwap_pend1":    {"K::Sys::rswap::src"},
		"K__Sys__viaROnBase_pend0": {"K::Sys::rOnBase::te"},
		"K__Sys__viaROnBase_pend1": nil,
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// A parameter a message's body declares redefines the parameter at its position in every direct general,
// also in the one whose other parameter its clause names (KerML checkFeatureParameterRedefinition), and a
// message specializing it counts its events from there.
func TestElementPropertiesAMessageBodyParameterRedefinesItsPositionInTheGeneralItNames(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message s1 of Sig from a to b;
			message s2 of Sig from a to b;
			message d4 :> s1, s2 { in event occurrence e :>> s1::targetEvent; }
			message c4 :> d4 from b to c;
		}
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"K__Sys__d4__e":    {"K::Sys::s1::targetEvent", "K::Sys::s1::sourceEvent", "K::Sys::s2::sourceEvent"},
		"K__Sys__c4_pend0": {"K::Sys::d4::e"},
		"K__Sys__c4_pend1": {"K::Sys::s2::targetEvent"},
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
	if got := elementNames(r.property("K__Sys__c4", "inheritedFeature").Values); slices.Contains(got, "K::Sys::s2::targetEvent") {
		t.Errorf("c4 inherits K::Sys::s2::targetEvent, which its `to` event redefines")
	}
}

// The same shape on a calculation: a general redeclaring only its second parameter has it first.
func TestElementPropertiesACalcParameterRedefinesTheParameterAtItsPositionInTheGeneral(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		calc def C { in x; in y; return r; }
		calc def D :> C { in yy :>> y; }
		calc def E :> D { in p; in q; return r2; }
	}`)
	r.implied = true
	for id, want := range map[string]string{"K__E__p": "K::D::yy", "K__E__q": "K::C::x"} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
}

// An owned parameter that redefines none of a general's parameters stands for the one at its position, as a
// calculation's does, so the general's parameter there is not inherited beside it.
func TestElementPropertiesAMessageDoesNotInheritTheParameterItsOwnStandsFor(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message mid :> base { in event occurrence e1 :>> sourceEvent; }
			message top :> mid { in event occurrence e2 :>> base::sourceEvent; }
			message child :> top from b to c;
		}
		calc def C { in x; in y; return r; }
		calc def D :> C { in xx :>> x; }
		calc def E :> D { in x2 :>> C::x; }
		calc def F :> E { in p; in q; return r2; }
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"K__Sys__child_pend0": "K::Sys::top::e2",
		"K__Sys__child_pend1": "K::Sys::base::targetEvent",
		"K__F__p":             "K::E::x2",
		"K__F__q":             "K::C::y",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
}

// A `:>>` naming the source event of a general message, qualified or not, redefines the event that message
// states, and a message specializing the redefining one counts its target event from there.
func TestElementPropertiesARedefinitionOfAGeneralMessagesEventNamesTheStatedEvent(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message rQ :> base { in event occurrence se :>> base::sourceEvent; }
			message viaQ :> rQ from b to c;
			message rU :> base { in event occurrence se :>> sourceEvent; }
			message viaU :> rU from b to c;
		}
	}`)
	for _, implied := range []bool{false, true} {
		r.implied = implied
		for _, id := range []string{"K__Sys__rQ__se", "K__Sys__rU__se"} {
			if got, want := impliedRedefinedFeatures(r, id), []string{"K::Sys::base::sourceEvent"}; !slices.Equal(got, want) {
				t.Errorf("implied %v: %s redefines %v, want %v", implied, id, got, want)
			}
		}
	}
	for id, want := range map[string]string{
		"K__Sys__viaQ_pend0": "K::Sys::rQ::se",
		"K__Sys__viaQ_pend1": "K::Sys::base::targetEvent",
		"K__Sys__viaU_pend0": "K::Sys::rU::se",
		"K__Sys__viaU_pend1": "K::Sys::base::targetEvent",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
}

// A private parameter is not inherited, so a flow definition specializing the one declaring it lends a
// message no parameter there; the message typed by the declaring definition itself still redefines it.
func TestElementPropertiesAMessageDoesNotCountAPrivateParameterItsGeneralInherits(t *testing.T) {
	r := parseForElementProperties(t, `package V {
		flow def P1 :> Flows::Message { private in event occurrence pv; }
		flow def P2 :> P1;
		part p1; part p2;
		message mp : P2 from p1 to p2;
		message mq : P1 from p1 to p2;
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"V__mp_pend0": {"Flows::Message::targetEvent", "Flows::Message::sourceEvent"},
		"V__mp_pend1": {"Flows::Message::targetEvent"},
		"V__mq_pend0": {"V::P1::pv", "Flows::Message::sourceEvent"},
		"V__mq_pend1": {"Flows::Message::targetEvent"},
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// A parameter a message's body declares redefines the parameter at its position in each direct general whose
// parameter no clause of it names, as a calculation's does (KerML checkFeatureParameterRedefinition).
func TestElementPropertiesAMessageBodyParameterRedefinesByPosition(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		alias srcAlias for Flows::Message::sourceEvent;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message mid :> base { in event occurrence e1 :>> sourceEvent; }
			message top :> mid { in event occurrence e2 :>> base::sourceEvent; }
			message sub :> base from b to c;
			message rS2 :> sub { in event occurrence ss :>> base::sourceEvent; }
			message rA :> base { in event occurrence se :>> srcAlias; }
			message viaA :> rA from b to c;
			message rL :> base { in event occurrence se :>> Flows::Message::sourceEvent; }
			message s1 of Sig from a to b;
			message s2 of Sig from a to b;
			message d2 :> s1, s2 { in event occurrence e :>> s2::sourceEvent; }
			message c2 :> d2 from b to c;
			message rT :> base { in event occurrence x; in event occurrence se :>> Flows::Message::sourceEvent; }
			message vT :> rT from b to c;
		}
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"mid__e1":    {"K::Sys::base::sourceEvent"},
		"top__e2":    {"K::Sys::base::sourceEvent", "K::Sys::mid::e1"},
		"rS2__ss":    {"K::Sys::base::sourceEvent", "K::Sys::sub::sourceEvent"},
		"rA__se":     {"Flows::Message::sourceEvent", "K::Sys::base::sourceEvent"},
		"viaA_pend0": {"K::Sys::rA::se"},
		"viaA_pend1": {"K::Sys::base::targetEvent"},
		"rL__se":     {"Flows::Message::sourceEvent", "K::Sys::base::sourceEvent"},
		"d2__e":      {"K::Sys::s2::sourceEvent", "K::Sys::s1::sourceEvent"},
		"c2_pend0":   {"K::Sys::d2::e"},
		"c2_pend1":   {"K::Sys::s1::targetEvent"},
		"rT__x":      {"K::Sys::base::sourceEvent"},
		"rT__se":     {"Flows::Message::sourceEvent", "K::Sys::base::targetEvent"},
		"vT_pend0":   {"K::Sys::rT::x"},
		"vT_pend1":   {"K::Sys::rT::se"},
	} {
		if got := impliedRedefinedFeatures(r, "K__Sys__"+id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// A flow parameter redefining a general's parameter by position hides it from what the flow inherits and
// takes its type when it declares none, as a calculation's parameter does.
func TestSymbolAFlowParameterRedefiningByPositionMasksAndTakesTheType(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		occurrence def Occ;
		flow def FT :> Flows::Message { in event occurrence s : Occ :>> sourceEvent; }
		flow def FU :> FT { in event occurrence u; }
	}`)
	symbol := func(id string) *pb.SymbolInfo {
		t.Helper()
		resp, err := r.srv.GetSymbol(context.Background(), &pb.GetSymbolRequest{ModelHash: r.hash, SymbolId: id})
		if err != nil || resp.Symbol == nil {
			t.Fatalf("GetSymbol(%s): %v %s", id, err, resp.GetError())
		}
		return resp.Symbol
	}
	for _, member := range symbol("K::FU").GetMembers() {
		if member.GetInherited() && member.GetName() == "s" {
			t.Errorf("FU inherits %s from %s, which its own u redefines by position", member.GetId(), member.GetInheritedFrom())
		}
	}
	var types []string
	for _, ref := range symbol("K::FU::u").GetTypeInfo().GetTypes() {
		types = append(types, ref.GetId())
	}
	if !slices.Equal(types, []string{"K::Occ"}) {
		t.Errorf("FU::u types %v, want K::Occ", types)
	}
	r.implied = true
	if got := elementNames(r.property("K__FU", "inheritedFeature").Values); slices.Contains(got, "K::FT::s") {
		t.Errorf("FU.inheritedFeature holds K::FT::s, which its own u redefines by position")
	}
	if got := elementNames(r.property("K__FU__u", "type").Values); !slices.Equal(got, []string{"K::Occ"}) {
		t.Errorf("FU::u type %v, want K::Occ", got)
	}
}

// A message usage names `sourceEvent` in a redefinition even where the event its general declares in its body
// has taken that parameter's place, reading it from the library message; a flow definition, an occurrence
// and a qualified name of the general do not.
func TestParseAMessageNamesTheLibraryEventItsGeneralsBodyEventReplaced(t *testing.T) {
	srv := mustNewService(t, 10)
	unresolved := func(content string) []string {
		t.Helper()
		parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: content}})
		if err != nil {
			t.Fatal(err)
		}
		var lines []string
		for _, d := range parsed.GetDiagnostics() {
			if d.GetSeverity() != "error" {
				continue
			}
			if !strings.Contains(d.GetMessage(), "unresolved reference") {
				t.Errorf("unexpected diagnostic: %s", d.GetMessage())
			}
			lines = append(lines, d.GetMessage())
		}
		return lines
	}
	r := parseForElementProperties(t, `package U {
		item def Sig;
		part def Sys {
			part a; part b;
			message rtgt of Sig { in event occurrence tgt :>> targetEvent; }
			message rtgt2 :> rtgt { in event occurrence s2 :>> sourceEvent; }
			message one of Sig { in event occurrence x; }
			message two :> one { in event occurrence y :>> sourceEvent; }
			message four :> two { in event occurrence w :>> sourceEvent; }
			message base of Sig from a to b;
			message rb :> base { in event occurrence te :>> targetEvent; }
			message rb2 :> rb { in event occurrence q :>> sourceEvent; }
			message both of Sig { in event occurrence x; in event occurrence y; }
			message tb :> both { in event occurrence z :>> targetEvent; }
			message tb2 :> both { in event occurrence z1; in event occurrence z :>> targetEvent; }
		}
		flow def FE :> Flows::Message { in event occurrence s; }
		message m1 : FE { in event occurrence t :>> sourceEvent; }
		flow f1 : FE { in event occurrence t :>> sourceEvent; }
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"U__Sys__rtgt2__s2": {"Flows::Message::sourceEvent", "U::Sys::rtgt::tgt"},
		"U__Sys__two__y":    {"Flows::Message::sourceEvent", "U::Sys::one::x"},
		"U__Sys__four__w":   {"Flows::Message::sourceEvent", "U::Sys::two::y"},
		"U__Sys__rb2__q":    {"Flows::Message::sourceEvent", "U::Sys::rb::te"},
		"U__Sys__tb__z":     {"Flows::Message::targetEvent", "U::Sys::both::x"},
		"U__Sys__tb2__z":    {"Flows::Message::targetEvent", "U::Sys::both::y"},
		"U__m1__t":          {"Flows::Message::sourceEvent", "U::FE::s"},
		"U__f1__t":          {"Flows::Message::sourceEvent", "U::FE::s"},
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
	got := unresolved(`package U {
	item def Sig;
	part def Sys {
		message one of Sig { in event occurrence x; }
		message eight :> one { in event occurrence v :>> one::sourceEvent; }
		occurrence o1 :> one { ref r1 :>> sourceEvent; }
	}
	flow def FE :> Flows::Message { in event occurrence s; }
	flow def FE2 :> FE { in event occurrence t :>> sourceEvent; }
}`)
	if len(got) != 3 {
		t.Errorf("unresolved references %v, want one in each of eight, o1 and FE2", got)
	}
}

// A general's parameter that redefines two parameters an earlier general lent takes the place of both, so the
// order a message states its generals in does not change what its specializations redefine.
func TestElementPropertiesAMessageParameterReplacesEveryParameterItRedefines(t *testing.T) {
	r := parseForElementProperties(t, `package K {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message s1 of Sig from a to b;
			message s2 of Sig from a to b;
			message d4 :> s1, s2 { in event occurrence e :>> s1::targetEvent; }
			message n1 :> s1, d4;
			message n2 :> d4, s1;
			message c1 :> n1 from b to c;
			message c2 :> n2 from b to c;
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"K__Sys__c1_pend0": "K::Sys::d4::e",
		"K__Sys__c1_pend1": "K::Sys::s2::targetEvent",
		"K__Sys__c2_pend0": "K::Sys::d4::e",
		"K__Sys__c2_pend1": "K::Sys::s2::targetEvent",
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, []string{want}) {
			t.Errorf("%s redefines %v, want %s", id, got, want)
		}
	}
}

// A message's parameter that restates what a later parameter of its general redefines keeps that one from
// being inherited, so a `to` event below has nothing to redefine, yet a clause may still name it, in full or in short; a private one or one
// the message's own redefines by position cannot be named.
func TestElementPropertiesAMessageNamesTheParameterItsGeneralDoesNotInherit(t *testing.T) {
	r := parseForElementProperties(t, `package W {
		item def Sig;
		part def Sys {
			part a; part b;
			message one2 of Sig { in event occurrence x; in event occurrence x2; }
			message two2 :> one2 { in event occurrence y :>> targetEvent; }
			message three2 :> two2 from a to b;
			message four2 :> two2 { in event occurrence z :>> x2; }
			message six2 :> two2 { in event occurrence z :>> one2::x2; }
			message seven :> two2;
			message eight :> seven from a to b;
			message one3 of Sig { in event occurrence x; in event occurrence <s2> x2; }
			message two3 :> one3 { in event occurrence y :>> targetEvent; }
			message four3 :> two3 { in event occurrence z :>> s2; }
		}
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"W__Sys__two2__y":      {"Flows::Message::targetEvent", "W::Sys::one2::x"},
		"W__Sys__three2_pend0": {"W::Sys::two2::y"},
		"W__Sys__three2_pend1": nil,
		"W__Sys__four2__z":     {"W::Sys::one2::x2", "W::Sys::two2::y"},
		"W__Sys__six2__z":      {"W::Sys::one2::x2", "W::Sys::two2::y"},
		"W__Sys__eight_pend0":  {"W::Sys::two2::y"},
		"W__Sys__eight_pend1":  nil,
		"W__Sys__four3__z":     {"W::Sys::one3::x2", "W::Sys::two3::y"},
	} {
		if got := impliedRedefinedFeatures(r, id); !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: `package W {
	item def Sig;
	part def Sys {
		message one2 of Sig { in event occurrence x; in event occurrence x2; }
		message two2 :> one2 { in event occurrence y :>> targetEvent; }
		message five2 :> two2 { in event occurrence z :>> x; }
		message one4 of Sig { in event occurrence x; private in event occurrence p; }
		message two4 :> one4 { in event occurrence y :>> targetEvent; }
		message four4 :> two4 { in event occurrence z :>> p; }
		message five4 :> one4 { in event occurrence w; in event occurrence z :>> p; }
	}
}`}})
	if err != nil {
		t.Fatal(err)
	}
	var unresolved []string
	for _, d := range parsed.GetDiagnostics() {
		if d.GetSeverity() == "error" && strings.Contains(d.GetMessage(), "unresolved reference: ") {
			unresolved = append(unresolved, d.GetMessage())
		}
	}
	if len(unresolved) != 3 {
		t.Errorf("unresolved references %v, want x in five2 and the private p in four4 and five4", unresolved)
	}
}
