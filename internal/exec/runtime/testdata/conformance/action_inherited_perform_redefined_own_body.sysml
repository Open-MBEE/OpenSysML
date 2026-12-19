// A redefining action with a body of its own is performed from the inherited
// perform: its own steps run along with the ones it inherits from the action
// it redefines (KerML 1.1 §7.3.4.5), which a part redefining nothing runs alone.
package test {
    private import ScalarValues::*;
    part def Base {
        attribute baseRuns : Integer := 0;
        attribute ownRuns : Integer := 0;
        action step {
            assign baseRuns := baseRuns + 1;
        }
        action run {
            perform step;
        }
    }
    part redefining : Base {
        action :>> step {
            assign ownRuns := ownRuns + 1;
        }
    }
    part inheriting : Base;
}
