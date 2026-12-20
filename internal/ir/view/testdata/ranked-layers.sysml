package LayeredPlatform {
    private import ScalarValues::*;

    // A layer's position in the stack. Position 1 is drawn at the top.
    metadata def Tier {
        attribute position : Integer;
    }

    part def Layer;
    part def Side;

    part platform {
        // Declared out of order on purpose: the drawing should follow
        // Tier::position, not the order of declaration.
        part records : Layer {
            @Tier { position = 4; }
            part business : Side;
            part system : Side;
        }
        part foundation : Layer {
            @Tier { position = 1; }
        }
        part reaction : Layer {
            @Tier { position = 5; }
        }
        part domain : Layer {
            @Tier { position = 2; }
            part business : Side;
            part system : Side;
        }
        part metamodel : Layer {
            @Tier { position = 3; }
            part business : Side;
            part system : Side;
        }
    }

    view layers {
        expose platform::**;
        render Views::asInterconnectionDiagram;
        @DiagramLayout::Arrangement { direction = DiagramLayout::Direction::TB; }
        @DiagramLayout::Rank about Tier::position;
    }
}
