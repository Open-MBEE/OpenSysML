package test {
    // A transition's effect assignment may end in a body (SysML 8.2.2.18.3
    // TransitionAssignmentActionUsage); a body that only annotates it leaves
    // the write it states, and the transition still ends at its own `then`.
    state TestTransitionEffectAssignBody {
        attribute counter : Integer = 0;

        entry; then init;
        state init;
        state active;

        succession first init then active;
        transition first active do assign counter := counter + 1 {
            doc /* The one count. */
        } then done;
    }
}
