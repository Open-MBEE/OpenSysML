package test {
    private import ScalarValues::*;

    // The message is the one start although a `ref flow` nothing follows subsets it:
    // that flow is no step, so it performs nothing (SysML v2 7.17.4).
    action run {
        attribute log : Integer = 0;

        message m;
        then action b { assign log := 42; }
        ref flow r :> m;
    }
}
