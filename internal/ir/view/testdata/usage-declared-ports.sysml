// Issue 2931: battery2 declares its port itself, battery1 has its port from its definition; both
// are pins on the border of their parts (SysML 8.2.3.11).
package ProductPkg {
    part def Product  {
    }
    part def Battery {
        port powerOut;
    }
    part def Computer {
        port powerIn1;
        port powerIn2;
    }
    part proto : Product {
        part computer : Computer;
        part battery1 : Battery;
        part battery2 {
            port PowerOut;
        }
        connect battery1.powerOut to computer.powerIn1;
        connect battery2.PowerOut to computer.powerIn2;
    }
}

package PrototypeStructuralViewPkg {
    private import ProductPkg::*;

    view def ProductStructuralView;

    view productStructuralView : ProductStructuralView {
        filter @SysML::PartUsage or
               @SysML::PortUsage or
               @SysML::ConnectionUsage;
        expose ProductPkg::proto::**;
        
        render Views::asInterconnectionDiagram;
    }
}

package NestedPorts {
    port def Bus { port lane; }
    part rig {
        part hub { port bus { port lane; } }
        part tap { port bus : Bus; }
        part sink { port a; port b; }
        connect hub.bus.lane to sink.a;
        connect tap.bus.lane to sink.b;
    }

    // A declared port with a port of its own, declared in it or had from its type, stays a
    // node holding that port, where the connection naming it ends.
    view wiring {
        expose rig::**;
        render Views::asInterconnectionDiagram;
    }
}

package Unconnected {
    part bench {
        part lone { port q; }
        part base { abstract port ap; }
    }

    // A declared port no connector ends at is still drawn, as any declared member is, and
    // the text names it by its keyword as written.
    view parts {
        expose bench;
        render Views::asInterconnectionDiagram;
    }
}
