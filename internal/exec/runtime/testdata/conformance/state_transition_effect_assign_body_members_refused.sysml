package test {
    // The members an effect assignment's body declares are not performed, so
    // the effect is refused rather than run without them.
    state TestTransitionEffectAssignBodyMembers {
        attribute counter : Integer = 0;
        attribute other : Integer = 0;

        entry; then init;
        state init;
        state active;

        succession first init then active;
        transition first active do assign counter := counter + 1 {
            assign other := 2;
        } then done;
    }
}
