// A body parameter named as a subsetter does not stand in for it.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*];
        in sample : Integer subsets samples = 5;
        (1, 2)->ControlFunctions::forAll { in sample : Integer; samples == 5 }
    }
}
