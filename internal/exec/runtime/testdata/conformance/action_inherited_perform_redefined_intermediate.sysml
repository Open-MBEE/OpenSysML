// A performer's own redefinition of the performed action stands over the one a
// supertype states beside its redefinition of the performing action.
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
    part def Middle :> Base {
        action :>> step {
            in :>> newName default = "middle";
        }
        action :>> run;
    }
    part def Leaf :> Middle {
        action :>> step {
            in :>> newName default = "leaf";
        }
    }
    part leaf : Leaf;
    part mid : Middle;
}
