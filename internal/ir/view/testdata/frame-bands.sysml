package FrameBands {
	private import DiagramLayout::*;

	part def Station {
		part storage;
		part gateway;
		part operator;
		part prime;
	}

	// One node placed, the rest left to the unplaced policy.
	view onePlaced {
		expose Station::*;
		filter @SysML::PartUsage;
		filter not @SysML::ViewUsage;
		metadata Layout about Station::storage { x = 144; y = 460; }
	}

	// Every node placed, the view annotated, so all three compartments are drawn.
	view allPlaced {
		doc /* The station's parts, each where the drawing puts it. */
		expose Station::*;
		filter @SysML::PartUsage;
		metadata Layout about Station::storage { x = 0; y = 0; }
		metadata Layout about Station::gateway { x = 120; y = 0; }
		metadata Layout about Station::operator { x = 0; y = 80; }
		metadata Layout about Station::prime { x = 120; y = 80; }
	}

	// Documentation over several lines, each of which the annotation compartment draws.
	view documented {
		doc /* The station's parts,
		     * each where the drawing puts it,
		     * told over four lines,
		     * the last of them here. */
		expose Station::*;
		filter @SysML::PartUsage;
		metadata Layout about Station::storage { x = 0; y = 0; }
		metadata Layout about Station::gateway { x = 120; y = 0; }
		metadata Layout about Station::operator { x = 0; y = 80; }
		metadata Layout about Station::prime { x = 120; y = 80; }
	}

	// A canvas with a node in the corner each compartment would hang at.
	view canvasCorners {
		expose Station::*;
		filter @SysML::PartUsage;
		metadata Canvas { width = 400; height = 300; }
		metadata Layout about Station::storage { x = 300; y = 0; width = 100; height = 40; }
		metadata Layout about Station::gateway { x = 0; y = 260; width = 100; height = 40; }
	}

	// A canvas too low for the exposes over the documentation, its corners free.
	view canvasLow {
		doc /* The station's parts,
		     * each where the drawing puts it,
		     * told over four lines,
		     * the last of them here. */
		expose Station::*;
		metadata Canvas { width = 900; height = 60; }
		metadata Layout about Station::storage { x = 0; y = 10; width = 100; height = 40; }
		metadata Layout about Station::gateway { x = 120; y = 10; width = 100; height = 40; }
	}

	// A canvas whose corners are free: the compartments stay on it.
	view canvasClear {
		expose Station::*;
		filter @SysML::PartUsage;
		metadata Canvas { width = 400; height = 300; }
		metadata Layout about Station::storage { x = 150; y = 130; width = 100; height = 40; }
		metadata Layout about Station::gateway { x = 150; y = 60; width = 100; height = 40; }
		metadata Layout about Station::operator { x = 150; y = 200; width = 100; height = 40; }
		metadata Layout about Station::prime { x = 20; y = 130; width = 100; height = 40; }
	}
}
