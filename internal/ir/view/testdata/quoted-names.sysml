// Names that need quotes, drawn as nodes and as alias edges: a name spelled like a
// positional address ('@0'), one holding the qualifier ('a::b') and one with a space.
// Each is identified by its name as written, apart from the address or path it resembles.
package QuotedNames {
	private import Views::*;
	private import StandardViewDefinitions::*;

	package Lib {
		part def Valve;
		part def '@0';
		part def 'a::b';
		part def 'needs quotes';
	}
	package Uses {
		alias '@0' for Lib;
		alias '@12' for Lib;
		alias 'a::b' for Lib;
		alias 'needs quotes' for Lib;
		alias plain for Lib;
	}
	part def Plant {
		part '@1' : Lib::Valve;
		part 'x::y' : Lib::Valve;
		part 'spaced name' : Lib::Valve;
		part plain : Lib::Valve;
	}
	view packages : GeneralView {
		filter @SysML::Package;
		expose QuotedNames;
		expose Lib;
		expose Uses;
	}
	view parts {
		expose Plant;
		expose Lib::*;
	}
	view members : GeneralView {
		expose Uses::**;
		expose Plant::**;
	}
}
