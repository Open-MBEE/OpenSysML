package Probe {
    part def Sample;
    requirement def Bound;
    requirement lower : Bound;
    requirement upper : Bound;
    requirement nominal : Bound;
    requirement bounded : Bound;

    part sample : Sample {
        satisfy bounded :> lower, upper, nominal by sample;
    }

    verification def Check {
        subject sample : Sample;
        objective {
            verify bounded :> lower, upper, nominal;
        }
    }
}
