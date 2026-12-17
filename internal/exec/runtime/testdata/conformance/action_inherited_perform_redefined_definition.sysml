// A perform in an inherited action body naming an action a specializing
// definition redefines performs the redefining action on a part of that
// definition (KerML 1.1 §7.3.4.5).
package test {
    private import ScalarValues::*;
    part def Base {
        attribute label : String := "start";
        action def Rename {
            in attribute newName : String;
            assign label := newName;
        }
        abstract action step : Rename {
            in :>> newName default = "base";
        }
        action run {
            perform step;
        }
    }
    part def Derived :> Base {
        action :>> step {
            in :>> newName = "derived";
        }
    }
    part specialized : Derived;
    part base : Base;
}
