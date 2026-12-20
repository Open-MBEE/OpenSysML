package derived

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/metamodel"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/tools/census/manifest"
	"github.com/Open-MBEE/OpenSysML/tools/oracle/repo"
)

// formalProbesDir holds the probe models behind the formal rows a probe backs,
// with the value each derive* row's rule serves over them.
const formalProbesDir = "tools/census/validation/testdata/formal"

// describeValue renders a served value by its kind and the metaclasses it holds.
func describeValue(a *analysis, value metamodel.Value) string {
	switch value.Kind {
	case metamodel.SequenceValue:
		parts := make([]string, 0, len(value.Values))
		for _, v := range value.Values {
			parts = append(parts, describeValue(a, v))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case metamodel.ElementValue:
		class, _ := a.structure.Metaclass(value.Element)
		if sym := value.Element.Symbol; sym != nil && sym.Name != "" {
			return class + " " + symbols.FQNOf(sym)
		}
		return class
	case metamodel.BooleanValue:
		return fmt.Sprint(value.Boolean)
	case metamodel.StringValue:
		return fmt.Sprintf("%q", value.String)
	}
	return fmt.Sprintf("kind %d", value.Kind)
}

// servedValues are the non-empty values rule serves over the carriers of exactly
// the metaclass carrier in one probe.
func servedValues(t *testing.T, a *analysis, rule metamodel.Rule, carrier string) []string {
	t.Helper()
	var out []string
	seen := map[*symbols.Symbol]bool{}
	var visit func(sym *symbols.Symbol)
	visit = func(sym *symbols.Symbol) {
		if sym == nil || seen[sym] {
			return
		}
		seen[sym] = true
		element := a.structure.ElementFor(sym)
		if class, known := a.structure.Metaclass(element); known && class == carrier {
			if value, ok := a.evaluator.PropertyReadOnlyUncached(element, rule.DefiningClass, rule.Property); ok && !isEmpty(value) {
				out = append(out, describeValue(a, value))
			}
		}
		for _, rel := range a.model.OwnedRelationships(sym) {
			visit(rel)
			if related, ok := a.model.ReflectiveElements(rel, "ownedRelatedElement"); ok {
				for _, owned := range related {
					visit(owned)
				}
			}
		}
	}
	for _, doc := range a.docs {
		for _, member := range a.res.Index().DocumentRoot(doc).Members() {
			visit(member)
		}
	}
	return out
}

// TestFormalDeriveRowsAreServedOverTheirProbe holds each recorded derive* row to the
// value its rule serves over its probe; OPENSYSML_UPDATE_FORMAL_PROBES re-records.
func TestFormalDeriveRowsAreServedOverTheirProbe(t *testing.T) {
	root, err := repo.Choose("")
	if err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, filepath.FromSlash(formalProbesDir))
	file, err := os.Open(filepath.Join(dir, "derived.tsv"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	rules := map[string]metamodel.Rule{}
	for _, rule := range metamodel.Rules() {
		rules[ruleName(rule)] = rule
	}
	analyses := map[string]*analysis{}
	update := os.Getenv("OPENSYSML_UPDATE_FORMAL_PROBES") != ""
	var lines []string
	rows := 0
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "#") {
			lines = append(lines, line)
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 5 {
			t.Fatalf("derived.tsv: %q is not constraint, rule, probe, carrier and value", line)
		}
		rows++
		name, ruleKey, probe, carrier, want := fields[0], fields[1], fields[2], fields[3], fields[4]
		row, ok := m.Constraint(name)
		if !ok || row.Kind != "derive" || !manifest.Implemented(row.Status) {
			t.Errorf("%s: the manifest does not record an implemented derive* row", name)
		}
		rule, ok := rules[ruleKey]
		if !ok {
			t.Errorf("%s: the metamodel evaluator serves no rule %s", name, ruleKey)
			continue
		}
		if rule.Constraint != "" && rule.Constraint != name {
			t.Errorf("%s: the rule %s names the constraint %s", name, ruleKey, rule.Constraint)
		}
		a := analyses[probe]
		if a == nil {
			var rejected []string
			if a, rejected, err = analyze(dir, []string{probe}); err != nil || len(rejected) > 0 {
				t.Fatalf("%s: %v, rejected %v", probe, err, rejected)
			}
			analyses[probe] = a
		}
		got := servedValues(t, a, rule, carrier)
		switch {
		case update && len(got) > 0:
			fields[4] = got[0]
		case !slices.Contains(got, want):
			t.Errorf("%s: %s serves %q over the %s carriers of %s, want %q among them", name, ruleKey, got, carrier, probe, want)
		}
		lines = append(lines, strings.Join(fields, "\t"))
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if rows == 0 {
		t.Fatal("derived.tsv records no row")
	}
	if update {
		if err := os.WriteFile(filepath.Join(dir, "derived.tsv"), []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
