package hygiene

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

const modulePath = "github.com/Open-MBEE/OpenSysML/"

// layersModel is the self-model file that holds the layer table: the layers, the
// layers each may import, and the layer of every package.
const layersModel = "../../examples/self-model/layers.sysml"

// layerTable is the layer table as layers.sysml states it.
type layerTable struct {
	// permitted names the layers each layer may import, its own included.
	permitted map[string][]string
	// packageLayer assigns every package under internal/, cmd/, api/ and client/ to a layer.
	packageLayer map[string]string
}

// readLayerTable instantiates OpenSysMLLayers::LayeredCodebase and reads each layer
// part's directory, mayImport and package parts.
func readLayerTable(t *testing.T) layerTable {
	t.Helper()

	content, err := os.ReadFile(layersModel)
	if err != nil {
		t.Fatalf("read the layer table: %v", err)
	}
	name := filepath.Base(layersModel)
	idx, _ := model.NewIndexWithStdlib()
	idx.AddDocument(name, parser.New(source.New(name, content)).ParseFile())
	defs := idx.LookupQualified("OpenSysMLLayers::LayeredCodebase")
	if len(defs) != 1 {
		t.Fatalf("%s declares OpenSysMLLayers::LayeredCodebase %d times", name, len(defs))
	}
	resolver := resolve.New(idx)
	ctx := runtime.NewContext(runtime.NewModel(passes.NewTypedModel(resolver), resolver), 100000)
	codebase, err := ctx.Instantiate(defs[0])
	if err != nil {
		t.Fatalf("instantiate LayeredCodebase: %v", err)
	}

	table := layerTable{permitted: map[string][]string{}, packageLayer: map[string]string{}}
	for feature, layer := range objectFeatures(t, ctx, codebase) {
		layerName := path.Base(stringFeature(t, ctx, layer, feature, "directory"))
		if _, dup := table.permitted[layerName]; dup {
			t.Fatalf("%s models layer %q twice", name, layerName)
		}
		table.permitted[layerName] = strings.Split(stringFeature(t, ctx, layer, feature, "mayImport"), ", ")
		for pkg := range objectFeatures(t, ctx, layer) {
			if other, dup := table.packageLayer[pkg]; dup {
				t.Fatalf("%s names %s in both %s and %s", name, pkg, other, layerName)
			}
			table.packageLayer[pkg] = layerName
		}
	}
	if len(table.permitted) == 0 || len(table.packageLayer) == 0 {
		t.Fatalf("%s models %d layers and %d packages", name, len(table.permitted), len(table.packageLayer))
	}
	return table
}

// objectFeatures returns the instance's features that hold one object each, by name.
func objectFeatures(t *testing.T, ctx *runtime.Context, inst *runtime.Instance) map[string]*runtime.Instance {
	t.Helper()

	parts := map[string]*runtime.Instance{}
	for feature := range inst.FeatureValues {
		fv, err := inst.GetFeatureValue(ctx, feature)
		if err != nil {
			t.Fatalf("%s: %v", feature, err)
		}
		id, ok := fv.Value.Object()
		if !ok {
			continue
		}
		part, ok := ctx.Instance(id)
		if !ok {
			t.Fatalf("%s denotes object %d, which the runtime does not hold", feature, id)
		}
		parts[feature] = part
	}
	return parts
}

// stringFeature reads a String attribute of the named layer part.
func stringFeature(t *testing.T, ctx *runtime.Context, inst *runtime.Instance, owner, feature string) string {
	t.Helper()

	fv, err := inst.GetFeatureValue(ctx, feature)
	if err != nil {
		t.Fatalf("%s.%s: %v", owner, feature, err)
	}
	if fv.Value.Kind != runtime.ValString {
		t.Fatalf("%s.%s is %s, not a string", owner, feature, fv.Value.Kind)
	}
	return fv.Value.Str()
}

// tolerated is the imports the layer table does not permit and that still
// exist, importer → imported; an entry whose edge is gone fails, so it only shrinks.
var tolerated = map[string][]string{
	"internal/exec/analysis/modelform": {"internal/workspace/libs"},
	"internal/translate/codegen":       {"internal/check/passes"},
	"internal/translate/export":        {"internal/workspace/libs", "internal/check/passes"},
	"internal/semantic/identity":       {"internal/translate/rdf"},
	"internal/check/passes/identity":   {"internal/translate/rdf"},
	"internal/translate/migrate":       {"internal/workspace/libs"},
	"internal/exec/runtime":            {"internal/workspace/envvar"},
}

// removed is the imports the layering took out, importer → imported; reintroducing
// one fails even where the layer table would permit it.
var removed = map[string][]string{
	"internal/exec/analysis":            {"internal/translate/export", "internal/syntax/ast"},
	"internal/exec/analysis/enginewire": {"internal/translate/export"},
	"internal/translate/export":         {"internal/translate/migrate", "internal/exec/runtime", "internal/ir/lower"},
	"internal/workspace/model":          {"internal/exec/runtime", "internal/doc/queryexec", "internal/doc/docir", "internal/doc/docrender", "internal/translate/filename"},
	"internal/check/passes/kit":         {"internal/check/passes"},
	"internal/check/passes/document":    {"internal/check/passes"},
	"internal/check/passes/diagram":     {"internal/check/passes"},
	"internal/check/passes/identity":    {"internal/check/passes"},
	"internal/check/passes/behavior":    {"internal/check/passes"},
	"internal/exec/runtime":             {"internal/syntax/parser", "internal/check/passes"},
	"internal/semantic/query":           {"internal/translate/rdf"},
	"internal/frontend/repl":            {"internal/frontend/grpc"},
	"internal/ir/program":               {"internal/syntax/ast"},
	"internal/ir/bir":                   {"internal/syntax/ast", "internal/syntax/source", "internal/semantic/symbols", "internal/semantic/semantics", "internal/ir/program", "internal/ir/lower"},
	"internal/exec/smt":                 {"internal/syntax/ast"},
	"internal/exec/solve":               {"internal/syntax/ast"},
	"internal/exec/analysis/modelform":  {"internal/syntax/ast"},
	"internal/exec/sweep":               {"internal/syntax/ast"},
}

// TestPackageLayering checks the import graph against the self-model's layer table: every
// package has a layer, and the imports outside permitted are exactly the tolerated ones.
func TestPackageLayering(t *testing.T) {
	table := readLayerTable(t)
	permitted, packageLayer := table.permitted, table.packageLayer
	allowed := map[string]map[string]bool{}
	for layer, targets := range permitted {
		allowed[layer] = map[string]bool{}
		for _, target := range targets {
			if _, known := permitted[target]; !known {
				t.Fatalf("layer %q may import unknown layer %q", layer, target)
			}
			allowed[layer][target] = true
		}
	}

	// The api/ and client/ packages the model names are listed by path: client/ holds vendored trees.
	patterns := []string{"./internal/...", "./cmd/..."}
	for pkg := range packageLayer {
		if !strings.HasPrefix(pkg, "internal/") && !strings.HasPrefix(pkg, "cmd/") {
			patterns = append(patterns, "./"+pkg)
		}
	}
	sort.Strings(patterns)
	cmd := exec.Command("go", append([]string{"list", "-f", "{{.ImportPath}} {{join .Imports \" \"}}"}, patterns...)...)
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}

	seen := map[string]bool{}
	listed := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		from := strings.TrimPrefix(fields[0], modulePath)
		listed[from] = true
		fromLayer, ok := packageLayer[from]
		if !ok {
			t.Errorf("%s is not assigned to a layer; name it in examples/self-model/layers.sysml", from)
			continue
		}
		for _, imp := range fields[1:] {
			if !strings.HasPrefix(imp, modulePath) {
				continue
			}
			to := strings.TrimPrefix(imp, modulePath)
			if strings.HasPrefix(to, "tests/") {
				t.Errorf("%s imports %s; test support under tests/ is not reached from internal/ or cmd/", from, to)
				continue
			}
			toLayer, ok := packageLayer[to]
			if !ok {
				t.Errorf("%s imports %s, which is not assigned to a layer", from, to)
				continue
			}
			if contains(removed[from], to) {
				t.Errorf("%s imports %s again; the layering removed that edge", from, to)
				continue
			}
			if allowed[fromLayer][toLayer] {
				continue
			}
			if !contains(tolerated[from], to) {
				t.Errorf("%s (%s) imports %s (%s); %s may import only %s", from, fromLayer, to, toLayer, fromLayer, strings.Join(permitted[fromLayer], ", "))
				continue
			}
			seen[from+" -> "+to] = true
		}
	}

	var stale []string
	for from, tos := range tolerated {
		for _, to := range tos {
			if edge := from + " -> " + to; !seen[edge] {
				stale = append(stale, edge)
			}
		}
	}
	sort.Strings(stale)
	for _, edge := range stale {
		t.Errorf("%s no longer exists; move it from tolerated to removed so it cannot return", edge)
	}

	var gone []string
	for pkg := range packageLayer {
		if !listed[pkg] {
			gone = append(gone, pkg)
		}
	}
	sort.Strings(gone)
	for _, pkg := range gone {
		t.Errorf("%s is not in the module; remove it from examples/self-model/layers.sysml", pkg)
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
