// A perform in an inherited action body performs the nearest redefinition of
// the action it names: the leaf definition's over its supertype's, a usage's
// over its definition's, and the supertype's where the leaf adds none, also
// where the supertype redefines the performing action beside the performed one.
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
    part def Passing :> Middle;
    part leaf : Leaf;
    part passing : Passing;
    part usage : Leaf {
        action :>> step {
            in :>> newName = "usage";
        }
    }
}
