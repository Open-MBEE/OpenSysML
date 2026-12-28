package test {
    private import ScalarValues::*;

    // A `ref flow` nothing follows is no step, so its subsetting the message performs
    // nothing: the message still starts beside `a` and `b` follows it (SysML v2 7.17.4).
    action run {
        attribute log : Integer = 0;

        action a { assign log := log * 10 + 1; }
        message m;
        then action b { assign log := log * 10 + 2; }
        ref flow r :> m;
    }
}
