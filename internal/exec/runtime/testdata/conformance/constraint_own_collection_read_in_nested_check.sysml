// A nested check reading its enclosing check's collection gathers the enclosing subsetters, not its own of that name.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Outer {
        ref samples : Integer[0..*];
        in sample : Integer subsets samples = 5;
        assert constraint inner { in sample : Integer = 7; samples == 5 }
    }
}
