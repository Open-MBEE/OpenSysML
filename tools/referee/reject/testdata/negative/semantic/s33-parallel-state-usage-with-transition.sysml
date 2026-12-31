// Invalid: A parallel state usage cannot have transitions to or from its substates (SysML 8.3.18.6 StateUsage; pilot validateStateUsageParallelSubactions).
package S33ParallelStateUsageWithTransition {
    state s parallel {
        state s1;
        state s2;
        transition first s1 then s2;
    }
}
