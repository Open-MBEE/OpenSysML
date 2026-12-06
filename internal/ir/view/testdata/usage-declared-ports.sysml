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
