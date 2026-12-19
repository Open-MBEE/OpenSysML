// A KerML flow states `all` after `flow`, and a succession flow does the same
// (KerML.xtext FlowDeclaration, SuccessionFlow).
package SufficientFlows {
	class C { feature x; feature y; }
	behavior B {
		feature fa : C;
		feature fb : C;
		flow all g from fa.x to fb.y;
		flow all fa.x to fb.y;
		succession flow all f from fa.x to fb.y;
		succession flow all fa.x to fb.y;
		succession flow all : C from fa.x to fb.y;
		succession flow f2 from fa.x to fb.y;
	}
}
