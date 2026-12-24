package LaneFrameNeighbours {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action flowA {
        action load;
        action pack;
        first load then pack;
    }
    action flowB {
        action startB;
        action finish;
        first startB then finish;
    }
    part pA { perform flowA.load; }
    part pB1 { perform flowB.startB; }
    part pB2 { perform flowB.finish; }
    view flowView : ActionFlowView {
        expose flowA;
        expose flowB;
        metadata Layout about pA { x = 80; y = 180; width = 140; height = 180; }
        metadata Layout about pB1 { x = 350; y = 180; width = 140; height = 180; }
    }
}
