// A collection the constraint itself declares holds what the check binds, so
// it is read on the check and never on an exemplar of the constraint.
// Known limit: the bound subsetter is not gathered into `samples`, so this is
// violated where the specification has it hold.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*];
        in sample : Integer[0..1] subsets samples default = 1;
        samples == 5
    }
    part def A {
        assert constraint check : Check { in sample = 5; }
    }
}
