// A body expression written in a `for` loop's sequence is evaluated before the loop variable is
// bound, so a name spelled as the variable reads the feature declared outside the loop.
package test {
    private import ScalarValues::*;
    private import ControlFunctions::*;
    attribute xs : Integer [*] = (1, 2, 3);
    action a {
        out attribute total : Integer := 0;
        for xs in xs->collect { in y; y + xs#(1) } {
            assign total := total + xs;
        }
        for xs in xs->collect { in y; y + xs#(1) } action body {
            assign total := total + xs;
        }
    }
}
