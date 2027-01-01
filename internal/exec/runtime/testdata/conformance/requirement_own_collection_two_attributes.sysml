// A requirement's own collection holds what its attributes subsetting it hold.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    requirement def Check {
        ref samples : Integer[0..*];
        attribute a : Integer subsets samples = 5;
        attribute b : Integer subsets samples = 6;
        require constraint { size(samples) == 2 }
    }
}
