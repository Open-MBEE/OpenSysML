// A subsetter and the feature redefining it under a new name are one feature.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Base {
        ref samples : Integer[0..*] nonunique;
        in sample : Integer subsets samples default = 1;
    }
    constraint def Check :> Base { in renamed :>> sample = 5; samples == 5 }
}
