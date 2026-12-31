// A subsetter shared by two paths gives each its value, so neither path's default applies (KerML 1.1 7.4.11).
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*] nonunique;
        ref left : Integer[0..*] nonunique subsets samples default = 1;
        ref right : Integer[0..*] nonunique subsets samples default = 2;
        in a : Integer subsets left, right = 5;
        size(samples) == 1 and samples == 5
    }
}
