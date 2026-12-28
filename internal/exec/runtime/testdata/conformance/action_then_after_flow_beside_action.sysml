package test {
    private import ScalarValues::*;

    // The flow, connecting no ends, is unordered against `a` and performed from the
    // start, so the step its `then` introduces runs (SysML v2 7.17.4).
    action run {
        attribute log : Integer = 0;

        action a { assign log := log * 10 + 1; }
        flow f;
        then action b { assign log := log * 10 + 2; }
    }
}
