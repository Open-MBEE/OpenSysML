// A call in an inherited body gives its arguments in the order of the action it
// names: a performer redefining only the later input, which its own action then
// lists first, takes each argument for the input the call wrote it for.
package test {
    private import ScalarValues::*;
    part def Base {
        attribute r : Integer := 0;
        action step {
            in a : Integer;
            in b : Integer;
            assign r := a * 10 + b;
        }
        action run {
            action s = step(1, 2);
        }
    }
    part redefining : Base {
        action :>> step {
            in :>> b;
        }
    }
    part renaming : Base {
        action :>> step {
            in c : Integer :>> b;
        }
    }
    part inheriting : Base;
}
