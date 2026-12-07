package Ranked {
    private import ScalarValues::*;

    metadata def Tier {
        attribute position : Integer;
    }
    metadata def Lane {
        attribute order : Real = 7.5;
    }
    metadata def Tag {
        attribute label : String;
    }

    part sys {
        part u1;
        part c {
            @Tier { position = 2; }
            part z { @Tier { position = 2; } }
            part y { @Tier { position = 1; } }
            part x;
        }
        part u2;
        part a { @Tier { position = 1; } }
        part b { @Tier { position = 1; } }
        part l { @Lane; }
        part m { @Lane { order = 2.5; } }
        part t { @Tag { label = "last"; } }
        connect a to c;
    }

    view ranked {
        expose sys::**;
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::BT; }
        @DiagramLayout::Rank about Tier::position;
        @DiagramLayout::Rank about Lane::order;
        @DiagramLayout::Rank about Tag::label;
    }

    view tree {
        expose sys::**;
        render Views::asTreeDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::RL; }
        @DiagramLayout::Rank about Tier::position;
    }

    view unarranged {
        expose sys::**;
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement;
    }

    view outer {
        expose sys::**;
        render Views::asInterconnectionDiagram;
        view inner {
            expose sys::**;
            render Views::asInterconnectionDiagram;
            @DiagramLayout::Rank about Tier::position;
        }
    }

    use case operate;

    view mixed {
        expose sys::**;
        expose operate;
        render OpenSysMLRenderings::asMixedDiagram;
        @DiagramLayout::Rank about Tier::position;
    }
}
