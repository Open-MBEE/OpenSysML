// A collection the constraint itself declares holds what the check binds, so
// it is read on the check and never on an exemplar of the constraint.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*];
        in sample : Integer[0..1] subsets samples default = 1;
        size(samples) == 0
    }
    part def A {
        assert constraint check : Check { in sample = null; }
    }
}
