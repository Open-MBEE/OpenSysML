// A perform in an inherited action body naming an action the performer's usage
// redefines performs the redefining action (KerML 1.1 §7.3.4.5); a part that
// redefines nothing performs the inherited one.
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
    part redefining : Base {
        action :>> step {
            in :>> newName = "usage";
        }
    }
    part inheriting : Base;
}
