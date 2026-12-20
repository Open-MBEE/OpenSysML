// A perform inside an `if` of an inherited action body is dispatched as one
// at the body's top level is: the guard reads the performer's redefinition of
// the constraint, and the performed name its redefinition of the action.
package test {
    private import ScalarValues::*;
    part def Base {
        attribute label : String := "start";
        action def Rename {
            in attribute newName : String;
            assign label := newName;
        }
        abstract constraint ready;
        abstract action step : Rename {
            in :>> newName default = "base";
        }
        action run {
            if ready.result {
                perform step;
            }
        }
    }
    part redefining : Base {
        constraint :>> ready {
            true == true
        }
        action :>> step {
            in :>> newName = "usage";
        }
    }
    part declining : Base {
        constraint :>> ready {
            true == false
        }
        action :>> step {
            in :>> newName = "usage";
        }
    }
}
