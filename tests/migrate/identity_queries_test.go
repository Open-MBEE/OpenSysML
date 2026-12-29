package migrate_test

import (
	"bytes"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/migrate"
)

// The calculation of a table diagram's Table takes the Table's id and its own name, and the
// one parameter of the row query the query's.
func TestTableDocumentCalculationAndParameterTakeMadeIds(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "tables"), "p")
	wantClean(t, "tables.sysml", r)
	table, idx := identityTable(t, r.Notation)
	const reqs = "Model::Plant::Requirements::Requirement Table "
	wantIdentity(t, table, idx, reqs+"Document::rows::rows", "_diag_reqs-table-rows", "p")
	wantIdentity(t, table, idx, reqs+"Rows::candidates", "_diag_reqs-query-candidates", "p")
	wantIdentity(t, table, idx, "Model::Plant::Inventory::Pump Table Document::rows::rows", "_diag_pumps-table-rows", "p")

	renamed := migrateProject(t, fixtureWith(t, "tables", `xmi:id="_diag_reqs" name="Requirement Table"`, `xmi:id="_diag_reqs" name="Needs"`), "p")
	wantClean(t, "tables.sysml", renamed)
	table, idx = identityTable(t, renamed.Notation)
	wantIdentity(t, table, idx, "Model::Plant::Requirements::Needs Document::rows::rows", "_diag_reqs-table-rows", "p")
	wantIdentity(t, table, idx, "Model::Plant::Requirements::Needs Rows::candidates", "_diag_reqs-query-candidates", "p")
}

// The row query written beside a «Document» class's Document for a block takes the block's
// id, and its one parameter the query's; both keep them when the class is renamed.
func TestRowQueryOfABlockTakesItsBlocksId(t *testing.T) {
	const queries = "Model::'Fleet Documents'::"
	const table, list = "_doc_handbook-document-_doc_intro-section-_parts_table-table",
		"_doc_handbook-document-_doc_reqs-section-_reqs_list-list"
	want := map[string]string{
		table + "-query":            queries + "'Fleet Handbook Fleet Parts Rows'",
		table + "-query-candidates": queries + "'Fleet Handbook Fleet Parts Rows'::candidates",
		list + "-query":             queries + "'Fleet Handbook Requirement List Rows'",
		list + "-query-candidates":  queries + "'Fleet Handbook Requirement List Rows'::candidates",
	}
	r := migrateProject(t, fixtureWith(t, "documents"), "p")
	wantClean(t, "documents.sysml", r)
	wantBlockIDs(t, r.Notation, want)
	table2, idx := identityTable(t, r.Notation)
	wantIdentity(t, table2, idx, "Model::Fleet Documents::Fleet Handbook Fleet Parts Rows::candidates", table+"-query-candidates", "p")

	renamed := migrateProject(t, fixtureWith(t, "documents", `xmi:id="_doc_handbook" name="Fleet Handbook"`, `xmi:id="_doc_handbook" name="Manual"`), "p")
	wantClean(t, "documents.sysml", renamed)
	want[table+"-query"] = queries + "'Manual Fleet Parts Rows'"
	want[table+"-query-candidates"] = queries + "'Manual Fleet Parts Rows'::candidates"
	want[list+"-query"] = queries + "'Manual Requirement List Rows'"
	want[list+"-query-candidates"] = queries + "'Manual Requirement List Rows'::candidates"
	wantBlockIDs(t, renamed.Notation, want)
}

var (
	queryDef    = regexp.MustCompile(`(?m)^\s*calc def ('[^']*'|\w+) :> DocumentQueries::Query \{`)
	rowsCalc    = regexp.MustCompile(`(?m)^\s*calc rows : `)
	anyIdentity = regexp.MustCompile(`ElementId about (.*) \{\s*id = "([^"]*)";`)
)

// Every row query the fixtures write, and the rows of every Table, is identified, by the
// same ids on a second migration.
func TestEveryRowQueryAndTableCalculationIsIdentified(t *testing.T) {
	for _, fixture := range []string{"tables", "relation_subtypes", "classifier_usages", "metaclass_tables",
		"collectors", "docgen_columns", "documents", "montecarlo_docgen_scoped", "stereotype_filters", "table_figures"} {
		t.Run(fixture, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, fixture), "p")
			wantClean(t, fixture+".sysml", r)
			queries, rows := map[string]bool{}, 0
			for _, m := range anyIdentity.FindAllSubmatch(r.Notation, -1) {
				name, id := string(m[1]), string(m[2])
				switch {
				case strings.HasSuffix(id, "-query"):
					queries[name[strings.LastIndex(name, "::")+2:]] = true
				case strings.HasSuffix(id, "-rows") && strings.HasSuffix(name, "::rows"):
					rows++
				}
			}
			defs := queryDef.FindAllSubmatch(r.Notation, -1)
			for _, m := range defs {
				if !queries[string(m[1])] {
					t.Errorf("the row query %s takes no id", m[1])
				}
			}
			if calcs := len(rowsCalc.FindAllIndex(r.Notation, -1)); len(defs) == 0 || calcs == 0 || rows != calcs {
				t.Errorf("%d row queries, %d of %d rows calculations identified", len(defs), rows, calcs)
			}
			again := migrateProject(t, fixtureWith(t, fixture), "p")
			if string(again.Notation) != string(r.Notation) {
				t.Errorf("a second migration writes another notation")
			}
		})
	}
}

// The parameters of a query written with several are numbered in the order its expression
// meets them, which is no source element's, so none takes an id; the query keeps its own.
func TestParametersOfAQueryWithSeveralTakeNoId(t *testing.T) {
	r := migrateProject(t, fixtureWith(t, "relation_subtypes"), "p")
	wantClean(t, "relation_subtypes.sysml", r)
	wantLine(t, r.Notation, "in candidates2 : KerML::Root::Element[0..*] ordered = DocumentQueries::Descendants(")
	table, idx := identityTable(t, r.Notation)
	wantIdentity(t, table, idx, "Model::Plant::Requirements::Exact Satisfaction Matrix Rows", "_diag_exact-query", "p")
	wantNoMadeIdentity(t, r.Notation, "_diag_exact-query-candidates")
	wantNoMadeIdentity(t, r.Notation, "_diag_exact-query-candidates2")
	wantIdentity(t, table, idx, "Model::Plant::Structure::Valve Requirement Map Rows::candidates", "_diag_map-query-candidates", "p")
}

// A calculation's or a parameter's id gives way to an xmi:id of the document, with a note,
// and is not written where the Table's or the query's own gives way.
func TestTableCalculationAndParameterIdsGiveWay(t *testing.T) {
	const pump = `<packagedElement xmi:type="uml:Class" xmi:id="_blk_pump" name="Pump">`
	const doc, query = "Model::Plant::Requirements::Requirement Table Document", "Model::Plant::Requirements::Requirement Table Rows"
	all := map[string]string{doc: "_diag_reqs-document", doc + "::rows": "_diag_reqs-table", doc + "::rows::rows": "_diag_reqs-table-rows",
		query: "_diag_reqs-query", query + "::candidates": "_diag_reqs-query-candidates"}
	for clash, c := range map[string]struct {
		lost []string
		why  string
	}{
		"_diag_reqs-table-rows": {[]string{doc + "::rows::rows"},
			"no identity is written for Model::Plant::Requirements::'Requirement Table Document'::rows::rows: _diag_reqs-table-rows is the xmi:id of another element"},
		"_diag_reqs-query-candidates": {[]string{query + "::candidates"},
			"no identity is written for Model::Plant::Requirements::'Requirement Table Rows'::candidates: _diag_reqs-query-candidates is the xmi:id of another element"},
		"_diag_reqs-table": {[]string{doc + "::rows", doc + "::rows::rows"},
			"no identity is written for Model::Plant::Requirements::'Requirement Table Document'::rows: _diag_reqs-table is the xmi:id of another element"},
		"_diag_reqs-query": {[]string{query, query + "::candidates"},
			"no identity is written for Model::Plant::Requirements::'Requirement Table Rows': _diag_reqs-query is the xmi:id of another element"},
	} {
		t.Run(clash, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "tables", pump, `<packagedElement xmi:type="uml:Class" xmi:id="`+clash+`" name="Clash"/>
        `+pump), "p")
			wantClean(t, "tables.sysml", r)
			keeps := maps.Clone(all)
			for _, name := range c.lost {
				id := keeps[name]
				delete(keeps, name)
				if id != clash {
					wantNoMadeIdentity(t, r.Notation, id)
				}
			}
			table, idx := identityTable(t, r.Notation)
			for name, id := range keeps {
				wantIdentity(t, table, idx, name, id, "p")
			}
			if n := strings.Count(string(r.Notation), `id = "`+clash+`"`); n != 1 {
				t.Errorf("%s is written %d times", clash, n)
			}
			es := entriesFor(r, "_diag_reqs")
			if len(es) != 1 || !strings.Contains(es[0].Note, c.why) || strings.Count(es[0].Note, "no identity is written") != 1 {
				t.Errorf("diagram entries = %+v", es)
			}
		})
	}
}

// A block's row query and its parameter take no id where the block's own gives way, and the
// parameter none where the query's does; the class's entry notes the one that gave way.
func TestRowQueryIdGoesWithItsBlocks(t *testing.T) {
	const class = `<packagedElement xmi:type="uml:Class" xmi:id="_blk_truck" name="Truck">`
	const table = "_doc_handbook-document-_doc_intro-section-_parts_table-table"
	const list = "_doc_handbook-document-_doc_reqs-section-_reqs_list-list-query"
	for clash, lost := range map[string][]string{
		table:                       {table, table + "-rows", table + "-query", table + "-query-candidates"},
		table + "-query":            {table + "-query", table + "-query-candidates"},
		table + "-query-candidates": {table + "-query-candidates"},
	} {
		t.Run(clash, func(t *testing.T) {
			r := migrateProject(t, fixtureWith(t, "documents", class, `<packagedElement xmi:type="uml:Class" xmi:id="`+clash+`" name="Clash"/>
        `+class), "p")
			wantClean(t, "documents.sysml", r)
			ids := blockIDs(t, r.Notation)
			for _, id := range []string{table, table + "-rows", table + "-query", table + "-query-candidates"} {
				switch written := ids[id] != "" && !strings.HasSuffix(ids[id], "Clash"); {
				case written && slices.Contains(lost, id):
					t.Errorf("%s identifies %s", id, ids[id])
				case !written && !slices.Contains(lost, id):
					t.Errorf("%s is not written", id)
				}
			}
			if ids[list] == "" || ids[list+"-candidates"] == "" {
				t.Errorf("the query of another block lost its ids")
			}
			es := entriesFor(r, "_doc_handbook")
			if len(es) != 1 || es[0].Verdict != migrate.Mapped || strings.Count(es[0].Note, "no identity is written") != 1 ||
				!strings.Contains(es[0].Note, clash+" is the xmi:id of another element") {
				t.Errorf("entries = %+v", es)
			}
		})
	}
}

// A Table's or a query's id taken back once the notation is whole, here for being the id
// derived for a declaration, takes the calculation's or the parameter's back with it.
func TestCalculationAndParameterIdsGoWithTheirOwnersTakenBack(t *testing.T) {
	const reqs = `<packagedElement xmi:type="uml:Package" xmi:id="_pkg_reqs" name="Requirements">`
	for role, held := range map[string]string{"table": "table-rows", "query": "query-candidates"} {
		t.Run(role, func(t *testing.T) {
			data := fixtureWith(t, "tables", reqs, reqs+`
        <packagedElement xmi:type="uml:Class" name="Foo-`+role+`"/>`)
			data = bytes.ReplaceAll(data, []byte("_diag_reqs"), []byte("Model__Plant__Requirements__Foo"))
			r := migrateProject(t, data, "p")
			wantClean(t, "tables.sysml", r)
			const made = "Model__Plant__Requirements__Foo-"
			wantNoMadeIdentity(t, r.Notation, made+role)
			wantNoMadeIdentity(t, r.Notation, made+held)
			for _, kept := range []string{"document", "table", "table-rows", "query", "query-candidates"} {
				if kept != role && kept != held && !bytes.Contains(r.Notation, []byte(`id = "`+made+kept+`"`)) {
					t.Errorf("%s is not written", made+kept)
				}
			}
			es := entriesFor(r, "Model__Plant__Requirements__Foo")
			if len(es) != 1 || strings.Count(es[0].Note, "made of its xmi:id is not written") != 1 {
				t.Errorf("diagram entries = %+v", es)
			}
		})
	}
}
