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

package NestedReview {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action assemble {
        action fetch;
        action build {
            action cut;
            action weld;
            first cut then weld;
        }
        action inspect;
        first start then fetch;
        first fetch then build;
        first build then inspect;
        first inspect then done;
    }
    part bench { perform assemble.build; }
    view nestedView : ActionFlowView {
        expose assemble;
        metadata Layout about bench { x = 320; y = 120; width = 380; height = 300; }
    }
}

package WrapReview {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action run {
        action load;
        action weld;
        first start then load;
        first load then weld;
        first weld then done;
    }
    part robot {
        perform run.load;
        perform run.weld;
    }
    view laneView : ActionFlowView {
        expose run;
        metadata Layout about robot { x = 320; y = 120; width = 168; height = 90; }
    }
}

package SizedLaneReview {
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
        part robot {
            perform run.load;
            perform run.weld;
        }
    }
    view directionView : ActionFlowView {
        expose run;
        metadata Layout about line::robot { x = 320; y = 120; width = 300; height = 240; }
    }
}

package LaneClearance {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action run {
        action fetch;
        action work;
        action ship;
        first fetch then work;
        first work then ship;
    }
    part bench { perform run.work; }
    view clearanceView : ActionFlowView {
        expose run;
        metadata Layout about bench { x = 20; y = 30; width = 140; height = 250; }
    }
}

package LanePins {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action run {
        action load { out item payload; }
        action weld { in item payload; }
        first load then weld;
    }
    part robot {
        perform run.load;
        perform run.weld;
    }
    view pinView : ActionFlowView {
        expose run;
        metadata Layout about robot { x = 320; y = 120; width = 130; height = 90; }
    }
}
