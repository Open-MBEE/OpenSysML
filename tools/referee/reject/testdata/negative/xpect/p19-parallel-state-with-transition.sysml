// Invalid: A parallel state cannot have transitions to or from its substates (SysML 8.3.18.5 validateStateDefinitionParallelSubactions; pilot StateUsage_invalid.sysml.xt).
package P19ParallelStateWithTransition {
    state def S parallel {
        state s1;
        state s2;
        transition first s1 then s2;
    }
}
