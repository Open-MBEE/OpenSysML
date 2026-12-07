package Typed {
    private import ScalarValues::*;

    metadata def Tier {
        attribute position : Integer;
    }
    metadata def Stage {
        attribute order : Integer;
    }

    part sys {
        part a { @Tier { position = 3; } @Stage { order = 1; } }
        part b { @Tier { position = 2; } @Stage { order = 3; } }
        part c { @Tier { position = 1; } @Stage { order = 2; } }
    }

    // States a direction and a Rank for every view typed by it.
    view def Layered {
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::TB; }
        @DiagramLayout::Rank about Tier::position;
    }
    view def Refined :> Layered;

    view fromDefinition : Layered { expose sys::**; }
    view fromInherited : Refined { expose sys::**; }
    view own {
        expose sys::**;
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::RL; }
        @DiagramLayout::Rank about Stage::order;
    }
    view both : Layered {
        expose sys::**;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::RL; }
        @DiagramLayout::Rank about Stage::order;
    }
    // States a direction only: the Rank is the definition's.
    view directionOnly : Layered {
        expose sys::**;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::BT; }
    }
}
