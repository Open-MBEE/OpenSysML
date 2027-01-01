// A default applies only where no subsetter gives the collection a value (KerML 1.1 7.4.11).
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*] default = (1, 2);
        in sample : Integer subsets samples = 5;
        samples == 5
    }
}
