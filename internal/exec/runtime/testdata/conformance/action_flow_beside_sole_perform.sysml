package test {
    private import ScalarValues::*;

    // A flow connecting no ends that nothing follows is no step: the sole `perform`
    // is still the one the action starts at.
    action run {
        attribute log : Integer = 0;
        action def Work { }

        flow f;
        perform action w : Work { assign log := log * 10 + 2; }
    }
}
