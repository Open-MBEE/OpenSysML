package test {
    // The members an effect assignment's body declares are its own steps:
    // they are performed before the write is made.
    state TestTransitionEffectAssignBodyMembers {
        attribute counter : Integer = 0;
        attribute other : Integer = 0;

        entry; then init;
        state init;
        state active;

        succession first init then active;
        transition first active do assign counter := other + 1 {
            assign other := 2;
        } then done;
    }
}
