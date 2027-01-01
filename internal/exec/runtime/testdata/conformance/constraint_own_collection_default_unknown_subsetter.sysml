// A default does not stand in for a value a subsetter must have but the model does not state (KerML 1.1 7.4.11).
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*] default = (1, 2);
        attribute sample : Integer subsets samples;
        size(samples) == 2
    }
}
