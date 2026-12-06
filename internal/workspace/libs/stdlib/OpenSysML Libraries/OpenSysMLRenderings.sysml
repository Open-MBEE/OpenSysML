library package OpenSysMLRenderings {
	doc /*
	 * NON-NORMATIVE rendering vocabulary for case and mixed diagrams, and
	 * for drawing what the exposed elements of a view are connected to.
	 * Models using it are valid SysML v2 and depend on this OpenSysML library.
	*/

	private import Views::*;

	rendering asCaseDiagram : GraphicalRendering[1] :> renderings;
	rendering asMixedDiagram : GraphicalRendering[1] :> renderings;

	view def CaseView {
		render asCaseDiagram;
	}

	view def MixedView {
		render asMixedDiagram;
	}

	metadata def ConnectionContext {
		doc /* Opt-in. The interconnection view it is stated in also draws
		 * what its exposed elements are connected to: each connection
		 * it exposes, and each connection with an end at an element it
		 * exposes or at one nested in it, together with the elements at
		 * the other ends and the elements that contain those ends, up
		 * to the element the connection is declared in. Nothing else
		 * of those containing elements is drawn. connectionType, when
		 * typed (`ref :>> connectionType : PowerInterface;`), keeps only
		 * the connections of that type; endType, when typed, keeps only
		 * the connections whose other ends are of that type or are
		 * features of an element of that type. A view stating none
		 * draws exactly what it exposes. */
		ref connectionType : Base::Anything[0..1];
		ref endType : Base::Anything[0..1];
	}
}
