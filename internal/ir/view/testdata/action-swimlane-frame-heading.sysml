package LaneHeading {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action cycle {
        action load;
        action finish;
        first start then load;
        first load then finish;
        first finish then done;
    }
    part loader { perform cycle.load; }
    part finisher { perform cycle.finish; }
    view laneView : ActionFlowView {
        expose cycle;
        metadata Layout about loader { x = 800; y = 600; width = 150; height = 180; }
    }
}
