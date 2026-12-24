package Probe {
    part def Sample;
    requirement def Bound;
    requirement lower : Bound;
    requirement bounded : Bound;

    verification def Check {
        subject sample : Sample;
        objective {
            verify lower;
        }
    }

    verification def Recheck :> Check {
        objective {
            verify bounded :>> lower;
        }
    }
}
