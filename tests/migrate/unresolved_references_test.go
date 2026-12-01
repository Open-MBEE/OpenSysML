package migrate_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// A property redefining itself or a sibling of its own owner redefines nothing v2 can
// name: a feature redefines only an inherited one, so the redefinition is noted, not written.
func TestRedefinitionOfTheOwnersOwnFeatureIsNotWritten(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_sensor" name="Sensor"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_payload" name="Payload">
      <ownedAttribute xmi:type="uml:Property" xmi:id="_ps" name="ps" type="_sensor" aggregation="composite"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_uut" name="unit" type="_sensor" aggregation="composite">
        <redefinedProperty xmi:idref="_ps"/>
      </ownedAttribute>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_self" name="spare" type="_sensor" aggregation="composite">
        <redefinedProperty xmi:idref="_self"/>
      </ownedAttribute>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_special" name="Special">
      <generalization xmi:type="uml:Generalization" xmi:id="_g" general="_payload"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_inherited" name="scanner" type="_sensor" aggregation="composite">
        <redefinedProperty xmi:idref="_ps"/>
      </ownedAttribute>
    </packagedElement>`,
		`<sysml:Block xmi:id="_s1" base_Class="_sensor"/><sysml:Block xmi:id="_s2" base_Class="_payload"/><sysml:Block xmi:id="_s3" base_Class="_special"/>`)
	wantLine(t, r.Notation, "part unit : Sensor;")
	wantLine(t, r.Notation, "part spare : Sensor;")
	wantLine(t, r.Notation, "part scanner : Sensor :>> ps;")
	wantNote(t, r, "_uut", migrate.Approximated, "the redefinition of 'ps' is not written: 'Payload' declares it itself")
	wantNote(t, r, "_self", migrate.Approximated, "the redefinition of itself is not written: 'Payload' declares it itself")
	wantClean(t, "redefinition", r)
}

// A port typed by a block holds the block as one feature of the port's own name, so a
// connector end naming a port of that block reaches it through the held feature.
func TestConnectorEndThroughABlockTypedPortNamesTheHeldFeature(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_link" name="Link">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_cmd" name="cmd" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_radio" name="Radio">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_in" name="in" aggregation="composite"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_comms" name="Comms">
      <ownedAttribute xmi:type="uml:Port" xmi:id="_gnd" name="gnd" type="_link" aggregation="composite"/>
      <ownedAttribute xmi:type="uml:Property" xmi:id="_r" name="radio" type="_radio" aggregation="composite"/>
      <ownedConnector xmi:type="uml:Connector" xmi:id="_c" name="uplink">
        <end xmi:type="uml:ConnectorEnd" xmi:id="_e1" role="_cmd" partWithPort="_gnd"/>
        <end xmi:type="uml:ConnectorEnd" xmi:id="_e2" role="_in" partWithPort="_r"/>
      </ownedConnector>
    </packagedElement>`,
		`<sysml:Block xmi:id="_s1" base_Class="_link"/><sysml:Block xmi:id="_s2" base_Class="_radio"/><sysml:Block xmi:id="_s3" base_Class="_comms"/>`)
	wantLine(t, r.Notation, "connection uplink connect gnd.gnd.cmd to radio.'in';")
	wantClean(t, "nested port", r)
}

// An operation is an action usage inside its block, which nothing outside the block can
// type or subset: a refinement from one stays a dependency, with no usage written of it.
func TestRefinementFromAnOperationStaysADependency(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_sensor" name="Sensor">
      <ownedOperation xmi:type="uml:Operation" xmi:id="_op" name="sense"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_req" name="Sensing"/>
    <packagedElement xmi:type="uml:Abstraction" xmi:id="_refine" client="_op" supplier="_req"/>`,
		`<sysml:Block xmi:id="_s1" base_Class="_sensor"/>
  <sysml:Requirement xmi:id="_s2" base_Class="_req" id="R1" text="It senses."/>
  <sysml:Refine xmi:id="_s3" base_Abstraction="_refine"/>`)
	wantNoLine(t, r.Notation, "action sense : Sensor::sense;")
	if !strings.Contains(string(r.Notation), "dependency 'sense refines Sensing' from Sensor::sense to Sensing") {
		t.Errorf("the refinement is not written as a dependency:\n%s", r.Notation)
	}
	wantClean(t, "operation refinement", r)
}

// An operation whose method a state runs keeps its action def, so a refinement from it is
// still a connection between a usage of that def and one of the requirement.
func TestRefinementFromAnOperationKeepingItsDefIsAConnection(t *testing.T) {
	r := migrateDocument(t, doorOpenedByItsState+`
    <packagedElement xmi:type="uml:Class" xmi:id="_req" name="Opening"/>
    <packagedElement xmi:type="uml:Abstraction" xmi:id="_refine" client="_open" supplier="_req"/>`,
		doorOpenedByItsStateApplications+`
  <sysml:Requirement xmi:id="_s2" base_Class="_req" id="R1" text="It opens."/>
  <sysml:Refine xmi:id="_s3" base_Abstraction="_refine"/>`)
	wantLine(t, r.Notation, "action open : Door::Open;")
	wantLine(t, r.Notation, "connection 'Open refines Opening' connect open to Opening;")
	wantClean(t, "kept operation refinement", r)
}

// A refinement with several clients is one connection per pair, planned before any package
// is written: the package holding its ends may be written before the refinement's own.
func TestRefinementOfSeveralClientsIsWrittenInAnEarlierPackage(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Package" xmi:id="_ends" name="Ends">
      <packagedElement xmi:type="uml:Class" xmi:id="_cam" name="Camera"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_radar" name="Radar"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_req" name="Sensing"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Package" xmi:id="_rels" name="Relations">
      <packagedElement xmi:type="uml:Abstraction" xmi:id="_refine" client="_cam _radar" supplier="_req"/>
    </packagedElement>`,
		`<sysml:Block xmi:id="_s1" base_Class="_cam"/>
  <sysml:Block xmi:id="_s2" base_Class="_radar"/>
  <sysml:Requirement xmi:id="_s3" base_Class="_req" id="R1" text="It senses."/>
  <sysml:Refine xmi:id="_s4" base_Abstraction="_refine"/>`)
	wantLine(t, r.Notation, "connection 'Camera refines Sensing' connect camera to Sensing;")
	wantLine(t, r.Notation, "connection 'Radar refines Sensing' connect radar to Sensing;")
	wantClean(t, "multi-client refinement", r)
}

// The pairs of a named refinement are named when their connections are planned, and the
// report names each pair as it is written, a pair staying a dependency included.
func TestNamedRefinementOfSeveralClientsReportsThePairNamesWritten(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_sensor" name="Sensor">
      <ownedOperation xmi:type="uml:Operation" xmi:id="_op" name="sense"/>
    </packagedElement>
    <packagedElement xmi:type="uml:Class" xmi:id="_radar" name="Radar"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_cam" name="Camera"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_req" name="Sensing"/>
    <packagedElement xmi:type="uml:Abstraction" xmi:id="_refine" name="Senses" client="_op _radar _cam" supplier="_req"/>`,
		`<sysml:Block xmi:id="_s1" base_Class="_sensor"/>
  <sysml:Block xmi:id="_s2" base_Class="_radar"/>
  <sysml:Block xmi:id="_s5" base_Class="_cam"/>
  <sysml:Requirement xmi:id="_s3" base_Class="_req" id="R1" text="It senses."/>
  <sysml:Refine xmi:id="_s4" base_Abstraction="_refine"/>`)
	wantLine(t, r.Notation, "dependency 'Senses 3' from Sensor::sense to Sensing {")
	wantLine(t, r.Notation, "connection Senses connect radar to Sensing {")
	wantLine(t, r.Notation, "connection 'Senses 2' connect camera to Sensing {")
	for _, note := range []string{"pair 1 is named Senses 3", "pair 3 is named Senses 2"} {
		wantNote(t, r, "_refine", migrate.Approximated, note)
	}
	for _, e := range entriesFor(r, "_refine") {
		if strings.Contains(e.Note, "pair 2 is named") {
			t.Errorf("pair 2 keeps the refinement's name, but the report says: %s", e.Note)
		}
	}
	wantClean(t, "named multi-client refinement", r)
}

// A named dependency that both refines and derives is written as a derivation beside its
// planned connection, which must not share the one name.
func TestNamedRefinementThatAlsoDerivesTakesTwoNames(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_child" name="Child"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_parent" name="Parent"/>
    <packagedElement xmi:type="uml:Abstraction" xmi:id="_link" name="Link" client="_child" supplier="_parent"/>`,
		`<sysml:Requirement xmi:id="_s1" base_Class="_child" id="R1" text="Child."/>
  <sysml:Requirement xmi:id="_s2" base_Class="_parent" id="R2" text="Parent."/>
  <sysml:Refine xmi:id="_s3" base_Abstraction="_link"/>
  <sysml:DeriveReqt xmi:id="_s4" base_Abstraction="_link"/>`)
	wantLine(t, r.Notation, "connection def 'Link 2' :> RequirementDerivation::Derivation {")
	wantLine(t, r.Notation, "connection Link connect Child to Parent {")
	wantClean(t, "refine and derive", r)
}

// The name made up for the derivation is not one an earlier reference in the package
// resolves in an enclosing scope, which the derivation would capture.
func TestGeneratedDerivationNameDoesNotCaptureAnEarlierReference(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_outer" name="Link 2"/>
    <packagedElement xmi:type="uml:Package" xmi:id="_p" name="P">
      <packagedElement xmi:type="uml:Class" xmi:id="_child" name="Child"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_parent" name="Parent"/>
      <packagedElement xmi:type="uml:Dependency" xmi:id="_dep" name="Uses" client="_child" supplier="_outer"/>
      <packagedElement xmi:type="uml:Abstraction" xmi:id="_link" name="Link" client="_child" supplier="_parent"/>
    </packagedElement>`,
		`<sysml:Requirement xmi:id="_s1" base_Class="_child" id="R1" text="Child."/>
  <sysml:Requirement xmi:id="_s2" base_Class="_parent" id="R2" text="Parent."/>
  <sysml:Requirement xmi:id="_s5" base_Class="_outer" id="R3" text="Outer."/>
  <sysml:Refine xmi:id="_s3" base_Abstraction="_link"/>
  <sysml:DeriveReqt xmi:id="_s4" base_Abstraction="_link"/>`)
	wantLine(t, r.Notation, "dependency Uses from Child to 'Link 2';")
	wantLine(t, r.Notation, "connection def 'Link 3' :> RequirementDerivation::Derivation {")
	wantClean(t, "generated derivation name", r)
}

// Nor is it the name of an imported member, which an expression copied from the model
// may name and the derivation would hide.
func TestGeneratedDerivationNameDoesNotHideAnImportedMember(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Package" xmi:id="_lib" name="Modes">
      <packagedElement xmi:type="uml:Enumeration" xmi:id="_mode" name="Link 2">
        <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_track" name="TRACK"/>
      </packagedElement>
    </packagedElement>
    <packagedElement xmi:type="uml:Package" xmi:id="_sys" name="System">
      <packageImport xmi:type="uml:PackageImport" xmi:id="_imp" importedPackage="_lib"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_car" name="Car">
        <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="mode" type="_mode"/>
        <ownedRule xmi:type="uml:Constraint" xmi:id="_r1" name="tracking" constrainedElement="_car">
          <specification xmi:type="uml:OpaqueExpression" xmi:id="_sp1"><body>mode == 'Link 2'::TRACK</body></specification>
        </ownedRule>
      </packagedElement>
      <packagedElement xmi:type="uml:Class" xmi:id="_child" name="Child"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_parent" name="Parent"/>
      <packagedElement xmi:type="uml:Abstraction" xmi:id="_link" name="Link" client="_child" supplier="_parent"/>
    </packagedElement>`, `
  <sysml:ValueType xmi:id="_s0" base_DataType="_mode"/>
  <sysml:Block xmi:id="_s2" base_Class="_car"/>
  <sysml:Requirement xmi:id="_q1" base_Class="_child" id="R1" text="Child."/>
  <sysml:Requirement xmi:id="_q2" base_Class="_parent" id="R2" text="Parent."/>
  <sysml:Refine xmi:id="_q3" base_Abstraction="_link"/>
  <sysml:DeriveReqt xmi:id="_q4" base_Abstraction="_link"/>`)
	wantLine(t, r.Notation, "connection def 'Link 3' :> RequirementDerivation::Derivation {")
	wantClean(t, "imported member", r)
}

// Nor is it a name a package nested in the scope imports, when a member of an enclosing
// scope already holds the first suffix.
func TestGeneratedDerivationNameDoesNotHideAMemberImportedBelow(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Class" xmi:id="_outer" name="Link 2"/>
    <packagedElement xmi:type="uml:Package" xmi:id="_lib" name="Modes">
      <packagedElement xmi:type="uml:Enumeration" xmi:id="_mode" name="Link 3">
        <ownedLiteral xmi:type="uml:EnumerationLiteral" xmi:id="_track" name="TRACK"/>
      </packagedElement>
    </packagedElement>
    <packagedElement xmi:type="uml:Package" xmi:id="_sys" name="System">
      <packagedElement xmi:type="uml:Package" xmi:id="_inner" name="Inner">
        <packageImport xmi:type="uml:PackageImport" xmi:id="_imp" importedPackage="_lib"/>
        <packagedElement xmi:type="uml:Class" xmi:id="_car" name="Car">
          <ownedAttribute xmi:type="uml:Property" xmi:id="_m_prop" name="mode" type="_mode"/>
          <ownedRule xmi:type="uml:Constraint" xmi:id="_r1" name="tracking" constrainedElement="_car">
            <specification xmi:type="uml:OpaqueExpression" xmi:id="_sp1"><body>mode == 'Link 3'::TRACK</body></specification>
          </ownedRule>
        </packagedElement>
      </packagedElement>
      <packagedElement xmi:type="uml:Class" xmi:id="_child" name="Child"/>
      <packagedElement xmi:type="uml:Class" xmi:id="_parent" name="Parent"/>
      <packagedElement xmi:type="uml:Abstraction" xmi:id="_link" name="Link" client="_child" supplier="_parent"/>
    </packagedElement>`, `
  <sysml:ValueType xmi:id="_s0" base_DataType="_mode"/>
  <sysml:Block xmi:id="_s2" base_Class="_car"/>
  <sysml:Requirement xmi:id="_q1" base_Class="_child" id="R1" text="Child."/>
  <sysml:Requirement xmi:id="_q2" base_Class="_parent" id="R2" text="Parent."/>
  <sysml:Requirement xmi:id="_q5" base_Class="_outer" id="R3" text="Outer."/>
  <sysml:Refine xmi:id="_q3" base_Abstraction="_link"/>
  <sysml:DeriveReqt xmi:id="_q4" base_Abstraction="_link"/>`)
	wantLine(t, r.Notation, "connection def 'Link 4' :> RequirementDerivation::Derivation {")
	wantClean(t, "member imported below", r)
}

// A transition out of a region of an orthogonal state into a nested state is declared in
// the state's own body, so a diagram's route names it there and not in the region.
func TestRouteOfARelocatedTransitionNamesTheScopeDeclaringIt(t *testing.T) {
	const members = `
    <packagedElement xmi:type="uml:Signal" xmi:id="_stop" name="Stop"/>
    <packagedElement xmi:type="uml:SignalEvent" xmi:id="_stopEvent" name="stopEvent" signal="_stop"/>
    <packagedElement xmi:type="uml:Class" xmi:id="_plant" name="Plant">
      <ownedBehavior xmi:type="uml:StateMachine" xmi:id="_life" name="Life">
        <region xmi:type="uml:Region" xmi:id="_main" name="main">
          <subvertex xmi:type="uml:Pseudostate" xmi:id="_init" kind="initial"/>
          <subvertex xmi:type="uml:State" xmi:id="_on" name="On">
            <region xmi:type="uml:Region" xmi:id="_r1" name="r1">
              <subvertex xmi:type="uml:Pseudostate" xmi:id="_r1Init" kind="initial"/>
              <subvertex xmi:type="uml:State" xmi:id="_run" name="Run"/>
              <subvertex xmi:type="uml:State" xmi:id="_parked" name="Parked">
                <region xmi:type="uml:Region" xmi:id="_parkedRegion" name="parked">
                  <subvertex xmi:type="uml:Pseudostate" xmi:id="_parkedInit" kind="initial"/>
                  <subvertex xmi:type="uml:State" xmi:id="_ready" name="Ready"/>
                  <transition xmi:type="uml:Transition" xmi:id="_enterReady" source="_parkedInit" target="_ready"/>
                </region>
              </subvertex>
              <transition xmi:type="uml:Transition" xmi:id="_enterRun" source="_r1Init" target="_run"/>
              <transition xmi:type="uml:Transition" xmi:id="_leaveRun" source="_run" target="_ready">
                <trigger xmi:type="uml:Trigger" xmi:id="_stopTrigger" event="_stopEvent"/>
              </transition>
            </region>
            <region xmi:type="uml:Region" xmi:id="_r2" name="r2">
              <subvertex xmi:type="uml:Pseudostate" xmi:id="_r2Init" kind="initial"/>
              <subvertex xmi:type="uml:State" xmi:id="_idle" name="Idle"/>
              <transition xmi:type="uml:Transition" xmi:id="_enterIdle" source="_r2Init" target="_idle"/>
            </region>
          </subvertex>
          <transition xmi:type="uml:Transition" xmi:id="_enterOn" source="_init" target="_on"/>
        </region>
      </ownedBehavior>
    </packagedElement>
    <xmi:Extension extender="Example UML Tool 1.0">
      <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="_diag_life" name="Life States" ownerOfDiagram="_life">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject xmlns:diagram="http://www.example.com/tool/diagram" type="SysML State Machine Diagram" umlType="State Machine Diagram">
                <diagramContents>
                  <usedElements>_on</usedElements>
                  <usedElements>_run</usedElements>
                  <usedElements>_parked</usedElements>
                  <usedElements>_ready</usedElements>
                  <usedElements>_leaveRun</usedElements>
                </diagramContents>
                <binaryObject streamContentID="BINARY-transition_relocation_route"/>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
      </modelExtension>
    </xmi:Extension>`
	v1 := document(members, `<sysml:Block xmi:id="_plantBlock" base_Class="_plant"/>`)
	r, err := migrate.MigrateOptions("t.xmi", streamArchiveOf(t, "transition_relocation_route", v1), migrate.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l := r.Report.Layout; l == nil || l.RoutesWritten != 1 {
		t.Fatalf("layout summary = %+v, want the transition's one route written", l)
	}
	wantLine(t, r.Notation, "metadata DiagramLayout::Route about Plant::Life::On::'regions.r1.Run accept Stop then regions.r1.Parked.parked.Ready' { points = (160, 140, 380, 140); }")
	wantClean(t, "relocated transition route", r)
}

// Only the verified requirements of a test case are written, so a diagram of a
// test-case activity exposes none of the nodes its verification leaves undeclared.
func TestDiagramOfATestCaseActivityExposesNoUnwrittenNode(t *testing.T) {
	r := migrateDocument(t, `
    <packagedElement xmi:type="uml:Activity" xmi:id="_step" name="Measure"/>
    <packagedElement xmi:type="uml:Activity" xmi:id="_tc" name="Check Range">
      <node xmi:type="uml:InitialNode" xmi:id="_init"/>
      <node xmi:type="uml:CallBehaviorAction" xmi:id="_call" behavior="_step"/>
      <edge xmi:type="uml:ControlFlow" xmi:id="_f" source="_init" target="_call"/>
    </packagedElement>
    <xmi:Extension extender="Example UML Tool 1.0">
      <modelExtension>
        <ownedDiagram xmi:type="uml:Diagram" xmi:id="_d" name="Check Range Flow" ownerOfDiagram="_tc">
          <xmi:Extension extender="Example UML Tool 1.0">
            <diagramRepresentation>
              <diagram:DiagramRepresentationObject xmlns:diagram="http://www.example.com/tool/diagram" type="SysML Activity Diagram" umlType="Activity Diagram">
                <diagramContents>
                  <usedElements>_init</usedElements>
                  <usedElements>_call</usedElements>
                  <usedElements>_f</usedElements>
                </diagramContents>
              </diagram:DiagramRepresentationObject>
            </diagramRepresentation>
          </xmi:Extension>
        </ownedDiagram>
      </modelExtension>
    </xmi:Extension>`,
		`<sysml:TestCase xmi:id="_s1" base_Behavior="_tc"/>`)
	wantLine(t, r.Notation, "verification def 'Check Range'")
	if strings.Contains(string(r.Notation), "expose call") {
		t.Errorf("the view exposes a node the verification does not declare:\n%s", r.Notation)
	}
	wantClean(t, "test case diagram", r)
}
