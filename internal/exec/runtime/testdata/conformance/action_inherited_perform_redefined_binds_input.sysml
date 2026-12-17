// An abstract action with an input nothing binds is performable from an
// inherited body once the performer redefines it to bind the input; a part
// that leaves it unbound fails on the unbound parameter.
package test {
    private import ScalarValues::*;
    part def Base {
        attribute label : String := "start";
        action def Rename {
            in attribute newName : String;
            assign label := newName;
        }
        abstract action step : Rename;
        action run {
            perform step;
        }
    }
    part binding : Base {
        action :>> step {
            in :>> newName = "bound";
        }
    }
    part unbound : Base;
}
