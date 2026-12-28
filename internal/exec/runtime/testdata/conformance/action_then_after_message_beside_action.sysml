package test {
    private import ScalarValues::*;

    // The message is unordered against `a` and performed from the start, so the step
    // its `then` introduces runs (SysML v2 7.17.4).
    action run {
        attribute log : Integer = 0;

        action a { assign log := log * 10 + 1; }
        message m;
        then action b { assign log := log * 10 + 2; }
    }
}
