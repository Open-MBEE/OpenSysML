package test {
    private import ScalarValues::*;

    // The message a succession reaches is a step, and it subsets `m`: its performance is
    // one of `m`'s own, so `m` is not started beside `a` and `b` never runs.
    action run {
        attribute log : Integer = 0;

        message m;
        then action b { assign log := log * 10 + 2; }
        action a { assign log := log * 10 + 1; }
        then message f :> m;
    }
}
