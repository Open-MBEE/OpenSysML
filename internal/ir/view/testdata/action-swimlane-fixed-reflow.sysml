package FixedLaneReflow {
    private import StandardViewDefinitions::*;
    private import DiagramLayout::*;

    action runA {
        action stepA;
        action stepB;
        first stepB then stepA;
    }
    action runB {
        action pack;
        action post;
        first pack then post;
    }
    part line {
        part robot {
            perform runA.stepA;
            perform runA.stepB;
        }
        part packer {
            perform runB.pack;
        }
    }
    view closeView : ActionFlowView {
        expose runA;
        expose runB;
        metadata Layout about line::robot { x = 16; y = 120; width = 142; height = 140; }
        metadata Layout about line::packer { x = 16; y = 310; }
    }
}
