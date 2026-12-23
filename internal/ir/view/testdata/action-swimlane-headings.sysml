package LaneGrowthReview {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;
    action run {
        action load;
        action weld;
        action inspect;
        first start then load;
        first load then weld;
        first weld then inspect;
        first inspect then done;
    }
    part robot { perform run.load; perform run.weld; }
    part bench { perform run.inspect; }
    view growthView : ActionFlowView {
        expose run;
        metadata Layout about robot { x = 320; y = 120; width = 50; height = 90; }
        metadata Layout about bench { x = 374; y = 120; width = 120; height = 160; }
    }
}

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
