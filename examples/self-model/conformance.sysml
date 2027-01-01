// What is built, and the requirements that hold it to what layers.sysml designs. The as-built
// tree is generated from `go list` (`make self-model-facts`) and is not committed; each
// requirement is that a calculation listing its offenders returns none.
// ../../tests/hygiene/layering_test.go evaluates them.
package OpenSysMLConformance {
    private import ScalarValues::*;
    private import ControlFunctions::*;
    private import SequenceFunctions::*;
    private import OpenSysMLLayers::*;

    // One Go package the module builds, named by its path from the module root, and the
    // packages of the module it imports.
    part def BuiltPackage {
        attribute path : String;
        attribute imports : String[*];
    }

    // The packages under internal/ and cmd/ and those of the module they import.
    part def BuiltTree {
        part packages : BuiltPackage[*];
    }

    calc def LayersOf {
        doc /* The layers that hold the package at a path. */
        in path : String;
        in designed : LayeredCodebase;
        return : Layer[*] = designed.layers->select { in l : Layer; includes(l.packages.path, path) };
    }

    calc def ImportsOf {
        doc /* A built package's imports, each written `importer -> imported` as layers.sysml writes
         * an excepted import.
         */
        in b : BuiltPackage;
        return : String[*] = b.imports->collect { in imported : String; b.path + " -> " + imported };
    }

    calc def ImportsNotPermitted {
        doc /* A built package's imports of packages its layer may not import, a package no layer
         * holds among them.
         */
        in b : BuiltPackage;
        in designed : LayeredCodebase;
        return : String[*] = b.imports->select { in imported : String;
            not includes(LayersOf(b.path, designed).mayImport.packages.path, imported) }
            ->collect { in imported : String; b.path + " -> " + imported };
    }

    calc def UnallocatedPackages {
        doc /* The built packages no layer holds. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = built.packages->select { in b : BuiltPackage;
            isEmpty(LayersOf(b.path, designed)) }->collect { in b : BuiltPackage; b.path };
    }

    calc def PackagesInSeveralLayers {
        doc /* The built packages more than one layer holds. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = built.packages->select { in b : BuiltPackage;
            size(LayersOf(b.path, designed)) > 1 }->collect { in b : BuiltPackage; b.path };
    }

    calc def UnbuiltPackages {
        doc /* The packages a layer holds that the module does not build. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = designed.layers.packages.path->select { in path : String;
            not includes(built.packages.path, path) };
    }

    calc def ImportsOutsideTheLayers {
        doc /* The built imports the layers do not permit and that are not tolerated. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = built.packages->collect { in b : BuiltPackage; ImportsNotPermitted(b, designed) }
            ->select { in edge : String; not includes(designed.tolerated, edge) };
    }

    calc def RemovedImportsBuilt {
        doc /* The built imports the layering had removed. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = built.packages->collect { in b : BuiltPackage; ImportsOf(b) }
            ->select { in edge : String; includes(designed.removed, edge) };
    }

    calc def ToleratedImportsGone {
        doc /* The tolerated imports that are no longer built, or that the layers now permit. */
        in built : BuiltTree;
        in designed : LayeredCodebase;
        return : String[*] = designed.tolerated->excluding(
            built.packages->collect { in b : BuiltPackage; ImportsNotPermitted(b, designed) });
    }

    requirement def EveryBuiltPackageHasALayer {
        doc /* Name the package in the layer that holds its directory. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(UnallocatedPackages(built, designed)) }
    }

    requirement def NoPackageHasTwoLayers {
        doc /* Leave the package in one layer. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(PackagesInSeveralLayers(built, designed)) }
    }

    requirement def EveryDesignedPackageIsBuilt {
        doc /* Remove the package from its layer. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(UnbuiltPackages(built, designed)) }
    }

    requirement def ImportsFollowTheLayers {
        doc /* Remove the import, or move the package to the layer it belongs to. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(ImportsOutsideTheLayers(built, designed)) }
    }

    requirement def RemovedImportsStayRemoved {
        doc /* Remove the import; the layering took that edge out. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(RemovedImportsBuilt(built, designed)) }
    }

    requirement def ToleratedImportsStillExist {
        doc /* Move the import from tolerated to removed so it cannot return. */
        subject built : BuiltTree;
        in designed : LayeredCodebase;
        require constraint { isEmpty(ToleratedImportsGone(built, designed)) }
    }
}
