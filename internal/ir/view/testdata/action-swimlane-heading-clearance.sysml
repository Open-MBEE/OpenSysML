package OrthogonalReview {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action cycle {
        action load;
        action finish;
        first start then load;
        first load then finish;
        first finish then done;
    }
    part line {
        part WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW {
            perform cycle.load;
        }
        part other { perform cycle.finish; }
    }
    view laneView : ActionFlowView {
        expose cycle;
        metadata Layout about line::WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW {
            x = 320; y = 120; width = 100; height = 180;
        }
    }
}
package TightReview {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action run {
        action load;
        action weld;
        first start then load;
        first load then weld;
        first weld then done;
    }
    part WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW {
        perform run.load;
    }
    part bench { perform run.weld; }
    view lowView : ActionFlowView {
        expose run;
        metadata Layout about WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW {
            x = 320; y = 120; width = 100; height = 26;
        }
        metadata Layout about bench { x = 424; y = 120; width = 72; height = 160; }
    }
}
