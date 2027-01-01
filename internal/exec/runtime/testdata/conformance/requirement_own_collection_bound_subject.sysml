// A requirement's own collection holds the subject that subsets it.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    part def P;
    part p : P;
    requirement def Check {
        ref things : P[0..*];
        subject s : P subsets things;
        require constraint { size(things) == 1 }
    }
    requirement check : Check { subject s = p; }
}
