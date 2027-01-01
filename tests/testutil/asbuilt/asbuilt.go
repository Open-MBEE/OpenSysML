// Package asbuilt generates the as-built half of the architecture self-model: what
// the module builds, written as the SysML package the conformance requirements of
// examples/self-model/conformance.sysml are evaluated over.
package asbuilt

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

// Package is the name of the generated package.
const Package = "OpenSysMLAsBuilt"

// Tree is the qualified name of the part holding what is built.
const Tree = Package + "::tree"

// modulePath prefixes the import path of every package of the root module.
const modulePath = "github.com/Open-MBEE/OpenSysML/"

// patterns lists the packages the layers cover: production code, the commands, the
// generated wire contract and the Go client. client/ is named by directory because
// the other clients under it hold dependency trees with Go packages in them.
var patterns = []string{"./internal/...", "./cmd/...", "./api/...", "./client/opensysml/..."}

// requirements pairs each requirement definition of OpenSysMLConformance the
// generated package holds the built tree to with the calculation that lists what
// violates it, in the order they are reported.
var requirements = [][2]string{
	{"EveryBuiltPackageHasALayer", "UnallocatedPackages"},
	{"NoPackageHasTwoLayers", "PackagesInSeveralLayers"},
	{"EveryDesignedPackageIsBuilt", "UnbuiltPackages"},
	{"ImportsFollowTheLayers", "ImportsOutsideTheLayers"},
	{"RemovedImportsStayRemoved", "RemovedImportsBuilt"},
	{"ToleratedImportsStillExist", "ToleratedImportsGone"},
}

// GoPackage is one package of the module and the packages of the module it imports,
// each named by its path from the module root.
type GoPackage struct {
	Path    string
	Imports []string
}

// Requirement is one conformance requirement of the generated package.
type Requirement struct {
	// Name is the qualified name of the requirement usage.
	Name string
	// Definition is the name of its definition in OpenSysMLConformance.
	Definition string
	// Offenders is the expression that lists what violates it.
	Offenders string
}

// Requirements returns the requirement usages the generated package declares.
func Requirements() []Requirement {
	out := make([]Requirement, len(requirements))
	for i, pair := range requirements {
		out[i] = Requirement{
			Name:       Package + "::" + strings.ToLower(pair[0][:1]) + pair[0][1:],
			Definition: pair[0],
			Offenders:  "OpenSysMLConformance::" + pair[1] + "(" + Tree + ", OpenSysMLLayers::codebase)",
		}
	}
	return out
}

// pinned fixes the build the graph is read for, so the as-built package is the same
// on every host and under any ambient tags: the default build of linux/amd64. An
// empty GOFLAGS falls back to the flags saved with `go env -w`, so the tags are
// emptied on the command line as well, where they override both.
var pinned = []string{"GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS="}

// List reads the import graph of the module rooted at dir from `go list`, in path order.
func List(dir string) ([]GoPackage, error) {
	cmd := exec.Command("go", append([]string{"list", "-tags=", "-f", `{{.ImportPath}} {{join .Imports " "}}`}, patterns...)...) // #nosec G204 -- a fixed command over fixed patterns
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), pinned...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var pkgs []GoPackage
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		pkg := GoPackage{Path: strings.TrimPrefix(fields[0], modulePath)}
		for _, imp := range fields[1:] {
			if strings.HasPrefix(imp, modulePath) {
				pkg.Imports = append(pkg.Imports, strings.TrimPrefix(imp, modulePath))
			}
		}
		sort.Strings(pkg.Imports)
		pkgs = append(pkgs, pkg)
	}
	if len(pkgs) == 0 {
		return nil, fmt.Errorf("go list named no package under %s", strings.Join(patterns, " "))
	}
	sort.Slice(pkgs, func(i, j int) bool { return pkgs[i].Path < pkgs[j].Path })
	return pkgs, nil
}

// Render writes the packages as the OpenSysMLAsBuilt package: one part per package
// with its path and imports, and one usage of each conformance requirement whose
// subject is that tree and whose design is OpenSysMLLayers::codebase.
func Render(pkgs []GoPackage) []byte {
	var b bytes.Buffer
	b.WriteString("// Generated from `go list` by `make self-model-facts`; not committed. What the module builds,\n")
	b.WriteString("// held to the design by the requirements of examples/self-model/conformance.sysml.\n")
	fmt.Fprintf(&b, "package %s {\n", Package)
	b.WriteString("    private import OpenSysMLConformance::*;\n")
	b.WriteString("    private import OpenSysMLLayers::codebase;\n\n")
	b.WriteString("    part tree : BuiltTree {\n")
	for i, pkg := range pkgs {
		fmt.Fprintf(&b, "        part package%d :> packages {\n", i+1)
		fmt.Fprintf(&b, "            :>> path = %s;\n", quote(pkg.Path))
		switch len(pkg.Imports) {
		case 0:
			b.WriteString("            :>> imports = null;\n")
		case 1:
			fmt.Fprintf(&b, "            :>> imports = %s;\n", quote(pkg.Imports[0]))
		default:
			b.WriteString("            :>> imports = (\n")
			for j, imp := range pkg.Imports {
				sep := ","
				if j == len(pkg.Imports)-1 {
					sep = ""
				}
				fmt.Fprintf(&b, "                %s%s\n", quote(imp), sep)
			}
			b.WriteString("            );\n")
		}
		b.WriteString("        }\n")
	}
	b.WriteString("    }\n\n")
	for _, req := range Requirements() {
		fmt.Fprintf(&b, "    requirement %s : %s { subject built = tree; in designed = codebase; }\n",
			strings.TrimPrefix(req.Name, Package+"::"), req.Definition)
	}
	b.WriteString("}\n")
	return b.Bytes()
}

// quote writes a Go import path as a SysML string literal.
func quote(path string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(path) + `"`
}
