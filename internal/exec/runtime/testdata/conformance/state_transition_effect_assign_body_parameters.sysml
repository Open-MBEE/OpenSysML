package test {
    // A parameter an effect assignment's body declares is a feature its steps
    // may read: it is no step of the effect, so the transition still fires.
    item def Sample;
    state TestTransitionEffectAssignBodyParameters {
        attribute counter : Integer = 0;
        attribute other : Integer = 0;

        entry; then init;
        state init;
        state active;

        succession first init then active;
        transition first active do assign counter := other + 1 {
            in item sample : Sample;
            out attribute result : Integer = 7;
            out q;
            assign other := result;
        } then done;
    }
}
