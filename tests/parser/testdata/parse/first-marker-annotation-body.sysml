package FirstMarkerAnnotationBody {
	metadata def Reviewed;
	action def A {
		action compute;
		first compute {
			doc /* where the flow starts */
			comment /* a note on the marker */
			@Reviewed;
		}
	}
}
