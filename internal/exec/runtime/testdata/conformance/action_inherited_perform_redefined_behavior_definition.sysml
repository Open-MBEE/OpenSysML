// A perform in an inherited body of an action definition performs the action
// the running behavior redefines, whether a specializing definition or a typed
// usage states the redefinition; the definition itself performs its own.
package test {
    private import ScalarValues::*;
    action def Mark {
        in attribute level : Integer;
        out attribute marked : Integer = level;
    }
    action def Base {
        abstract action step : Mark {
            in :>> level default = 1;
        }
        action run {
            perform step;
        }
        first start then run;
    }
    action def Derived :> Base {
        action :>> step {
            in :>> level = 2;
        }
    }
    action usage : Base {
        action :>> step {
            in :>> level = 3;
        }
    }
}
