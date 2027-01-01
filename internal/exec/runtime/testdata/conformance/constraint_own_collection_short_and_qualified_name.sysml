// A collection holds what its subsetters hold by whichever of its names it is read.
package test {
    private import ScalarValues::Integer;

    constraint def Check {
        ref <xs> samples : Integer[0..*];
        in sample : Integer subsets samples = 5;
        xs == 5 and samples == 5 and Check::samples == 5
    }
}
