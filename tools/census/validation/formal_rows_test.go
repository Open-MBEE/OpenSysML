package validation

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
	"github.com/Open-MBEE/OpenSysML/tools/census/manifest"
)

// formalProbesDir holds the probe models behind the formal check* rows and
// implied.tsv, the implied relationship each probe attributes to a row.
const formalProbesDir = "tools/census/validation/testdata/formal"

const (
	elementIRIPrefix = "urn:sysmlv2:element:"
	sysmlIRIPrefix   = "https://www.omg.org/spec/SysML#"
)

// impliedRow is one implied relationship a probe's export writes, with the
// constraint requiring it, the element constrained and the element targeted.
type impliedRow struct {
	constraint, metaclass, relationship, constrained, target string
}

func (r impliedRow) fields() []string {
	return []string{r.metaclass, r.relationship, r.constrained, r.target}
}

// impliedRows exports one probe with its implied relationships included and
// returns a row per relationship the export attributes to a constraint.
func impliedRows(t *testing.T, dir, probe string) []impliedRow {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, probe))
	if err != nil {
		t.Fatal(err)
	}
	file := source.New(probe, data)
	p := parser.New(file)
	root := p.ParseFile()
	if len(p.Diagnostics) > 0 {
		t.Fatalf("%s does not parse: %v", probe, p.Diagnostics)
	}
	graph, records, err := export.ModelToRDFIncludingImplied([]export.ModelDocument{{File: file, Root: root}}, export.IDQualifiedName)
	if err != nil {
		t.Fatalf("%s: %v", probe, err)
	}
	// The element a relationship targets, by the relationship; a type featuring's is its featuring type.
	targets, names := map[string]string{}, map[string]string{}
	for _, triple := range graph.Triples() {
		switch strings.TrimPrefix(triple.Predicate.Value, sysmlIRIPrefix) {
		case "target":
			targets[triple.Subject.Value] = triple.Object.Value
		case "featuringType":
			if _, ok := targets[triple.Subject.Value]; !ok {
				targets[triple.Subject.Value] = triple.Object.Value
			}
		case "qualifiedName":
			names[triple.Subject.Value] = triple.Object.Value
		}
	}
	local := func(iri string) string {
		if name, ok := names[iri]; ok {
			return name
		}
		return strings.TrimPrefix(iri, elementIRIPrefix)
	}
	rows := make([]impliedRow, 0, len(records))
	for _, record := range records {
		row := impliedRow{
			constraint:   record.Constraint.Name,
			metaclass:    record.Metaclass,
			relationship: strings.TrimPrefix(record.Element, elementIRIPrefix),
			constrained:  strings.TrimPrefix(record.Constrained, elementIRIPrefix),
			target:       "—",
		}
		if target, ok := targets[record.Element]; ok {
			row.target = local(target)
		}
		rows = append(rows, row)
		for _, entailed := range record.Entailed {
			// The same relationship, under a constraint it satisfies through what it targets.
			row.constraint = entailed.Constraint.Name
			row.constrained = strings.TrimPrefix(entailed.Constrained, elementIRIPrefix)
			rows = append(rows, row)
		}
	}
	return rows
}

// namedRank orders one constraint's relationships for recording: the kind its
// name ends in first, the membership of a held element last.
func namedRank(constraint, metaclass string) int {
	switch {
	case strings.HasSuffix(constraint, metaclass):
		return 2
	case strings.HasSuffix(metaclass, "Membership"):
		return 0
	}
	return 1
}

// TestFormalCheckRowsAreImpliedOverTheirProbe holds each recorded check* row to the
// relationship its probe's export attributes to it; OPENSYSML_UPDATE_FORMAL_PROBES re-records.
func TestFormalCheckRowsAreImpliedOverTheirProbe(t *testing.T) {
	root, m := loadCommittedManifest(t)
	dir := filepath.Join(root, filepath.FromSlash(formalProbesDir))
	path := filepath.Join(dir, "implied.tsv")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	update := os.Getenv("OPENSYSML_UPDATE_FORMAL_PROBES") != ""
	exported := map[string][]impliedRow{}
	var lines []string
	rows := 0
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if strings.HasPrefix(line, "#") {
			lines = append(lines, line)
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 6 {
			t.Fatalf("implied.tsv: %q is not constraint, probe, metaclass, relationship, constrained and target", line)
		}
		rows++
		name, probe := fields[0], fields[1]
		row, ok := m.Constraint(name)
		if !ok || row.Kind != "check" || !manifest.Implemented(row.Status) {
			t.Errorf("%s: the manifest does not record an implemented check* row", name)
		}
		if _, ok := exported[probe]; !ok {
			exported[probe] = impliedRows(t, dir, probe)
		}
		var found *impliedRow
		for i, candidate := range exported[probe] {
			if candidate.constraint != name {
				continue
			}
			if !update && strings.Join(candidate.fields(), "\t") == strings.Join(fields[2:], "\t") {
				found = &exported[probe][i]
				break
			}
			if update && (found == nil || namedRank(name, candidate.metaclass) > namedRank(name, found.metaclass)) {
				found = &exported[probe][i]
			}
		}
		if found == nil {
			t.Errorf("%s: exporting %s attributes no implied relationship %q to it", name, probe, fields[2:])
			lines = append(lines, line)
			continue
		}
		lines = append(lines, strings.Join(append([]string{name, probe}, found.fields()...), "\t"))
	}
	if rows == 0 {
		t.Fatal("implied.tsv records no row")
	}
	if update {
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
