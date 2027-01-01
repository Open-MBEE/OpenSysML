// A unique collection holds a value two of its subsetters share once.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*];
        in a : Integer subsets samples = 5;
        in b : Integer subsets samples = 5;
        size(samples) == 1
    }
}
