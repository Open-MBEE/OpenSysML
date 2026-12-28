package test {
    private import ScalarValues::*;

    // A message nothing follows is no step: the sole `perform` is still the one the
    // flow starts at.
    action run {
        attribute log : Integer = 0;
        action def Work { }

        message m;
        perform action w : Work { assign log := log * 10 + 2; }
    }
}
