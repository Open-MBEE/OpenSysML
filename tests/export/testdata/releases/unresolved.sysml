package Probe {
    part def Sample;
    requirement def Bound;
    requirement bounded : Bound;

    verification def Check {
        subject sample : Sample;
        objective {
            verify bounded :> missing;
        }
    }
}
