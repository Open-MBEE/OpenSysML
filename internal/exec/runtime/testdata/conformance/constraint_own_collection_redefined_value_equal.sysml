// A collection the constraint itself declares holds what its subsetters hold
// (KerML 1.1 7.3.4.4): the value the check binds, not the default it replaces.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Base {
        ref samples : Integer[0..*];
        in sample : Integer[0..1] subsets samples default = 1;
    }
    constraint def Check :> Base { in :>> sample = 5; samples == 5 }
    part def A {
        assert constraint check : Check;
    }
}
