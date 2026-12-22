package SpacedLanes {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;

    action run {
        action load;
        action weld;
        first start then load;
        first load then weld;
        first weld then done;
    }
    part line {
        part 'assembly arm' { perform run.load; }
        part 'assembly  arm' { perform run.weld; }
    }
    view sizedView : ActionFlowView {
        expose run;
        metadata Layout about line::'assembly arm' { x = 320; y = 120; width = 220; height = 180; }
        metadata Layout about line::'assembly  arm' { x = 640; y = 120; width = 220; height = 180; }
    }
}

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
        part other {
            perform cycle.finish;
        }
    }
    view laneView : ActionFlowView {
        expose cycle;
        metadata Layout about line::WWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWWW {
            x = 320; y = 120; width = 100; height = 180;
        }
    }
}

package LaneSubflows {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;

    action mill {
        action stage;
        action shape {
            action rough;
            then action finish;
        }
        first stage then shape;
    }
    part press { perform mill.shape; }
    view nestedView : ActionFlowView {
        expose mill;
        metadata Layout about press { x = 600; y = 200; width = 500; height = 320; }
    }

    action assemble {
        action cut;
        action weld;
        first cut then weld;
    }
    part arm {
        perform assemble.cut;
        perform assemble.weld;
    }
    view compactView : ActionFlowView {
        expose assemble;
        metadata Layout about arm { x = 320; y = 120; width = 160; height = 90; }
    }
    view shortView : ActionFlowView {
        expose assemble;
        metadata Layout about arm { x = 320; y = 120; width = 100; height = 90; }
    }
}
