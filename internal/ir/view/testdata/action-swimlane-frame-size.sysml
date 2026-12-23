package LaneFrameSize {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;

    action run {
        action load;
        action finish;
        first load then finish;
    }
    part p1 { perform run.load; }
    part p2 { perform run.finish; }

    view inlineView : ActionFlowView {
        expose run;
        metadata Layout about run { x = 50; y = 50; width = 120; height = 100; }
        metadata Layout about p1 { x = 80; y = 120; width = 180; height = 200; }
    }
    view separateView : ActionFlowView {
        expose run;
        metadata Layout about p1 { x = 80; y = 120; width = 180; height = 200; }
    }
}
