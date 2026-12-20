package D {
    private import ScalarValues::*;
    public import Lib::Thing;
    public import Lib::*;
    metadata def Safety;
    package Filtered { public import D::*; filter @Safety; }
    calc def Outer { in r : Real; calc inner { in q : Real; q * 2 } return a : Real = r * r; }
    rendering def RD;
    rendering shared : RD;
    view def VD { render shared; }
    view vw : VD { render rendering own : RD; }
    occurrence def Occ { attribute tv : Integer; }
}
package Lib { part def Thing; part def Other; }
