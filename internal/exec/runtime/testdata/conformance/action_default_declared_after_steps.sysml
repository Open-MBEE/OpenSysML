package test {
    private import ScalarValues::*;
    // An action's parameter is bound when the action starts, wherever its body declares it:
    // the default reads `loc` before the step that writes it.
    action counter {
        attribute loc : Integer := 1;
        attribute seen : Integer := 0;
        action inner {
            first start;
            then assign loc := 5;
            then assign seen := p;
            in p : Integer default loc;
        }
    }
}
