// An action nested in an action is one of its `subactions` (SysML v2
// checkActionUsageSubactionSpecialization), the inherited ones included, so a
// constraint of the action checked about no object counts them when it reads
// the feature bare.
package test {
    private import SequenceFunctions::size;

    action def Job {
        action work;
        action rest;
    }
    action job : Job {
        action extra;
        assert constraint three { size(subactions) == 3 }
    }
}
