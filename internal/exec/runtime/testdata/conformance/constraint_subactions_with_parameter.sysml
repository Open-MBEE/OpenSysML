// Beside a parameter of the constraint, an action's nested actions, the
// inherited ones included, are still its `subactions` when read bare.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    action def Job {
        action work;
        action rest;
    }
    action job : Job {
        action extra;
        assert constraint three {
            in n : Integer = 3;
            size(subactions) == n
        }
    }
}
