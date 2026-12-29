package migrate_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// settlingGroup is the simulation configuration class of the montecarlo_case fixture.
const settlingGroup = `<packagedElement xmi:type="uml:Class" xmi:id="_group" name="Settling Group"/>`

// The analysis def written beside a Monte Carlo block, its subject, run and returns take ids
// made of the block's xmi:id, the same on a second migration and after the block is renamed.
func TestMonteCarloAnalysisTakesIdsMadeOfItsBlocksXMIID(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "montecarlo_case"), "p")
	wantClean(t, "montecarlo.sysml", r)
	ids := map[string]string{
		"Settling Analysis":                        "_analysis",
		"Settling Analysis Monte Carlo":            "_analysis-analysis",
		"Settling Analysis Monte Carlo::analysed":  "_analysis-analysis-analysed",
		"Settling Analysis Monte Carlo::run":       "_analysis-analysis-run",
		"Settling Analysis Monte Carlo::Mean":      "_analysis-analysis-Mean",
		"Settling Analysis Monte Carlo::Deviation": "_analysis-analysis-Deviation",
		"Settling Analysis Monte Carlo::OutOfSpec": "_analysis-analysis-OutOfSpec",
		"Retried Settling Monte Carlo":             "_retried-analysis",
		"Retried Settling Monte Carlo::N":          "_retried-analysis-N",
	}
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range ids {
		wantIdentity(t, table, idx, "Model::"+fqn, id, "p")
	}
	again := migrateProject(t, fixtureWith(t, "montecarlo_case"), "p")
	if !bytes.Equal(r.Notation, again.Notation) {
		t.Error("a second migration of the same source writes another notation")
	}
	renamed := migrateProject(t, fixtureWith(t, "montecarlo_case",
		`xmi:id="_analysis" name="Settling Analysis"`, `xmi:id="_analysis" name="Damping Analysis"`), "p")
	wantClean(t, "montecarlo.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	for fqn, id := range ids {
		if strings.HasPrefix(fqn, "Settling") {
			wantIdentity(t, table, idx, "Model::"+strings.Replace(fqn, "Settling", "Damping", 1), id, "p")
		}
	}
}

// The analysis an instance's statistics are recorded as, and the target and run of a simulation
// configuration, take ids made of the instance's and of the configuration's xmi:id.
func TestRecordedAnalysisAndSimulationTargetTakeMadeIds(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "montecarlo_case"), "p")
	table, idx := identityTable(t, r.Notation)
	for fqn, id := range map[string]string{
		"Model::Results::settling of 5 runs":              "_summary",
		"Model::Results::settling of 5 runs::Monte Carlo": "_summary-analysis",
		"Model::Settling Group":                           "_group",
		"Model::Settling Group::target":                   "_group-target",
		"Model::Settling Group::run":                      "_group-run",
		"Model::Retried Group::target":                    "_retriedGroup-target",
		"Model::Retried Group::run":                       "_retriedGroup-run",
	} {
		wantIdentity(t, table, idx, fqn, id, "p")
	}
}

// The verification a configuration runs its target's test case as takes the run's id.
func TestSimulationVerificationRunTakesAMadeId(t *testing.T) {
	r := migrateDocumentOptions(t, testBench, `
  <sysml:Block xmi:id="_s1" base_Class="_motor"/>
  <sysml:Block xmi:id="_s2" base_Class="_ctrl"/>
  <sysml:Block xmi:id="_s3" base_Class="_bench"/>
  <sysml:BindingConnector xmi:id="_s5" base_Connector="_bind"/>
  <sysml:TestCase xmi:id="_s6" base_Behavior="_tc"/>
  <SimulationProfile:SimulationConfig `+simulationProfile+` xmi:id="_c0" base_Class="_g0"
      executionTarget="_bench" resultLocation="_results" numberOfRuns="1"/>`, migrate.Options{ProjectID: "p"})
	wantLine(t, r.Notation, "verification run : Bench::'Bench Test' { subject context = target; }")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Group 0::target", "_g0-target", "p")
	wantIdentity(t, table, idx, "Model::Group 0::run", "_g0-run", "p")
}

// A made id gives way, with a note, to an xmi:id the document writes; the ids made under
// an analysis def's go with it.
func TestMonteCarloIdsGiveWay(t *testing.T) {
	for name, c := range map[string]struct {
		taker, of, note string
		gone, keeps     []string
	}{
		"the analysis def's": {"_analysis-analysis", "_analysis",
			"no identity is written for Model::'Settling Analysis Monte Carlo': _analysis-analysis is the xmi:id of another element",
			[]string{"_analysis-analysis-analysed", "_analysis-analysis-run", "_analysis-analysis-Mean", "_analysis-analysis-Deviation", "_analysis-analysis-OutOfSpec"},
			[]string{"_analysis", "_retried-analysis", "_retried-analysis-Mean"}},
		"a return's": {"_analysis-analysis-Mean", "_analysis",
			"no identity is written for Model::'Settling Analysis Monte Carlo'::Mean: _analysis-analysis-Mean is the xmi:id of another element",
			nil, []string{"_analysis-analysis", "_analysis-analysis-analysed", "_analysis-analysis-Deviation"}},
		"the recorded analysis's": {"_summary-analysis", "_summary",
			"no identity is written for Model::Results::'settling of 5 runs'::'Monte Carlo': _summary-analysis is the xmi:id of another element",
			nil, []string{"_summary", "_retriedSummary-analysis"}},
		"the target's": {"_group-target", "_group",
			"no identity is written for Model::'Settling Group'::target: _group-target is the xmi:id of another element",
			nil, []string{"_group", "_group-run"}},
		"the run's": {"_group-run", "_group",
			"no identity is written for Model::'Settling Group'::run: _group-run is the xmi:id of another element",
			nil, []string{"_group", "_group-target"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "montecarlo_case", settlingGroup, settlingGroup+`
    <packagedElement xmi:type="uml:Class" xmi:id="`+c.taker+`" name="Taker"/>`), "p")
			wantClean(t, "montecarlo.sysml", r)
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::Taker", c.taker, "p")
			if n := bytes.Count(r.Notation, []byte(`id = "`+c.taker+`"`)); n != 1 {
				t.Errorf("%s is written %d times", c.taker, n)
			}
			for _, id := range c.gone {
				wantNoMadeIdentity(t, r.Notation, id)
			}
			for _, id := range c.keeps {
				if !bytes.Contains(r.Notation, []byte(`id = "`+id+`"`)) {
					t.Errorf("%s is not written", id)
				}
			}
			var noted bool
			for _, e := range entriesFor(r, c.of) {
				noted = noted || strings.Contains(e.Note, c.note)
			}
			if !noted {
				t.Errorf("entries = %+v", entriesFor(r, c.of))
			}
		})
	}
}

// The made ids go with the identity of the block, the instance or the configuration they
// are made of, once that is taken back; none is written without a project id.
func TestMonteCarloIdsGoWithTheirOwn(t *testing.T) {
	for name, c := range map[string]struct {
		id   string
		gone []string
	}{
		"the block":         {"_analysis", []string{"", "-analysis", "-analysis-analysed", "-analysis-run", "-analysis-Mean"}},
		"the instance":      {"_summary", []string{"", "-analysis"}},
		"the configuration": {"_group", []string{"", "-target", "-run"}},
	} {
		t.Run(name, func(t *testing.T) {
			ghost := "Model__Ghost"
			at := settlingGroup
			if c.id == "_summary" {
				ghost, at = "Model__Results__Ghost", `<packagedElement xmi:type="uml:InstanceSpecification" xmi:id="_summary"`
			}
			data := fixtureWith(t, "montecarlo_case", at, `<packagedElement xmi:type="uml:Class" name="Ghost"/>
    `+at)
			data = bytes.ReplaceAll(data, []byte(`"`+c.id+`"`), []byte(`"`+ghost+`"`))
			r := migrateProject(t, data, "p")
			wantClean(t, "montecarlo.sysml", r)
			wantLine(t, r.Notation, "analysis def 'Settling Analysis Monte Carlo' :> Simulation::MonteCarlo {")
			wantLine(t, r.Notation, "part target :> 'settling analysis';")
			for _, role := range c.gone {
				wantNoMadeIdentity(t, r.Notation, ghost+role)
			}
			if !bytes.Contains(r.Notation, []byte(`id = "_retried-analysis"`)) {
				t.Errorf("_retried-analysis is not written:\n%s", r.Notation)
			}
		})
	}
	t.Run("no project id", func(t *testing.T) {
		r := migrateProject(t, fixtureWith(t, "montecarlo_case"), "")
		if bytes.Contains(r.Notation, []byte("ElementId")) {
			t.Errorf("an identity is written:\n%s", r.Notation)
		}
	})
}

// Every analysis def, recorded analysis, target and run of the Monte Carlo and simulation
// fixtures is identified, each id once.
func TestEveryMonteCarloDeclarationIsIdentified(t *testing.T) {
	for _, fixture := range []string{"montecarlo", "montecarlo_case", "montecarlo_diagram", "montecarlo_docgen_scoped",
		"montecarlo_homonym", "montecarlo_table", "montecarlo_table_empty", "montecarlo_table_scoped",
		"montecarlo_table_subclass", "simconfig"} {
		t.Run(fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, fixture), "p")
			notation := string(r.Notation)
			about := strings.Count(notation, "ElementId about ")
			for _, c := range []struct{ decl, role string }{
				{"\n    analysis def ", `-analysis";`},
				{"        subject analysed : ", `-analysis-analysed";`},
				{"        perform action run ::> analysed.", `-analysis-run";`},
				{"        return Mean", `-analysis-Mean";`},
				{"\n        analysis 'Monte Carlo' : ", `-analysis";`},
				{"\n        part target", `-target";`},
			} {
				if strings.Count(notation, c.decl) > strings.Count(notation, c.role) {
					t.Errorf("%d of %q against %d ids %s", strings.Count(notation, c.decl), c.decl, strings.Count(notation, c.role), c.role)
				}
			}
			seen := map[string]bool{}
			for _, line := range strings.Split(notation, "\n") {
				if id, ok := strings.CutPrefix(strings.TrimSpace(line), `id = "`); ok {
					if seen[id] {
						t.Errorf("%s is written twice", id)
					}
					seen[id] = true
				}
			}
			if about == 0 {
				t.Error("no identity is written")
			}
		})
	}
}

// A return a named connector is written as keeps that connector's xmi:id, as before; the
// returns beside it take their made ids, and so does Mean, whose connector is written as observed.
func TestReturnOfANamedConnectorKeepsTheConnectorsId(t *testing.T) {
	for _, c := range []struct{ connector, def, block, stat string }{
		{"_bindDeviation", "Settling Analysis Monte Carlo", "_analysis", "Deviation"},
		{"_bindOutOfSpec", "Settling Analysis Monte Carlo", "_analysis", "OutOfSpec"},
		{"_bindRetriedN", "Retried Settling Monte Carlo", "_retried", "N"},
	} {
		t.Run(c.connector, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "montecarlo_case",
				`xmi:id="`+c.connector+`">`, `xmi:id="`+c.connector+`" name="bound">`), "p")
			table, idx := identityTable(t, r.Notation)
			wantIdentity(t, table, idx, "Model::"+c.def, c.block+"-analysis", "p")
			wantIdentity(t, table, idx, "Model::"+c.def+"::"+c.stat, c.connector, "p")
			wantIdentity(t, table, idx, "Model::"+c.def+"::Mean", c.block+"-analysis-Mean", "p")
			if strings.Contains(string(r.Notation), `"`+c.block+"-analysis-"+c.stat+`"`) {
				t.Error("the return of a named connector takes a made id as well")
			}
		})
	}
	r := migrateProject(t, fixtureWith(t, "montecarlo_case",
		`xmi:id="_bindMean">`, `xmi:id="_bindMean" name="bound">`), "p")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Settling Analysis Monte Carlo::observed", "_bindMean", "p")
	wantIdentity(t, table, idx, "Model::Settling Analysis Monte Carlo::Mean", "_analysis-analysis-Mean", "p")
}
