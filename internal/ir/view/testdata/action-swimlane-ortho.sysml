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
