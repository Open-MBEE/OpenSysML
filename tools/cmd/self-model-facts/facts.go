package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/passes"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/catalog"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/asbuilt"
)

// manOption matches one name a manual page's tagged paragraph documents: a flag or
// an environment variable, as internal/frontend/usage writes them.
var manOption = regexp.MustCompile(`\\-[A-Za-z][A-Za-z0-9\\-]*|\bOPENSYSML_[A-Z0-9_]+`)

// facts lists what the self-model enumerates of the implementation, one fact a line
// and sorted: the packages, the validation passes with their tier, the RPCs, the MCP
// tools, and the flags and environment variables of each command's manual page. Two
// trees that print the same lines differ in nothing the model has to follow.
func facts(module string) ([]string, error) {
	var out []string

	pkgs, err := asbuilt.List(module)
	if err != nil {
		return nil, err
	}
	for _, pkg := range pkgs {
		out = append(out, "package "+pkg.Path)
	}

	for _, p := range passes.DefaultRegistry().Passes() {
		fact := fmt.Sprintf("pass %s at %s", reflect.Indirect(reflect.ValueOf(p)).Type().Name(), p.Level())
		if _, scoped := p.(passes.ElementScoped); scoped {
			fact += ", element-scoped"
		}
		out = append(out, fact)
	}

	for _, method := range pb.SysMLService_ServiceDesc.Methods {
		out = append(out, "rpc "+method.MethodName)
	}
	for _, stream := range pb.SysMLService_ServiceDesc.Streams {
		out = append(out, "rpc "+stream.StreamName+", streaming")
	}

	for _, tool := range catalog.Tools {
		out = append(out, "mcp-tool "+tool.Name)
	}

	pages, err := filepath.Glob(filepath.Join(module, "packaging", "man", "man1", "*.1"))
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no manual page under %s", filepath.Join(module, "packaging", "man", "man1"))
	}
	for _, page := range pages {
		content, err := os.ReadFile(page) // #nosec G304 -- the manual pages of the module named on the command line
		if err != nil {
			return nil, err
		}
		command := strings.TrimSuffix(filepath.Base(page), ".1")
		lines := strings.Split(string(content), "\n")
		for i, line := range lines {
			if line != ".TP" || i+1 == len(lines) {
				continue
			}
			for _, name := range manOption.FindAllString(lines[i+1], -1) {
				name = strings.ReplaceAll(name, `\-`, "-")
				kind := "flag"
				if strings.HasPrefix(name, "OPENSYSML_") {
					kind = "variable"
				}
				out = append(out, kind+" "+command+" "+name)
			}
		}
	}

	sort.Strings(out)
	return compact(out), nil
}

// compact drops the repeats of a sorted list.
func compact(sorted []string) []string {
	out := sorted[:0]
	for i, s := range sorted {
		if i == 0 || s != sorted[i-1] {
			out = append(out, s)
		}
	}
	return out
}
