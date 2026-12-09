// `then done;` in a state body after a state or an `entry` action names the done
// the state inherits as a transition's end; after `do` or `exit` it keeps its reading.
package ThenDone {
    state def AfterState {
        entry; then s1;
        state s1;
        then s2;
        state s2;
        then done;
    }
    state def AfterEntry {
        entry; then done;
    }
    state def AfterDo {
        do action work;
        then done;
    }
    state def AfterExit {
        exit action leave;
        then done;
    }
}
