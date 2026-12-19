package Against {
    private import ScalarValues::*;

    metadata def Tier {
        attribute position : Integer;
    }

    part sys {
        part a { @Tier { position = 1; } in attribute level : Integer; }
        part b {
            @Tier { position = 2; }
            part b1;
            part b2;
        }
        part c { @Tier { position = 3; } }
        part d { @Tier { position = 4; } out attribute level : Integer; }
        // Both run from a later rank to an earlier one.
        connect c to a;
        flow d.level to a.level;
    }

    view v {
        expose sys::**;
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::TB; }
        @DiagramLayout::Rank about Tier::position;
    }
}
