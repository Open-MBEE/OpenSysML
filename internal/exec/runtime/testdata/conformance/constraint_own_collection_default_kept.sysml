// A default applies where the collection's subsetters hold nothing (KerML 1.1 7.4.11).
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*] default = (1, 2);
        in sample : Integer[0..1] subsets samples = null;
        size(samples) == 2
    }
}
