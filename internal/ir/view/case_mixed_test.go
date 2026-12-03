package view

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

func TestCaseAndMixedKindsSupportGraphForms(t *testing.T) {
	for _, kind := range []Kind{KindCase, KindMixed} {
		if !kind.Supported() || !kind.SupportsDirection() {
			t.Errorf("%s is not a supported directional kind", kind)
		}
		listed := false
		for _, candidate := range Kinds() {
			listed = listed || candidate == kind
		}
		if !listed {
			t.Errorf("%s is absent from Kinds()", kind)
		}
		if kind.MachineForm() != FormMermaid {
			t.Errorf("%s machine form = %s, want mermaid", kind, kind.MachineForm())
		}
		for _, form := range []Form{FormText, FormMermaid, FormDot, FormPlantUML} {
			if !kind.SupportsForm(form) {
				t.Errorf("%s does not support %s", kind, form)
			}
		}
		for _, form := range []Form{FormMarkdown, FormCSV, FormTSV} {
			if kind.SupportsForm(form) {
				t.Errorf("%s supports %s", kind, form)
			}
			rendering := &Rendering{Kind: kind}
			if _, err := rendering.Write(form); !errors.Is(err, ErrWrongForm) {
				t.Errorf("%s written as %s: error = %v, want ErrWrongForm", kind, form, err)
			}
		}
	}
	if got := string(KindCase); got != "case" {
		t.Errorf("KindCase = %q", got)
	}
	if got := string(KindMixed); got != "mixed" {
		t.Errorf("KindMixed = %q", got)
	}
	for kind, want := range map[EdgeKind]string{
		EdgeComposition: "composition", EdgeAssociation: "association", EdgeInclude: "include",
		EdgeAnchor: "anchor", EdgeTyping: "typing", EdgeSpecialization: "specialization",
		EdgeReference: "reference",
	} {
		if got := kind.String(); got != want {
			t.Errorf("%v.String() = %q, want %q", kind, got, want)
		}
	}
}

func TestCaseViewSelectionAndRelationships(t *testing.T) {
	rendering := render(t, "case.sysml", "CaseExamples::caseDiagram")
	if rendering.Kind != KindCase || rendering.View != "CaseExamples::caseDiagram" {
		t.Fatalf("rendering = kind %q view %q", rendering.Kind, rendering.View)
	}
	names := map[string][]*Node{}
	var visit func(*Node)
	visit = func(node *Node) {
		names[node.Name] = append(names[node.Name], node)
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, root := range rendering.Roots {
		visit(root)
	}
	for _, name := range []string{"CaseExamples::'Provide Transportation'", "CaseExamples::addFuel",
		"'enter vehicle'", "'Drive Vehicle'", "CaseExamples::FuelAnalysis", "CaseExamples::FuelVerification"} {
		if len(names[name]) == 0 {
			t.Errorf("case rendering has no node named %q; got %v", name, mapNodeNames(names))
		}
	}
	if len(names["CaseExamples::addFuel"]) != 1 {
		t.Errorf("included target appears %d times, want once", len(names["CaseExamples::addFuel"]))
	}
	var objectives []*Node
	for _, nodes := range names {
		for _, node := range nodes {
			if node.Kind == "objective" {
				objectives = append(objectives, node)
			}
		}
	}
	hasObjectiveDocumentation := false
	for _, objective := range objectives {
		hasObjectiveDocumentation = hasObjectiveDocumentation || strings.Contains(objective.Detail, "Transport the vehicle")
	}
	if !hasObjectiveDocumentation {
		t.Errorf("objective documentation is not on its node: %+v", objectives)
	}
	if len(rendering.Notes) != 0 {
		t.Errorf("objective documentation was put in layout notes: %+v", rendering.Notes)
	}
	edges := map[EdgeKind][]Edge{}
	for _, edge := range rendering.Edges {
		edges[edge.Kind] = append(edges[edge.Kind], edge)
	}
	for _, kind := range []EdgeKind{EdgeComposition, EdgeAssociation, EdgeInclude, EdgeAnchor} {
		if len(edges[kind]) == 0 {
			t.Errorf("case rendering has no %s edge", kind)
		}
	}
	var includedReference, includedDeclaration bool
	for _, edge := range edges[EdgeInclude] {
		if edge.Label != "«include»" {
			t.Errorf("include label = %q", edge.Label)
		}
		if len(names["CaseExamples::addFuel"]) == 1 && names["CaseExamples::addFuel"][0].ID == edge.To {
			includedReference = true
		}
		if len(names["'enter vehicle'"]) == 1 && names["'enter vehicle'"][0].ID == edge.To {
			includedDeclaration = true
		}
	}
	if !includedReference || !includedDeclaration {
		t.Errorf("include edges: reference=%t declaration=%t", includedReference, includedDeclaration)
	}
	for _, edge := range edges[EdgeAssociation] {
		if strings.Contains(edge.Label, "subject") && edge.Label != "«subject»" {
			t.Errorf("subject association label = %q", edge.Label)
		}
	}
	if !strings.Contains(rendering.Mermaid(), "flowchart LR\n") {
		t.Errorf("case Mermaid does not default to LR:\n%s", rendering.Mermaid())
	}
}

func TestCaseViewDefinitionSelectionAndEmptyNotice(t *testing.T) {
	rendering := render(t, "case.sysml", "CaseExamples::caseDefinition")
	if rendering.Kind != KindCase {
		t.Fatalf("CaseView selected kind %q, want case", rendering.Kind)
	}
	found := false
	for _, root := range rendering.Roots {
		if root.Name == "CaseExamples::'Provide Transportation'" {
			found = true
		}
	}
	if !found {
		t.Fatalf("CaseView has no case root: %+v", rendering.Roots)
	}

	r, idx := loadFixture(t, "case.sysml")
	tool := lookup(t, idx, "CaseExamples::Tool")
	empty, err := r.RenderExposed([]*symbols.Symbol{tool}, KindCase, "#case")
	if err != nil {
		t.Fatalf("RenderExposed: %v", err)
	}
	if len(empty.Notices) != 1 || !strings.Contains(empty.Notices[0], "holds no case; a case rendering does not show it") {
		t.Errorf("notice = %v", empty.Notices)
	}
}

func TestViewsDemoSelectsCaseAndMixedRenderings(t *testing.T) {
	content, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "views-demo.sysml"))
	if err != nil {
		t.Fatalf("read views demo: %v", err)
	}
	r, idx := loadSources(t, []string{"views-demo.sysml"}, [][]byte{content})
	for _, selection := range []struct {
		view string
		kind Kind
	}{
		{view: "LanderViews::useCases", kind: KindCase},
		{view: "LanderViews::mixedOverview", kind: KindMixed},
	} {
		view := lookup(t, idx, selection.view)
		kind, _, err := r.KindOf(view)
		if err != nil {
			t.Errorf("KindOf(%s): %v", selection.view, err)
		} else if kind != selection.kind {
			t.Errorf("KindOf(%s) = %s, want %s", selection.view, kind, selection.kind)
		}
		rendering, err := r.Render(view)
		if err != nil {
			t.Errorf("Render(%s): %v", selection.view, err)
			continue
		}
		assertRenderingEdgeEndpoints(t, rendering)
	}
}

func TestMixedViewContainsSharedKindsAndReferenceEdges(t *testing.T) {
	rendering := render(t, "mixed.sysml", "MixedExamples::mixedDiagram")
	if rendering.Kind != KindMixed || rendering.View != "MixedExamples::mixedDiagram" {
		t.Fatalf("rendering = kind %q view %q", rendering.Kind, rendering.View)
	}
	names := map[string][]*Node{}
	var visit func(*Node)
	visit = func(node *Node) {
		names[node.Name] = append(names[node.Name], node)
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, root := range rendering.Roots {
		visit(root)
	}
	for _, name := range []string{"MixedExamples::Plant", "pump", "MixedExamples::Modes",
		"MixedExamples::Operate", "Inspection", "operator", "MixedExamples::Ready", "ready"} {
		if len(names[name]) == 0 {
			t.Errorf("mixed rendering has no node named %q; got %v", name, mapNodeNames(names))
		}
	}
	kinds := map[EdgeKind]bool{}
	labels := map[string]bool{}
	for _, edge := range rendering.Edges {
		kinds[edge.Kind] = true
		labels[edge.Label] = true
	}
	for _, kind := range []EdgeKind{EdgeConnection, EdgeTyping, EdgeSpecialization, EdgePerform, EdgeExhibit, EdgeAssociation, EdgeAnchor} {
		if !kinds[kind] {
			t.Errorf("mixed rendering has no %s edge", kind)
		}
	}
	// A specialization carries no text of its own; Mermaid, with no triangle head, names it.
	if mermaid := rendering.Mermaid(); !strings.Contains(mermaid, "«specializes»") || labels["«specializes»"] {
		t.Errorf("specialization labels = %v in the model, Mermaid names it:\n%s", labels["«specializes»"], mermaid)
	}
	for _, label := range []string{"«perform»", "«exhibit»"} {
		if !labels[label] {
			t.Errorf("mixed rendering has no %s edge label", label)
		}
	}
	for _, usage := range []struct {
		name  string
		label string
	}{
		{name: "MixedExamples::Inspection::run", label: "«perform»"},
		{name: "MixedExamples::Inspection::mode", label: "«exhibit»"},
	} {
		nodes := names[usage.name]
		if len(nodes) == 0 {
			t.Errorf("mixed rendering has no reference usage %q; got %v", usage.name, mapNodeNames(names))
			continue
		}
		found := false
		for _, edge := range rendering.Edges {
			if (edge.Kind == EdgePerform || edge.Kind == EdgeExhibit) && edge.From == nodes[0].ID && edge.Label == usage.label {
				found = true
			}
			if edge.Kind == EdgeTyping && edge.From == nodes[0].ID {
				t.Errorf("%s usage has a duplicate typing edge: %+v", usage.name, edge)
			}
		}
		if !found {
			t.Errorf("%s usage has no %s reference edge", usage.name, usage.label)
		}
	}
	if len(names["ready"]) == 1 && len(names["MixedExamples::Ready"]) == 1 {
		from, to := names["ready"][0], names["MixedExamples::Ready"][0]
		found := false
		for _, edge := range rendering.Edges {
			if edge.Kind == EdgeTyping && edge.From == from.ID && edge.To == to.ID {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("nested state usage ready has no typing edge to its drawn definition")
		}
	}
	if !strings.Contains(rendering.Mermaid(), "flowchart TD\n") {
		t.Errorf("mixed Mermaid does not default to TD:\n%s", rendering.Mermaid())
	}
	focusedRenderer, focusedIndex := loadFixture(t, "mixed.sysml")
	pump := lookup(t, focusedIndex, "MixedExamples::Plant::pump")
	focused, err := focusedRenderer.RenderExposed([]*symbols.Symbol{pump}, KindMixed, "#mixed")
	if err != nil {
		t.Fatalf("RenderExposed(pump): %v", err)
	}
	for _, edge := range focused.Edges {
		if edge.Kind == EdgeTyping {
			t.Errorf("mixed rendering invented a typing edge without a drawn type: %+v", edge)
		}
	}
	dot, err := rendering.DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if strings.Contains(dot, "rankdir") {
		t.Errorf("mixed DOT states a default rankdir:\n%s", dot)
	}
}

func TestMixedInheritedRoleOccurrencesKeepTypingEdges(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-inherited-actor.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedInheritedActor::mixedView"))
	if err != nil {
		t.Fatalf("Render(mixedView): %v", err)
	}
	nodes := rendering.Data().Nodes
	nodesByKindAndName := map[string][]NodeData{}
	for _, node := range nodes {
		nodesByKindAndName[node.Kind+"\x00"+node.Name] = append(nodesByKindAndName[node.Kind+"\x00"+node.Name], node)
	}
	drivers := nodesByKindAndName["actor\x00driver"]
	vehicles := nodesByKindAndName["subject\x00vehicle"]
	people := nodesByKindAndName["part def\x00MixedInheritedActor::Person"]
	vehicleDefs := nodesByKindAndName["part def\x00MixedInheritedActor::Vehicle"]
	if len(drivers) != 2 || len(vehicles) != 2 {
		t.Fatalf("drawn inherited roles: drivers=%d subjects=%d, want two each", len(drivers), len(vehicles))
	}
	if len(people) != 1 || len(vehicleDefs) != 1 {
		t.Fatalf("drawn definitions: Person=%d Vehicle=%d, want one each", len(people), len(vehicleDefs))
	}
	for _, tc := range []struct {
		name    string
		sources []NodeData
		target  NodeData
	}{
		{name: "driver", sources: drivers, target: people[0]},
		{name: "vehicle", sources: vehicles, target: vehicleDefs[0]},
	} {
		for _, source := range tc.sources {
			count := 0
			for _, edge := range rendering.Edges {
				if edge.Kind == EdgeTyping && edge.From == source.ID && edge.To == tc.target.ID {
					count++
				}
			}
			if count != 1 {
				t.Errorf("%s node %s has %d typing edges to %s, want one", tc.name, source.ID, count, tc.target.ID)
			}
			dataCount := 0
			for _, edge := range rendering.Data().Edges {
				if edge.Kind == EdgeTyping && edge.From == source.ID && edge.To == tc.target.ID {
					dataCount++
				}
			}
			if dataCount != 1 {
				t.Errorf("data: %s node %s has %d typing edges to %s, want one", tc.name, source.ID, dataCount, tc.target.ID)
			}
		}
	}

	text := rendering.Text()
	if count := strings.Count(text, "  driver --:|> "); count != len(drivers) {
		t.Errorf("text has %d driver typing lines, want %d:\n%s", count, len(drivers), text)
	}
	if count := strings.Count(text, "  vehicle --:|> "); count != len(vehicles) {
		t.Errorf("text has %d subject typing lines, want %d:\n%s", count, len(vehicles), text)
	}

	mermaid := rendering.Mermaid()
	nested := rendering.nestedInSubgraphs(rendering.usedPorts(rendering.portView(PortsMinimal)))
	if got, want := mermaidEdges(mermaid), len(rendering.Edges)-len(nested); got != want {
		t.Errorf("Mermaid declares %d edges, want %d (the rendering's less the memberships its subgraphs nest):\n%s", got, want, mermaid)
	}
	for _, edge := range rendering.Edges {
		if edge.Kind == EdgeTyping && !strings.Contains(mermaid, edge.From+" -->|\"typing\"| "+edge.To) {
			t.Errorf("Mermaid omits typing edge %s -> %s:\n%s", edge.From, edge.To, mermaid)
		}
	}

	dot, err := rendering.DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	for _, edge := range rendering.Edges {
		if edge.Kind != EdgeTyping {
			continue
		}
		found := false
		for _, line := range strings.Split(dot, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), dotQuote(edge.From)+" -> "+dotQuote(edge.To)+" [") &&
				strings.Contains(line, "arrowhead=empty, class=definition") && !strings.Contains(line, "style=dashed") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("DOT omits styled typing edge %s -> %s:\n%s", edge.From, edge.To, dot)
		}
	}

	plantuml, err := rendering.PlantUML()
	if err != nil {
		t.Fatalf("PlantUML: %v", err)
	}
	checkPlantUMLSyntax(t, plantuml)
	checkPlantUMLRenders(t, plantuml)
	for _, edge := range rendering.Edges {
		if edge.Kind == EdgeTyping && !strings.Contains(plantuml, edge.From+" --:|> "+edge.To) {
			t.Errorf("PlantUML omits typing edge %s -> %s:\n%s", edge.From, edge.To, plantuml)
		}
	}

	caseRendering, err := renderer.Render(lookup(t, index, "MixedInheritedActor::caseView"))
	if err != nil {
		t.Fatalf("Render(caseView): %v", err)
	}
	caseNodes := map[string]NodeData{}
	caseDrivers := 0
	caseData := caseRendering.Data()
	for _, node := range caseData.Nodes {
		switch {
		case node.Kind == "use case def" && strings.HasSuffix(node.Name, "::A"):
			caseNodes["A"] = node
		case node.Kind == "use case def" && strings.HasSuffix(node.Name, "::B"):
			caseNodes["B"] = node
		case node.Kind == "actor" && node.Name == "driver":
			caseDrivers++
		}
	}
	if len(caseNodes) != 2 || caseDrivers != 2 {
		t.Errorf("case rendering has %d cases and %d drivers, want two each", len(caseNodes), caseDrivers)
	}
	for name, caseNode := range caseNodes {
		count := 0
		for _, edge := range caseRendering.Edges {
			if edge.Kind == EdgeAssociation && edge.To == caseNode.ID {
				for _, node := range caseData.Nodes {
					if node.Kind == "actor" && node.Name == "driver" && node.ID == edge.From {
						count++
					}
				}
			}
		}
		if count != 1 {
			t.Errorf("case %s has %d driver associations, want one", name, count)
		}
	}
}

func TestMixedInheritedReferencesFollowQualifiedCases(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-inherited-reference.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedInheritedReference::mixedView"))
	if err != nil {
		t.Fatalf("Render(mixedView): %v", err)
	}

	localName := func(name string) string {
		if index := strings.LastIndex(name, "::"); index >= 0 {
			return name[index+2:]
		}
		return name
	}
	checkEdges := func(nodes []NodeData, edges []Edge) {
		nodesByID := make(map[string]NodeData, len(nodes))
		caseNames := map[string]string{}
		typeIDs := map[string]string{}
		for _, node := range nodes {
			nodesByID[node.ID] = node
			switch node.Kind {
			case "use case def":
				caseNames[node.ID] = localName(node.Name)
			case "action def", "part def", "state def":
				typeIDs[localName(node.Name)] = node.ID
			}
		}
		roleCases := map[string]string{}
		for _, edge := range edges {
			if edge.Kind != EdgeAssociation {
				continue
			}
			if caseName := caseNames[edge.From]; caseName != "" {
				roleCases[edge.To] = caseName
			}
			if caseName := caseNames[edge.To]; caseName != "" {
				roleCases[edge.From] = caseName
			}
		}

		wantRoleTypes := map[string]string{
			"actor\x00driver": "Person",
			"subject\x00task": "Drive",
			"subject\x00mode": "Mode",
		}
		roleCounts := map[string]int{}
		for _, node := range nodes {
			typeName := wantRoleTypes[node.Kind+"\x00"+node.Name]
			if typeName == "" {
				continue
			}
			roleCounts[node.Kind+"\x00"+node.Name]++
			if roleCases[node.ID] == "" {
				t.Errorf("%s node %s has no case association", node.Name, node.ID)
			}
			count := 0
			for _, edge := range edges {
				if edge.Kind == EdgeTyping && edge.From == node.ID && edge.To == typeIDs[typeName] {
					count++
				}
			}
			if count != 1 {
				t.Errorf("%s node %s has %d typing edges to %s, want one", node.Name, node.ID, count, typeName)
			}
		}
		for role, want := range map[string]int{
			"actor\x00driver": 2,
			"subject\x00task": 2,
			"subject\x00mode": 2,
		} {
			if roleCounts[role] != want {
				t.Errorf("drawn %s occurrences = %d, want %d", strings.ReplaceAll(role, "\x00", " "), roleCounts[role], want)
			}
		}

		wantReferences := map[string]map[string]int{
			"sysA":   {"A": 1},
			"sysB":   {"B": 1},
			"sysAll": {"A": 1, "B": 1},
			"sysC":   {"C": 1},
		}
		wantLabels := map[string]string{
			"sysA": "«perform»", "sysB": "«perform»", "sysAll": "«perform»", "sysC": "«exhibit»",
		}
		gotReferences := map[string]map[string]int{}
		for _, edge := range edges {
			if edge.Kind != EdgePerform && edge.Kind != EdgeExhibit {
				continue
			}
			sourcePart := ""
			for node, ok := nodesByID[edge.From]; ok; node, ok = nodesByID[node.Parent] {
				if node.Kind != "part" {
					continue
				}
				name := localName(node.Name)
				if _, expected := wantReferences[name]; expected {
					sourcePart = name
					break
				}
			}
			if sourcePart == "" {
				t.Errorf("reference edge %s -> %s has no expected system-part source", edge.From, edge.To)
				continue
			}
			if edge.Label != wantLabels[sourcePart] {
				t.Errorf("%s reference label = %q, want %q", sourcePart, edge.Label, wantLabels[sourcePart])
			}
			targetCase := roleCases[edge.To]
			if targetCase == "" {
				t.Errorf("%s reference target %s has no case association", sourcePart, edge.To)
				continue
			}
			targetName := localName(nodesByID[edge.To].Name)
			wantTargetName := "task"
			if sourcePart == "sysC" {
				wantTargetName = "mode"
			}
			if targetName != wantTargetName {
				t.Errorf("%s reference targets %s, want %s", sourcePart, targetName, wantTargetName)
			}
			if gotReferences[sourcePart] == nil {
				gotReferences[sourcePart] = map[string]int{}
			}
			gotReferences[sourcePart][targetCase]++
		}
		for source, targets := range wantReferences {
			for target, count := range targets {
				if gotReferences[source][target] != count {
					t.Errorf("%s has %d reference edges to case %s, want %d", source, gotReferences[source][target], target, count)
				}
			}
			for target, count := range gotReferences[source] {
				if targets[target] != count {
					t.Errorf("%s has unexpected reference edges to case %s: %d", source, target, count)
				}
			}
		}
	}

	data := rendering.Data()
	checkEdges(data.Nodes, rendering.Edges)
	dataEdges := make([]Edge, 0, len(data.Edges))
	for _, edge := range data.Edges {
		dataEdges = append(dataEdges, Edge{From: edge.From, To: edge.To, Kind: edge.Kind, Label: edge.Label})
	}
	checkEdges(data.Nodes, dataEdges)

	text := textWithQualifiers(t, rendering)
	wantTextEdges := map[string]int{}
	for _, edge := range rendering.Edges {
		if edge.Kind != EdgePerform && edge.Kind != EdgeExhibit {
			continue
		}
		source, target := "", ""
		for _, node := range data.Nodes {
			switch node.ID {
			case edge.From:
				source = node.Name
				if source == "" {
					source = node.Kind + " " + node.ID
				}
			case edge.To:
				target = node.Name
				if target == "" {
					target = node.Kind + " " + node.ID
				}
			}
		}
		wantTextEdges["  "+source+" -> "+target+": "+edge.Label]++
	}
	gotTextEdges := map[string]int{}
	for _, line := range strings.Split(text, "\n") {
		if _, expected := wantTextEdges[line]; expected {
			gotTextEdges[line]++
		}
	}
	for line, count := range wantTextEdges {
		if gotTextEdges[line] != count {
			t.Errorf("text renders reference line %q %d times, want %d:\n%s", line, gotTextEdges[line], count, text)
		}
	}

	mermaid := rendering.Mermaid()
	nested := rendering.nestedInSubgraphs(rendering.usedPorts(rendering.portView(PortsMinimal)))
	if got, want := mermaidEdges(mermaid), len(rendering.Edges)-len(nested); got != want {
		t.Errorf("Mermaid declares %d edges, want %d (the rendering's less the memberships its subgraphs nest):\n%s", got, want, mermaid)
	}
	for _, edge := range rendering.Edges {
		if (edge.Kind == EdgePerform || edge.Kind == EdgeExhibit) && !strings.Contains(mermaid, edge.From+" -->|\""+mermaidText(edge.Label)+"\"| "+edge.To) {
			t.Errorf("Mermaid omits reference edge %s -> %s:\n%s", edge.From, edge.To, mermaid)
		}
	}

	dot, err := rendering.DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, dot)
	for _, edge := range rendering.Edges {
		if edge.Kind != EdgePerform && edge.Kind != EdgeExhibit {
			continue
		}
		found := false
		for _, line := range strings.Split(dot, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), dotQuote(edge.From)+" -> "+dotQuote(edge.To)+" [") &&
				strings.Contains(line, "arrowhead=vee") && !strings.Contains(line, "style=dashed") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("DOT omits reference edge %s -> %s:\n%s", edge.From, edge.To, dot)
		}
	}

	plantuml, err := rendering.PlantUML()
	if err != nil {
		t.Fatalf("PlantUML: %v", err)
	}
	checkPlantUMLSyntax(t, plantuml)
	checkPlantUMLRenders(t, plantuml)
	for _, edge := range rendering.Edges {
		if (edge.Kind == EdgePerform || edge.Kind == EdgeExhibit) && !strings.Contains(plantuml, edge.From+" --> "+edge.To) {
			t.Errorf("PlantUML omits reference edge %s -> %s:\n%s", edge.From, edge.To, plantuml)
		}
	}
}

func TestCaseAndMixedLayoutRoutesReachDrawnElements(t *testing.T) {
	caseRenderer, caseIndex := loadFixture(t, "case.sysml")
	caseView := lookup(t, caseIndex, "CaseExamples::caseLayout")
	caseElement := lookup(t, caseIndex, "CaseExamples::Provide Transportation")
	caseActor := lookup(t, caseIndex, "CaseExamples::Provide Transportation::driver")
	caseInclude := lookup(t, caseIndex, "CaseExamples::Provide Transportation::addFuel")
	caseDrawn, err := caseRenderer.DrawnIn(caseView)
	if err != nil {
		t.Fatalf("DrawnIn(caseLayout): %v", err)
	}
	if !caseDrawn.Node(caseElement) || !caseDrawn.Node(caseActor) ||
		caseDrawn.Node(caseInclude) || !caseDrawn.Edge(caseInclude) {
		t.Errorf("case drawing membership: case=%t actor=%t include-node=%t include-edge=%t",
			caseDrawn.Node(caseElement), caseDrawn.Node(caseActor),
			caseDrawn.Node(caseInclude), caseDrawn.Edge(caseInclude))
	}
	caseRendering, err := caseRenderer.Render(caseView)
	if err != nil {
		t.Fatalf("Render(caseLayout): %v", err)
	}
	if got := findNode(t, caseRendering.Roots, "CaseExamples::'Provide Transportation'").Geometry; got == nil || got.X != 40 || got.Y != 60 {
		t.Errorf("case layout geometry = %+v, want (40, 60)", got)
	}
	if got := routedEdges(caseRendering); len(got) != 1 || got[0].Kind != EdgeInclude ||
		!reflect.DeepEqual(got[0].Route, []Point{{60, 20}, {100, 60}}) {
		t.Errorf("case routes = %+v, want the included-case route", got)
	}

	mixedRenderer, mixedIndex := loadFixture(t, "mixed.sysml")
	mixedView := lookup(t, mixedIndex, "MixedExamples::mixedLayout")
	mixedCase := lookup(t, mixedIndex, "MixedExamples::Inspection")
	mixedActor := lookup(t, mixedIndex, "MixedExamples::Inspection::operator")
	mixedTyping := lookup(t, mixedIndex, "MixedExamples::Plant::pump")
	mixedDrawn, err := mixedRenderer.DrawnIn(mixedView)
	if err != nil {
		t.Fatalf("DrawnIn(mixedLayout): %v", err)
	}
	if !mixedDrawn.Node(mixedCase) || !mixedDrawn.Node(mixedActor) || !mixedDrawn.Edge(mixedTyping) {
		t.Errorf("mixed drawing membership: case=%t actor=%t typing=%t",
			mixedDrawn.Node(mixedCase), mixedDrawn.Node(mixedActor), mixedDrawn.Edge(mixedTyping))
	}
	mixedRendering, err := mixedRenderer.Render(mixedView)
	if err != nil {
		t.Fatalf("Render(mixedLayout): %v", err)
	}
	if got := findNode(t, mixedRendering.Roots, "Inspection").Geometry; got == nil || got.X != 50 || got.Y != 30 {
		t.Errorf("mixed case geometry = %+v, want (50, 30)", got)
	}
	// A Route about the usage steers its membership edge from the owner, as in
	// a tree; its typing from the usage to its definition carries none.
	pump := findNode(t, mixedRendering.Roots, "pump")
	var membershipRoute, typingRoute []Point
	for _, edge := range mixedRendering.Edges {
		switch {
		case edge.Kind == EdgeComposition && edge.To == pump.ID:
			membershipRoute = edge.Route
		case edge.Kind == EdgeTyping && edge.From == pump.ID:
			typingRoute = edge.Route
		}
	}
	if !reflect.DeepEqual(membershipRoute, []Point{{100, 40}, {140, 80}}) {
		t.Errorf("mixed membership route = %+v, want (100, 40) to (140, 80)", membershipRoute)
	}
	if typingRoute != nil {
		t.Errorf("mixed typing route = %+v, want none: the Route about pump steers its membership edge", typingRoute)
	}
}

func TestMixedDrawsCaseRolesAsNodesAndEdges(t *testing.T) {
	renderer, index := loadFixture(t, "case.sysml")
	caseElement := lookup(t, index, "CaseExamples::Provide Transportation")
	objective := (*symbols.Symbol)(nil)
	for _, member := range caseElement.Scope.AllMembers() {
		if semantics.IsObjectiveUsage(member) {
			objective = member
			break
		}
	}
	if objective == nil {
		t.Fatal("case fixture has no objective")
	}
	for _, sym := range []*symbols.Symbol{
		lookup(t, index, "CaseExamples::Provide Transportation::driver"),
		lookup(t, index, "CaseExamples::Provide Transportation::vehicle"),
		objective,
	} {
		node, edge := renderer.draws(KindMixed, sym)
		if !node || !edge {
			t.Errorf("mixed draws %s: node=%t edge=%t, want both", sym.Name, node, edge)
		}
	}
	var documentation *symbols.Symbol
	objective.Scope.ForEachMember(func(member *symbols.Symbol) bool {
		if member.Kind == symbols.SymbolDocumentation {
			documentation = member
			return false
		}
		return true
	})
	if documentation == nil {
		t.Fatal("objective has no documentation member")
	}
	if node, edge := renderer.draws(KindMixed, documentation); node || edge {
		t.Errorf("mixed draws objective documentation: node=%t edge=%t, want neither", node, edge)
	}
}

func TestCaseObjectiveDocumentationUsesRendererSourceText(t *testing.T) {
	renderer, index := loadFixture(t, "case.sysml")
	if renderer.model.SourceText() != nil {
		t.Fatal("NewRenderer set source text on the semantic model")
	}
	rendering, err := renderer.Render(lookup(t, index, "CaseExamples::caseDiagram"))
	if err != nil {
		t.Fatalf("Render(caseDiagram): %v", err)
	}
	found := false
	var visit func(*Node)
	visit = func(node *Node) {
		found = found || node.Kind == "objective" && strings.Contains(node.Detail, "Transport the vehicle")
		for _, child := range node.Children {
			visit(child)
		}
	}
	for _, root := range rendering.Roots {
		visit(root)
	}
	if !found {
		t.Fatal("objective documentation was not read from the renderer source lookup")
	}
	if renderer.model.SourceText() != nil {
		t.Fatal("rendering mutated semantic model source text")
	}
}

func TestCaseShapesAndEdgeLabelsAreKindScoped(t *testing.T) {
	for _, nodeKind := range []string{"use case", "actor", "subject", "objective"} {
		node := &Node{ID: "n0", Kind: nodeKind, Name: "Example"}
		for _, kind := range []Kind{KindTree, KindInterconnection} {
			labels := labelsOf([]*Node{node}, false, nil, AllShown())
			shape := mermaidNodeShape(kind, node, labels, Options{})
			if strings.Contains(shape, "([") || strings.Contains(shape, "notch-rect") {
				t.Errorf("%s Mermaid node kind %q uses a case-only shape: %s", kind, nodeKind, shape)
			}
			rendering := &Rendering{Kind: kind, Roots: []*Node{node}}
			dot, err := rendering.DOT()
			if err != nil {
				t.Fatalf("%s DOT: %v", kind, err)
			}
			var nodeAttributes string
			for _, line := range strings.Split(dot, "\n") {
				if strings.Contains(line, `"n0" [`) {
					nodeAttributes = line
					break
				}
			}
			for _, shape := range []string{"shape=ellipse", "shape=note", "shape=box"} {
				if strings.Contains(nodeAttributes, shape) {
					t.Errorf("%s DOT node kind %q uses case-only %s", kind, nodeKind, shape)
				}
			}
		}
	}
	for _, kind := range []Kind{KindCase, KindMixed} {
		for _, tc := range []struct {
			nodeKind string
			shape    string
		}{{"use case", "shape=ellipse"}, {"actor", "shape=box"}, {"subject", "shape=box"}, {"objective", "shape=note"}} {
			node := &Node{ID: "n0", Kind: tc.nodeKind, Name: "Example"}
			labels := labelsOf([]*Node{node}, false, nil, AllShown())
			if shape := mermaidNodeShape(kind, node, labels, Options{}); tc.nodeKind == "use case" && !strings.HasPrefix(shape, "([") ||
				tc.nodeKind == "objective" && !strings.Contains(shape, "notch-rect") {
				t.Errorf("%s Mermaid node kind %q has unexpected shape %q", kind, tc.nodeKind, shape)
			}
			rendering := &Rendering{Kind: kind, Roots: []*Node{node}}
			dot, err := rendering.DOT()
			if err != nil {
				t.Fatalf("%s DOT: %v", kind, err)
			}
			var nodeAttributes string
			for _, line := range strings.Split(dot, "\n") {
				if strings.Contains(line, `"n0" [`) {
					nodeAttributes = line
					break
				}
			}
			if !strings.Contains(nodeAttributes, tc.shape) {
				t.Errorf("%s DOT node kind %q attributes = %q, want %s", kind, tc.nodeKind, nodeAttributes, tc.shape)
			}
		}
	}
	if got := mermaidEdgeLabel(KindTree, Edge{Kind: EdgeComposition, Label: "b"}); got != "◆ b" {
		t.Errorf("tree composition label = %q, want the diamond a graph leads with", got)
	}
	if got := mermaidEdgeLabel(KindCase, Edge{Kind: EdgeComposition}); got != "«composition»" {
		t.Errorf("case composition label = %q", got)
	}
	if got := mermaidEdgeLabel(KindTree, Edge{Kind: EdgeTransition, Label: "ready"}); got != "ready" {
		t.Errorf("tree explicit edge label = %q, want ready", got)
	}
}

func TestCaseRenderingIncludesInheritedVisibleRoles(t *testing.T) {
	renderer, index := loadFixture(t, "view-role-inheritance.sysml")
	base := lookup(t, index, "RoleInheritance::Base")
	driver := lookup(t, index, "RoleInheritance::Base::driver")
	subject := lookup(t, index, "RoleInheritance::Base::s")
	ownedObjectives, inheritedObjectives := renderer.model.ObjectivesOf(base)
	if len(inheritedObjectives) != 0 || len(ownedObjectives) != 1 {
		t.Fatalf("Base objectives = %v, %v; want one owned objective", ownedObjectives, inheritedObjectives)
	}
	objective := ownedObjectives[0]

	rendering, err := renderer.Render(lookup(t, index, "RoleInheritance::trip"))
	if err != nil {
		t.Fatalf("Render(trip): %v", err)
	}
	tripNode := findNode(t, rendering.Roots, "RoleInheritance::Trip")
	driverNode := findNodeByOrigin(t, rendering.Roots, driver.Origin())
	subjectNode := findNodeByOrigin(t, rendering.Roots, subject.Origin())
	objectiveNode := findNodeByOrigin(t, rendering.Roots, objective.Origin())
	if driverNode.Kind != "actor" || subjectNode.Kind != "subject" || objectiveNode.Kind != "objective" {
		t.Fatalf("inherited role nodes = %q, %q, %q; want actor, subject, objective",
			driverNode.Kind, subjectNode.Kind, objectiveNode.Kind)
	}
	if !strings.Contains(objectiveNode.Detail, "Arrive safely.") {
		t.Errorf("inherited objective detail = %q, want its documentation", objectiveNode.Detail)
	}
	for _, want := range []struct {
		from, to string
		kind     EdgeKind
	}{
		{driverNode.ID, tripNode.ID, EdgeAssociation},
		{tripNode.ID, subjectNode.ID, EdgeAssociation},
		{tripNode.ID, objectiveNode.ID, EdgeAnchor},
	} {
		if !hasRenderingEdge(rendering, want.kind, want.from, want.to) {
			t.Errorf("rendering has no %s edge from %s to %s", want.kind, want.from, want.to)
		}
	}

	redefined, err := renderer.Render(lookup(t, index, "RoleInheritance::trip2"))
	if err != nil {
		t.Fatalf("Render(trip2): %v", err)
	}
	var drivers []*Node
	var visit func([]*Node)
	visit = func(nodes []*Node) {
		for _, node := range nodes {
			if node.Kind == "actor" && node.Name == "driver" {
				drivers = append(drivers, node)
			}
			visit(node.Children)
		}
	}
	visit(redefined.Roots)
	if len(drivers) != 1 {
		t.Errorf("Trip2 has %d driver nodes, want one: %+v", len(drivers), drivers)
	}

	plain, err := renderer.Render(lookup(t, index, "RoleInheritance::x"))
	if err != nil {
		t.Fatalf("Render(x): %v", err)
	}
	var plainRoleNodes []*Node
	var collectPlainRoles func([]*Node)
	collectPlainRoles = func(nodes []*Node) {
		for _, node := range nodes {
			if node.Kind == "objective" || node.Kind == "subject" {
				plainRoleNodes = append(plainRoleNodes, node)
			}
			collectPlainRoles(node.Children)
		}
	}
	collectPlainRoles(plain.Roots)
	if len(plainRoleNodes) != 0 {
		t.Errorf("role-free X has subject or objective nodes: %+v", plainRoleNodes)
	}
}

func TestMixedKeepsDeferredMembersUnderStructuralOwnerInSourceOrder(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::mixed"))
	if err != nil {
		t.Fatalf("Render(mixed): %v", err)
	}
	vehicle := findNode(t, rendering.Roots, "MixedReview::P::Vehicle")
	var childNames []string
	for _, child := range vehicle.Children {
		childNames = append(childNames, child.Name)
	}
	if want := []string{"MixedReview::P::Vehicle::Drive", "Wheel", "MixedReview::P::Vehicle::Brake"}; !reflect.DeepEqual(childNames, want) {
		t.Errorf("Vehicle children = %v, want source order %v", childNames, want)
	}
}

func TestMixedKeepsCaseRolesUnderStructuralOwner(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::caseOwnerView"))
	if err != nil {
		t.Fatalf("Render(caseOwnerView): %v", err)
	}
	vehicleSym := lookup(t, index, "MixedReview::CaseOwners::Vehicle")
	driveSym := lookup(t, index, "MixedReview::CaseOwners::Vehicle::Drive")
	driverSym := lookup(t, index, "MixedReview::CaseOwners::Vehicle::Drive::driver")
	subjectSym := lookup(t, index, "MixedReview::CaseOwners::Vehicle::Drive::v")
	nestedSym := lookup(t, index, "MixedReview::CaseOwners::Vehicle::Drive::nested")
	vehicle := findNodeByOrigin(t, rendering.Roots, symbolOrigin(vehicleSym))
	drive := findDirectChildByOrigin(t, vehicle, symbolOrigin(driveSym))
	driver := findDirectChildByOrigin(t, vehicle, symbolOrigin(driverSym))
	subject := findDirectChildByOrigin(t, vehicle, symbolOrigin(subjectSym))
	nested := findDirectChildByOrigin(t, vehicle, symbolOrigin(nestedSym))
	for _, edge := range []struct {
		kind     EdgeKind
		from, to *Node
	}{
		{EdgeAssociation, driver, drive},
		{EdgeAssociation, drive, subject},
		{EdgeComposition, drive, nested},
	} {
		if !hasRenderingEdge(rendering, edge.kind, edge.from.ID, edge.to.ID) {
			t.Errorf("rendering has no %s edge from %q to %q: %+v",
				edge.kind, edge.from.Name, edge.to.Name, rendering.Edges)
		}
	}
	assertRenderingEdgeEndpoints(t, rendering)
}

func TestMixedKeepsIncludedTargetInItsPackage(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::mixed"))
	if err != nil {
		t.Fatalf("Render(mixed): %v", err)
	}
	packageNode := findNode(t, rendering.Roots, "MixedReview::P")
	from := findNode(t, rendering.Roots, "A")
	to := findNode(t, rendering.Roots, "B")
	var targetIsChild bool
	for _, child := range packageNode.Children {
		targetIsChild = targetIsChild || child == to
	}
	if !targetIsChild {
		t.Error("included case B is not a child of its package P node")
	}
	if !hasRenderingEdge(rendering, EdgeInclude, from.ID, to.ID) {
		t.Errorf("rendering has no include edge from A to B: %+v", rendering.Edges)
	}
}

func TestMixedResolvesTransitiveIncludes(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::transitiveIncludes"))
	if err != nil {
		t.Fatalf("Render(transitiveIncludes): %v", err)
	}
	a := findNodeByOrigin(t, rendering.Roots, symbolOrigin(lookup(t, index, "MixedReview::P::A")))
	b := findNodeByOrigin(t, rendering.Roots, symbolOrigin(lookup(t, index, "MixedReview::P::B")))
	c := findNodeByOrigin(t, rendering.Roots, symbolOrigin(lookup(t, index, "MixedReview::P::C")))
	if !hasRenderingEdge(rendering, EdgeInclude, a.ID, b.ID) {
		t.Errorf("rendering has no include edge A→B: %+v", rendering.Edges)
	}
	if !hasRenderingEdge(rendering, EdgeInclude, b.ID, c.ID) {
		t.Errorf("rendering has no include edge B→C: %+v", rendering.Edges)
	}
	assertRenderingEdgeEndpoints(t, rendering)
}

func TestMixedDispatchesFallbackMembersToTheirBuilders(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::behaviorView"))
	if err != nil {
		t.Fatalf("Render(behaviorView): %v", err)
	}
	requirement := findNode(t, rendering.Roots, "MixedReview::Requirement")
	action := findNode(t, requirement.Children, "MixedReview::Requirement::a")
	start := findNode(t, action.Children, "start")
	step := findNode(t, action.Children, "'step'")
	if !hasRenderingEdge(rendering, EdgeSuccession, start.ID, step.ID) {
		t.Errorf("rendering has no start-to-step succession edge: %+v", rendering.Edges)
	}
}

func TestMixedBuildsStructuresQueuedByDeferredMembers(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-review.sysml")
	rendering, err := renderer.Render(lookup(t, index, "MixedReview::nestedStructuresView"))
	if err != nil {
		t.Fatalf("Render(nestedStructuresView): %v", err)
	}
	vehicle := findNodeByOrigin(t, rendering.Roots, symbolOrigin(lookup(t, index, "MixedReview::NestedStructures::Vehicle")))
	requirement := findDirectChildByOrigin(t, vehicle, symbolOrigin(lookup(t, index, "MixedReview::NestedStructures::Vehicle::R")))
	findDirectChildByOrigin(t, requirement, symbolOrigin(lookup(t, index, "MixedReview::NestedStructures::Vehicle::R::Inner")))
	assertRenderingEdgeEndpoints(t, rendering)
}

func TestMixedConnectsStructuresAcrossDeferredMembers(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-deferred-connector.sysml")
	rendering, err := renderer.Render(lookup(t, index, "DeferredConnector::connectorView"))
	if err != nil {
		t.Fatalf("Render(connectorView): %v", err)
	}
	vehicle := findNodeByOrigin(t, rendering.Roots, symbolOrigin(lookup(t, index, "DeferredConnector::Vehicle")))
	a := findDirectChildByOrigin(t, vehicle, symbolOrigin(lookup(t, index, "DeferredConnector::Vehicle::a")))
	requirement := findDirectChildByOrigin(t, vehicle, symbolOrigin(lookup(t, index, "DeferredConnector::Vehicle::r")))
	b := findDirectChildByOrigin(t, requirement, symbolOrigin(lookup(t, index, "DeferredConnector::Vehicle::r::b")))
	if !hasRenderingEdge(rendering, EdgeConnection, a.ID, b.ID) && !hasRenderingEdge(rendering, EdgeConnection, b.ID, a.ID) {
		t.Errorf("rendering has no connection edge between a and b: %+v", rendering.Edges)
	}
	assertRenderingEdgeEndpoints(t, rendering)
}

func TestMixedDoesNotDiscoverConnectorsInsideBehavior(t *testing.T) {
	renderer, index := loadFixture(t, "mixed-behavior-connector.sysml")
	rendering, err := renderer.Render(lookup(t, index, "BehaviorConnector::connectorView"))
	if err != nil {
		t.Fatalf("Render(connectorView): %v", err)
	}
	a := symbolOrigin(lookup(t, index, "BehaviorConnector::Vehicle::inspect::a"))
	b := symbolOrigin(lookup(t, index, "BehaviorConnector::Vehicle::inspect::b"))
	var visit func([]*Node)
	visit = func(nodes []*Node) {
		for _, node := range nodes {
			if node.Origin == a || node.Origin == b {
				t.Errorf("behavior-contained part %q was rendered as a mixed structural node", node.Name)
			}
			visit(node.Children)
		}
	}
	visit(rendering.Roots)
	for _, edge := range rendering.Edges {
		if edge.Kind == EdgeConnection {
			t.Errorf("mixed rendering emitted a connection edge from action-contained parts: %+v", edge)
		}
	}
	assertRenderingEdgeEndpoints(t, rendering)
}

func findNodeByOrigin(t *testing.T, roots []*Node, origin symbols.Origin) *Node {
	t.Helper()
	var found *Node
	var visit func([]*Node)
	visit = func(nodes []*Node) {
		for _, node := range nodes {
			if node.Origin == origin {
				found = node
				return
			}
			visit(node.Children)
			if found != nil {
				return
			}
		}
	}
	visit(roots)
	if found == nil {
		t.Fatalf("no node with source origin %+v", origin)
	}
	return found
}

func findDirectChildByOrigin(t *testing.T, parent *Node, origin symbols.Origin) *Node {
	t.Helper()
	for _, child := range parent.Children {
		if child.Origin == origin {
			return child
		}
	}
	t.Fatalf("no direct child of %q with source origin %+v", parent.Name, origin)
	return nil
}

func assertRenderingEdgeEndpoints(t *testing.T, rendering *Rendering) {
	t.Helper()
	ids := map[string]bool{}
	var visit func([]*Node)
	visit = func(nodes []*Node) {
		for _, node := range nodes {
			ids[node.ID] = true
			visit(node.Children)
		}
	}
	visit(rendering.Roots)
	for _, edge := range rendering.Edges {
		if !ids[edge.From] {
			t.Errorf("%s edge has no source node %q", edge.Kind, edge.From)
		}
		if !ids[edge.To] {
			t.Errorf("%s edge has no target node %q", edge.Kind, edge.To)
		}
	}
	for _, note := range rendering.Notes {
		for _, id := range []string{note.Anchor, note.EdgeFrom, note.EdgeTo} {
			if id != "" && !ids[id] {
				t.Errorf("note %q is anchored at no node %q", note.Text, id)
			}
		}
	}
}

func hasRenderingEdge(rendering *Rendering, kind EdgeKind, from, to string) bool {
	for _, edge := range rendering.Edges {
		if edge.Kind == kind && edge.From == from && edge.To == to {
			return true
		}
	}
	return false
}

func TestPlantUMLRelationshipGuillemetsAreEscaped(t *testing.T) {
	for _, test := range []struct {
		file string
		view string
		want []string
	}{
		{file: "case.sysml", view: "CaseExamples::caseDiagram", want: []string{"subject", "include"}},
		{file: "mixed.sysml", view: "MixedExamples::mixedDiagram", want: []string{"perform", "exhibit"}},
	} {
		rendering := render(t, test.file, test.view)
		plantuml, err := rendering.PlantUML()
		if err != nil {
			t.Fatalf("PlantUML(%s): %v", test.view, err)
		}
		for _, label := range test.want {
			escaped := "<U+00AB>" + label + "<U+00BB>"
			if !strings.Contains(plantuml, escaped) {
				t.Errorf("%s PlantUML omits escaped label %s:\n%s", test.view, escaped, plantuml)
			}
		}
	}
}

func mapNodeNames(nodes map[string][]*Node) []string {
	names := make([]string, 0, len(nodes))
	for name := range nodes {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// TestEdgeKindNamesEveryKind checks every edge kind has a name of its own, so a
// kind added without one cannot render as a bare "edge".
func TestEdgeKindNamesEveryKind(t *testing.T) {
	for kind := EdgeConnection; kind < edgeKindCount; kind++ {
		if got := kind.String(); got == "edge" || got == "" {
			t.Errorf("EdgeKind(%d).String() = %q, want a name of its own", int(kind), got)
		}
	}
	if got := EdgeKind(edgeKindCount).String(); got != "edge" {
		t.Errorf("EdgeKind(edgeKindCount).String() = %q, want %q", got, "edge")
	}
}

// A role two cases have, one declaring and one inheriting it, is drawn once per
// case, each node placed by the Layout naming the role as that case's.
func TestCaseInheritedRolesArePositionedPerCase(t *testing.T) {
	src := `package Trips {
    private import DiagramLayout::*;
    private import OpenSysMLRenderings::*;
    use case def Base {
        subject s;
        actor driver;
        objective { doc /* Arrive safely. */ }
    }
    use case def Trip :> Base;
    view trips : CaseView {
        expose Base; expose Trip;
        metadata Layout about Base::driver { x = 1; y = 1; }
        metadata Layout about Trip::driver { x = 10; y = 10; }
        metadata Layout about Base::s { x = 2; y = 2; }
    }
}
`
	rendering, _, _ := renderModel(t, []string{"trips.sysml"}, []string{src}, "Trips::trips", "Trips::Base")
	if len(rendering.Notices) != 0 {
		t.Errorf("notices = %v, want none", rendering.Notices)
	}
	placed := map[string][]float64{}
	for _, node := range rendering.Roots {
		if node.Geometry != nil {
			placed[node.Name] = append(placed[node.Name], node.Geometry.X)
		}
	}
	// The inheriting case falls back to the declaring case's Layout where none names the role as its own.
	want := map[string][]float64{"driver": {1, 10}, "s": {2, 2}}
	if !reflect.DeepEqual(placed, want) {
		t.Errorf("role placements = %v, want %v", placed, want)
	}
}

// A Layout naming an inherited role as the inheriting case's places that case's
// node only, quoted names included; the declaring case's own role stays unplaced.
