package test {
    private import ScalarValues::*;
    // A parameter of an assignment is bound when the assignment starts, as an action's is:
    // its default reads what earlier steps of the body have not yet written, a binding (`=`) follows them.
    action counter {
        attribute loc : Integer := 1;
        attribute byDefault : Integer := 0;
        attribute byBinding : Integer := 0;
        attribute afterStep : Integer := 0;
        attribute w : Integer := 0;
        assign w := 1 { assign loc := 5; in p : Integer default loc; then assign byDefault := p; }
        then assign w := 2 { assign loc := 6; in p : Integer = loc; then assign byBinding := p; }
        then assign loc := 7;
        then assign w := 3 { in p : Integer default loc; assign afterStep := p; }
    }
}
