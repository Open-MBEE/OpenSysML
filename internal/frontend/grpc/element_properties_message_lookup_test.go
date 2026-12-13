package grpc

import (
	"context"
	"slices"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// messageLookupModel mixes events stated in a body and by `from` and `to` over chains two to four messages
// deep and over two generals; the expectations beside it are the pinned pilot's export.
const messageLookupModel = `package T {
    item def Sig;
    part def Sys {
        part a; part b; part c;
        message r1 of Sig from a to b;
        message r2 of Sig { in event occurrence x; in event occurrence x2; }
        message a2 :> r1 { in event occurrence e :>> targetEvent; }
        message a3 :> a2 from b to c;
        message a4 :> a3 { in event occurrence g :>> sourceEvent; }
        message a4t :> a3 { in event occurrence g :>> e; }
        message b2 :> r1 from b to c { in event occurrence w :>> targetEvent; }
        message b3 :> b2;
        message b4 :> b3 { in event occurrence q :>> sourceEvent; }
        message b4q :> b3 { in event occurrence q :>> b2::sourceEvent; }
        message b4w :> b3 { in event occurrence q :>> w; }
        message c2 :> r2 from a to b;
        message c3 :> c2 { in event occurrence q :>> targetEvent; }
        message c4 :> c3 { in event occurrence p :>> x2; }
        message c4s :> c3 { in event occurrence p :>> sourceEvent; }
        message c4f :> c3 from b to c;
        message d2 :> r2 { in event occurrence y :>> sourceEvent; }
        message d3 :> d2 from a to b;
        message d4 :> d3 { in event occurrence p :>> x2; }
        message d4y :> d3 { in event occurrence p :>> y; }
        message e2 :> r2 { in event occurrence z; }
        message e3 :> e2 { in event occurrence v :>> x2; }
        message e4 :> e3 from a to b;
        message f1 :> a2, b2 { in event occurrence p :>> targetEvent; }
        message f2 :> b2, a2 { in event occurrence p :>> e; }
        message f3 :> a2, b2 from a to c;
        message f4 :> c2, d2 { in event occurrence p :>> x2; }
        message f5 :> d2, c2 { in event occurrence p :>> y; }
        message f6 :> a3, b3 { in event occurrence p :>> b2::sourceEvent; }
    }
}`

// A clause in a message names a parameter of its chain of generals wherever one states it, in a body or as a
// `from` or `to` event, at any depth and through either of two generals, and redefines what the pilot does.
func TestElementPropertiesAMessageClauseReachesTheParameterItsGeneralsState(t *testing.T) {
	r := parseForElementProperties(t, messageLookupModel)
	r.implied = true
	for id, want := range map[string][]string{
		"T__Sys__a2__e":  {"T::Sys::r1::sourceEvent", "T::Sys::r1::targetEvent"},
		"T__Sys__a4__g":  {"Flows::Message::sourceEvent", "T::Sys::a3::e"},
		"T__Sys__a4t__g": {"T::Sys::a3::e"},
		"T__Sys__b2__w":  {"T::Sys::r1::targetEvent"},
		"T__Sys__b4__q":  {"T::Sys::b2::sourceEvent"},
		"T__Sys__b4q__q": {"T::Sys::b2::sourceEvent"},
		"T__Sys__b4w__q": {"T::Sys::b2::sourceEvent", "T::Sys::b2::w"},
		"T__Sys__c3__q":  {"Flows::Message::targetEvent", "T::Sys::c2::x"},
		"T__Sys__c4__p":  {"T::Sys::c2::x2", "T::Sys::c3::q"},
		"T__Sys__c4s__p": {"Flows::Message::sourceEvent", "T::Sys::c3::q"},
		"T__Sys__d2__y":  {"Flows::Message::sourceEvent", "T::Sys::r2::x"},
		"T__Sys__d4__p":  {"T::Sys::d3::x2", "T::Sys::d3::y"},
		"T__Sys__d4y__p": {"T::Sys::d3::y"},
		"T__Sys__e2__z":  {"T::Sys::r2::x"},
		"T__Sys__e3__v":  {"T::Sys::e2::z", "T::Sys::r2::x2"},
		"T__Sys__f1__p":  {"T::Sys::a2::e", "T::Sys::b2::sourceEvent", "T::Sys::b2::targetEvent"},
		"T__Sys__f2__p":  {"T::Sys::a2::e", "T::Sys::b2::sourceEvent"},
		"T__Sys__f4__p":  {"T::Sys::c2::x", "T::Sys::c2::x2", "T::Sys::d2::y"},
		"T__Sys__f5__p":  {"T::Sys::c2::x", "T::Sys::d2::y"},
		"T__Sys__f6__p":  {"T::Sys::a3::e", "T::Sys::b2::sourceEvent"},
		"T__Sys__r2__x":  {"Flows::Message::sourceEvent"},
		"T__Sys__r2__x2": {"Flows::Message::targetEvent"},
	} {
		got := impliedRedefinedFeatures(r, id)
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// The event a general in between states with `to` is the one a clause naming it reaches, not the body event
// further up that it redefines.
func TestElementPropertiesAMessageClauseNamesTheEventAGeneralInBetweenStates(t *testing.T) {
	r := parseForElementProperties(t, `package Y {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message one2 of Sig { in event occurrence x; in event occurrence x2; }
			message mo :> one2 from a to b;
			message mo3 :> mo { in event occurrence q :>> targetEvent; }
			message mo5 :> mo3 { in event occurrence r :>> x2; }
		}
	}`)
	r.implied = true
	got := impliedRedefinedFeatures(r, "Y__Sys__mo5__r")
	slices.Sort(got)
	if want := []string{"Y::Sys::mo3::q", "Y::Sys::mo::x2"}; !slices.Equal(got, want) {
		t.Errorf("mo5::r redefines %v, want %v", got, want)
	}
}

// The `from` event of a general is named under that general though a body event of it bears the library
// event's name in the general's own namespace.
func TestElementPropertiesAMessageClauseNamesAGeneralsEventByQualifiedName(t *testing.T) {
	model := `package Z {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message mb3 :> base from b to c { in event occurrence w :>> targetEvent; }
			message mb5 :> mb3 { in event occurrence q :>> mb3::sourceEvent; }
			message mb6 :> mb3 { in event occurrence q :>> sourceEvent; }
		}
	}`
	r := parseForElementProperties(t, model)
	r.implied = true
	for _, id := range []string{"Z__Sys__mb5__q", "Z__Sys__mb6__q"} {
		got := impliedRedefinedFeatures(r, id)
		slices.Sort(got)
		if want := []string{"Z::Sys::mb3::sourceEvent"}; !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
	parsed, err := mustNewService(t, 10).ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: model}})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range parsed.GetDiagnostics() {
		if d.GetSeverity() == "error" && strings.Contains(d.GetMessage(), "unresolved reference") {
			t.Errorf("the model does not validate: %s", d.GetMessage())
		}
	}
}

// With two generals a clause naming the library event reaches the event of the first general, in the order
// written, whose chain states one, each general followed down before the next (KerML 8.2.3.5.4), as the
// pilot does: not the named event of a later general, nor the nearest event breadth-first.
func TestElementPropertiesAMessageClauseReadsItsGeneralsInTheOrderWritten(t *testing.T) {
	r := parseForElementProperties(t, `package V {
		item def Sig;
		part def Sys {
			part a; part b; part c;
			message base of Sig from a to b;
			message sb :> base from b to a;
			message sb2 :> sb { in event occurrence e :>> targetEvent; }
			message sb3 :> sb2 { in event occurrence f :>> targetEvent; }
			message sb5 :> sb3 from a to b;
			message tb :> base from c to a;
			message tb2 :> tb { in event occurrence e :>> targetEvent; }
			message tb3 :> tb2 { in event occurrence f :>> targetEvent; }
			message tb5 :> tb3 from a to c;
			message k4 :> tb5, base { in event occurrence g :>> targetEvent; }
			message k6 :> tb5, sb { in event occurrence g :>> targetEvent; }
			message n5 :> sb5;
			message k7 :> n5, tb5 { in event occurrence g :>> targetEvent; }
			message k1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
			message k2 :> tb5, sb5 { in event occurrence g :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string][]string{
		"V__Sys__k4__g": {"V__Sys__base_pend0", "V__Sys__tb5_pend0", "V__Sys__tb5_pend1"},
		"V__Sys__k6__g": {"V__Sys__sb_pend0", "V__Sys__tb5_pend0", "V__Sys__tb5_pend1"},
		"V__Sys__k7__g": {"V__Sys__sb5_pend0", "V__Sys__sb5_pend1", "V__Sys__tb5_pend0"},
		"V__Sys__k1__g": {"V__Sys__sb5_pend0", "V__Sys__sb5_pend1", "V__Sys__tb5_pend0"},
		"V__Sys__k2__g": {"V__Sys__sb5_pend0", "V__Sys__tb5_pend0", "V__Sys__tb5_pend1"},
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s redefines %v, want %v", id, got, want)
		}
	}
}

// A general's `from` or `to` event with no name is what `:>> targetEvent` reaches before the library's event,
// though it redefines another such event, and though a parameter of a general not on the way to it redefines it.
func TestElementPropertiesAMessageClauseReachesAnUnnamedEventThatRedefinesAnother(t *testing.T) {
	r := parseForElementProperties(t, `package I {
		item def Sig;
		part def Sys {
		    part a; part b; part c;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message x :> sb5 from b to c;
		    message y :> x { in event occurrence h :>> targetEvent; }
		    message tb :> base from c to a;
		    message tb2 :> tb { in event occurrence e :>> targetEvent; }
		    message tb5 :> tb2 from a to c;
		    message w1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
		    message w3 :> tb5, sb5 { in event occurrence g :>> targetEvent; }
		    message w4 :> w1, w3 { in event occurrence h :>> targetEvent; }
		    message d1 :> sb5 { in event occurrence d :>> targetEvent; }
		    message m2 :> d1 from b to c;
		    message m3 :> m2, tb5 { in event occurrence h :>> targetEvent; }
		    message m4 :> tb5, m2 { in event occurrence h :>> targetEvent; }
		    message w5 :> w3, w1 { in event occurrence h :>> targetEvent; }
		    message y2 :> y { in event occurrence h2 :>> targetEvent; }
		    message x2 :> x from a to b;
		    message y3 :> x2 { in event occurrence h :>> targetEvent; }
		    message y4 :> x2, w4 { in event occurrence h :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"I__Sys__y__h":  "I__Sys__x_pend1",
		"I__Sys__w4__h": "I__Sys__tb5_pend1",
		"I__Sys__w5__h": "I__Sys__sb5_pend1",
		"I__Sys__m3__h": "I__Sys__m2_pend1",
		"I__Sys__m4__h": "I__Sys__tb5_pend1",
		"I__Sys__y3__h": "I__Sys__x2_pend1",
		"I__Sys__y4__h": "I__Sys__x2_pend1",
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}

// Behind a general with two generals of its own, `:>> targetEvent` reaches the first event of the name that
// general passes on: an unnamed event one path to it redefines and another does not, and one written before
// a later general's event named `targetEvent`.
func TestElementPropertiesAMessageClauseReadsWhatAGeneralWithTwoGeneralsPassesOn(t *testing.T) {
	r := parseForElementProperties(t, `package L {
		item def Sig;
		part def Sys {
		    part a; part b; part c;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message tb :> base from c to a;
		    message tb2 :> tb { in event occurrence e :>> targetEvent; }
		    message tb5 :> tb2 from a to c;
		    message ub :> base from c to b;
		    message ub2 :> ub { in event occurrence e :>> sourceEvent; }
		    message ub5 :> ub2 from b to c;
		    message w1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
		    message w3 :> tb5, sb5 { in event occurrence g :>> targetEvent; }
		    message w4 :> w1, w3 { in event occurrence h :>> targetEvent; }
		    message w5 :> w3, w1 { in event occurrence h :>> targetEvent; }
		    message w6 :> w4, w5 { in event occurrence i :>> targetEvent; }
		    message w10 :> w4 { in event occurrence i :>> targetEvent; }
		    message w11 :> w5 { in event occurrence i :>> targetEvent; }
		    message v4 :> sb5, ub5 { in event occurrence g :>> sourceEvent; }
		    message v6 :> v4 { in event occurrence h :>> targetEvent; }
		    message n4 :> sb5, ub5;
		    message v9 :> n4 { in event occurrence h :>> targetEvent; }
		    message n5 :> ub5, sb5;
		    message v10 :> n5 { in event occurrence h :>> targetEvent; }
		    message d1 :> sb5, tb5 { in event occurrence g :>> targetEvent; }
		    message m2 :> d1 from b to c;
		    message m4 :> tb5, m2 { in event occurrence h :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"L__Sys__w10__i": "L__Sys__sb5_pend1",
		"L__Sys__w6__i":  "L__Sys__sb5_pend1",
		"L__Sys__w11__i": "L__Sys__tb5_pend1",
		"L__Sys__v6__h":  "L__Sys__sb5_pend1",
		"L__Sys__v9__h":  "L__Sys__sb5_pend1",
		"L__Sys__v10__h": "L__Sys__ub5_pend1",
		"L__Sys__m4__h":  "L__Sys__m2_pend1",
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}

// A member a general declares under the library event's name, parameter or not, is what `:>> targetEvent`
// reaches before an unnamed event that general inherits, and in the order written among generals.
func TestElementPropertiesAMessageClauseReachesAMemberAGeneralDeclaresUnderTheName(t *testing.T) {
	r := parseForElementProperties(t, `package X {
		item def Sig;
		part def Sys {
		    part a; part b; part c;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message q1 :> sb5 { event occurrence targetEvent; }
		    message p1 :> q1 { in event occurrence h :>> targetEvent; }
		    message n1 :> q1;
		    message p7 :> n1 { in event occurrence h :>> targetEvent; }
		    message p8 :> n1, sb5 { in event occurrence h :>> targetEvent; }
		    message p9 :> sb5, n1 { in event occurrence h :>> targetEvent; }
		    message q5 :> sb5 { ref occurrence targetEvent; }
		    message p5 :> q5 { in event occurrence h :>> targetEvent; }
		    message q3 :> sb5 { private event occurrence targetEvent; }
		    message p10 :> q3 { in event occurrence h :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"X__Sys__p1__h":  "X__Sys__q1__targetEvent",
		"X__Sys__p7__h":  "X__Sys__q1__targetEvent",
		"X__Sys__p8__h":  "X__Sys__q1__targetEvent",
		"X__Sys__p9__h":  "X__Sys__sb5_pend1",
		"X__Sys__p5__h":  "X__Sys__q5__targetEvent",
		"X__Sys__p10__h": "X__Sys__sb5_pend1",
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}

// A member a general declares under the name stops bearing it where a later message redefines it under
// another name: `:>> targetEvent` below that message reaches the unnamed event behind it again.
func TestElementPropertiesAMessageClauseReadsPastADeclaredMemberAGeneralRedefines(t *testing.T) {
	r := parseForElementProperties(t, `package R {
		item def Sig;
		part def Sys {
		    part a; part b; part c;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message q1 :> sb5 { event occurrence targetEvent; }
		    message q2 :> q1 { event occurrence te2 :>> q1::targetEvent; }
		    message p11 :> q2 { in event occurrence h :>> targetEvent; }
		    message q4 :> q1 { event occurrence te4 :>> targetEvent; }
		    message p12 :> q4 { in event occurrence h :>> targetEvent; }
		    message p13 :> q4, q1 { in event occurrence h :>> targetEvent; }
		    message p14 :> q1, q4 { in event occurrence h :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"R__Sys__p11__h": "R__Sys__sb5_pend1",
		"R__Sys__p12__h": "R__Sys__sb5_pend1",
		"R__Sys__p13__h": "R__Sys__sb5_pend1",
		"R__Sys__p14__h": "R__Sys__q1__targetEvent",
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}

// The library message's payload is no event: under two flow definitions `:>> payload` reaches it through the
// first one that passes it on, before a payload the second declares.
func TestElementPropertiesAMessageClauseReachesTheLibraryPayloadInTheOrderOfItsDefinitions(t *testing.T) {
	r := parseForElementProperties(t, `package R2 {
		flow def FN :> Flows::Message;
		flow def FP :> Flows::Message { ref item payload; }
		part def Sys {
		    part a; part b;
		    message m1 : FN, FP from a to b { ref item x :>> payload; }
		    message m2 : FP, FN from a to b { ref item x :>> payload; }
		}
	}`)
	r.implied = true
	for id, declared := range map[string]bool{"R2__Sys__m1__x": false, "R2__Sys__m2__x": true} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if slices.Contains(got, "R2__FP__payload") != declared {
			t.Errorf("%s redefines %v, want the payload FP declares among them: %v", id, got, declared)
		}
	}
}

// The event of the library message that a flow definition passes on is displaced by a later general's unnamed
// event at its place: a general typed by a flow definition that does not restate it leaves the name to that event.
func TestElementPropertiesAMessageClauseReachesTheLibraryEventAfterWhatItsGeneralsState(t *testing.T) {
	r := parseForElementProperties(t, `package P {
		item def Sig;
		flow def FE :> Flows::Message { in event occurrence s :>> sourceEvent; }
		flow def FN :> Flows::Message;
		flow def FQ :> Flows::Message { in event occurrence s :>> sourceEvent; in event occurrence targetEvent :>> Flows::Message::targetEvent; }
		part def Sys {
		    part a; part b; part c;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message ub :> base from c to b;
		    message ub2 :> ub { in event occurrence e :>> sourceEvent; }
		    message ub5 :> ub2 from b to c;
		    message n4 :> sb5, ub5;
		    message g1 : FN;
		    message n6 :> g1, sb5;
		    message e1 : FE :> n4 { in event occurrence i :>> targetEvent; }
		    message e2 : FE :> sb5 { in event occurrence i :>> targetEvent; }
		    message e3 : FN :> n4 { in event occurrence i :>> targetEvent; }
		    message e4 : FE :> sb5, ub5 { in event occurrence i :>> targetEvent; }
		    message e7 : FN :> ub5, sb5 { in event occurrence i :>> targetEvent; }
		    message f1 : FQ :> sb5 { in event occurrence i :>> targetEvent; }
		    message f3 :> g1, sb5 { in event occurrence i :>> targetEvent; }
		    message h1 :> n6 { in event occurrence i :>> targetEvent; }
		    message h9 : FN { in event occurrence i :>> targetEvent; }
		}
	}`)
	r.implied = true
	for id, want := range map[string]string{
		"P__Sys__e1__i": "P__Sys__sb5_pend1",
		"P__Sys__e2__i": "P__Sys__sb5_pend1",
		"P__Sys__e3__i": "P__Sys__sb5_pend1",
		"P__Sys__e4__i": "P__Sys__sb5_pend1",
		"P__Sys__e7__i": "P__Sys__ub5_pend1",
		"P__Sys__f1__i": "P__FQ__targetEvent",
		"P__Sys__f3__i": "P__Sys__sb5_pend1",
		"P__Sys__h1__i": "P__Sys__sb5_pend1",
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		if !slices.Contains(got, want) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}

// A flow definition that restates nothing passes on the event of the library message in its place among the
// generals: a member a later definition declares under the name does not displace it, an unnamed event does.
func TestElementPropertiesAMessageClauseReachesTheLibraryEventInTheOrderOfItsDefinitions(t *testing.T) {
	r := parseForElementProperties(t, `package N {
		item def Sig;
		flow def FN :> Flows::Message;
		flow def FT :> Flows::Message { event occurrence targetEvent; }
		flow def FS :> Flows::Message { event occurrence sourceEvent; }
		flow def FE :> Flows::Message { in event occurrence s :>> sourceEvent; }
		part def Sys {
		    part a; part b;
		    message base of Sig from a to b;
		    message sb :> base from b to a;
		    message sb2 :> sb { in event occurrence e :>> targetEvent; }
		    message sb5 :> sb2 from a to b;
		    message q1 :> sb5 { event occurrence targetEvent; }
		    message n1 : FN, FT from a to b { in event occurrence i :>> targetEvent; }
		    message n2 : FT, FN from a to b { in event occurrence i :>> targetEvent; }
		    message n3 : FN, FS from a to b { in event occurrence i :>> sourceEvent; }
		    message n4 : FS, FN from a to b { in event occurrence i :>> sourceEvent; }
		    message n8 : FN, FT { in event occurrence i :>> targetEvent; }
		    message n9 : FE, FT { in event occurrence i :>> targetEvent; }
		    message n12 : FN :> q1 { in event occurrence i :>> targetEvent; }
		    message n13 : FN, FT :> sb5 { in event occurrence i :>> targetEvent; }
		    message n14 : FT, FN :> sb5 { in event occurrence i :>> targetEvent; }
		    message g1 : FN, FT;
		    message n17 :> g1 { in event occurrence i :>> targetEvent; }
		}
	}`)
	r.implied = true
	const library = "the library event"
	for id, want := range map[string]string{
		"N__Sys__n1__i":  library,
		"N__Sys__n2__i":  "N__FT__targetEvent",
		"N__Sys__n3__i":  library,
		"N__Sys__n4__i":  "N__FS__sourceEvent",
		"N__Sys__n8__i":  library,
		"N__Sys__n9__i":  library,
		"N__Sys__n12__i": library,
		"N__Sys__n13__i": "N__Sys__sb5_pend1",
		"N__Sys__n14__i": "N__FT__targetEvent",
		"N__Sys__n17__i": library,
	} {
		var got []string
		for _, redefinition := range r.property(id, "ownedRedefinition").Values {
			for _, feature := range r.property(redefinition.GetElement().GetId(), "redefinedFeature").Values {
				got = append(got, feature.GetElement().GetId())
			}
		}
		stated := slices.ContainsFunc(got, func(id string) bool {
			return strings.HasPrefix(id, "N__FT__") || strings.HasPrefix(id, "N__FS__") || id == "N__Sys__sb5_pend1" || id == "N__Sys__q1__targetEvent"
		})
		if (want == library && stated) || (want != library && !slices.Contains(got, want)) {
			t.Errorf("%s redefines %v, want %s among them", id, got, want)
		}
	}
}
