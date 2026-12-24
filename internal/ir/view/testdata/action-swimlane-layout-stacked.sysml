package LaneStacked {
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;

	action runA {
		action load;
		action weld;
		action grind;
		action paint;
		first load then weld;
		first weld then grind;
		first grind then paint;
	}
	action runB {
		action pack;
		action post;
		first pack then post;
	}
	part line {
		part robot {
			perform runA.load;
		}
		part packer {
			perform runB.pack;
		}
	}

	// Two flows, the lane of the second placed under the lane of the first.
	view stackedView : ActionFlowView {
		expose runA;
		expose runB;
		metadata Layout about line::robot { x = 320; y = 120; }
		metadata Layout about line::packer { x = 320; y = 420; }
	}

    // The same, the lanes too close for the second flow's header to clear the first lane.
    view closeView : ActionFlowView {
        expose runA;
        expose runB;
        metadata Layout about line::robot { x = 320; y = 120; }
        metadata Layout about line::packer { x = 320; y = 330; }
    }

    view overlappingFramesView : ActionFlowView {
        expose runA;
        expose runB;
        metadata Layout about runA { x = 304; y = 28; width = 402; height = 270; }
        metadata Layout about runB { x = 304; y = 238; width = 174; height = 357; }
        metadata Layout about runA::load { x = 336; y = 229; }
        metadata Layout about runB::post { x = 320; y = 542; }
        metadata Layout about line::robot { x = 320; y = 120; width = 142; height = 162; }
        metadata Layout about line::packer { x = 320; y = 330; width = 142; height = 162; }
    }

	action runAll {
		action load;
		action pack;
		first load then pack;
	}
	part cell {
		part robot {
			perform runAll.load;
		}
		part packer {
			perform runAll.pack;
		}
	}

	// One flow holding both lanes, as close: no frame comes between them.
	view oneFlowView : ActionFlowView {
		expose runAll;
		metadata Layout about cell::robot { x = 320; y = 120; }
		metadata Layout about cell::packer { x = 320; y = 330; }
	}
}
