package libs

import "github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"

// reflectiveLibraries are the root packages of the reflective abstract syntax
// libraries: KerML (KerML 9.2.17) and SysML (SysML 9.2.20).
var reflectiveLibraries = []string{"KerML", "SysML"}

// ReflectiveDeclarations returns the qualified names the bundled library's reflective packages
// declare types under, by simple name: an import or alias re-exporting a name is no declaration of it.
func ReflectiveDeclarations() map[string][]string {
	idx, _ := FrozenLibraryFrom(BundledSource())
	return reflectiveDeclarations(idx)
}

func reflectiveDeclarations(idx *symbols.Index) map[string][]string {
	declared := map[string][]string{}
	var walk func(pkg *symbols.Symbol)
	walk = func(pkg *symbols.Symbol) {
		for _, member := range pkg.Scope.Declarations() {
			switch {
			case member.Name == "":
			case member.Kind == symbols.SymbolPackage:
				walk(member)
			case !member.IsFeature():
				declared[member.Name] = append(declared[member.Name], idx.GetFQN(member))
			}
		}
	}
	for _, root := range reflectiveLibraries {
		for _, pkg := range idx.LookupLibrary(root) {
			if pkg.Kind == symbols.SymbolPackage {
				walk(pkg)
			}
		}
	}
	return declared
}
