// A body expression written in a `for` loop's sequence declares its own parameter, which the
// collection reads when it is evaluated, before the loop variable is bound.
package test {
    private import ScalarValues::*;
    private import ControlFunctions::*;
    action a {
        attribute vs : Integer [*] = (1, 2, 3);
        out attribute total : Integer := 0;
        for x in vs->collect { in y; attribute k : Integer = 1; y + k } {
            assign total := total + x;
        }
    }
}
