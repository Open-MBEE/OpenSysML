package codes

// workspaceCodes are the codes of the checks made of the workspace as a whole:
// how the documents it loads fit together, which no one document's analysis sees.
var workspaceCodes = []Entry{
	{
		Code: "library-declared-twice", Tier: TierWorkspace, Severity: "warning",
		Summary: "a library package declared by more than one document of the workspace",
		Meaning: "Two documents the workspace loads declare the same `library package`: two copies of the standard library under the workspace folder or the library path, a copy of a standard library file on the library path beside the bundled one, or a user library vendored twice. " +
			"Every reference to the package resolves to one copy — the first the index registered, which the message names — and the other is unused, so edits to it change nothing; a filtered view or a metaclass lookup reading the duplicated declarations sees both. " +
			"Reported once per pair of trees the copies lie in, with the diagnostic span anchored in the first shadowed file. A grouped warning covers all duplicated packages in the pair, not just the ones in the file at the span. Remove the unused copies, or point `OPENSYSML_LIBRARY_PATH` at one tree; library-path locations are relative to that path. " +
			"A loaded `library package` under the name of a bundled one is not this: it replaces the bundled package, which `library-replaced` reports. " +
			"Where a loaded package replaces a library package that the library path declares twice, the warning says that neither copy is read.",
		Spec: "",
	},
	{
		Code: "library-replaced", Tier: TierWorkspace, Severity: "info",
		Summary: "a root package of a loaded document that replaces a library package of its name",
		Meaning: "A document the workspace loads declares a root package under the name of a package of the library: a development copy of a bundled library file, or a package that happens to share the name. " +
			"Every name the loaded documents state — an import, a typing, a query's `Named` — resolves to the loaded package, and the library's is not read, so a check that passes says nothing of the library's copy. " +
			"The message names the library file and says whether the text of the loaded file is identical to it or differs from it, by a digest of the two texts. " +
			"A file of an installed project the loaded projects use is the copy a usage asks for, and is not reported. Reported on each other such package, as information: it fails no run, `-warnings-as-errors` included, and `-quiet` leaves it out. Two loaded documents declaring the package are still two declarations, which a qualified name is ambiguous between. " +
			"Load the document only where its copy is the one meant, or rename the package.",
		Spec: "",
	},
}
