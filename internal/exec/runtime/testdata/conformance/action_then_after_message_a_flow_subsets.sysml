package test {
    private import ScalarValues::*;

    // A flow no succession touches is no step, `ref` or not, so its subsetting the
    // message performs nothing: the message is the one start (SysML v2 7.17.4).
    action run {
        attribute log : Integer = 0;

        message m;
        then action b { assign log := 42; }
        flow r :> m;
    }
}
