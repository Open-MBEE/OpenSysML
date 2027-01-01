// A feature subsetting a collection along two paths adds its value once.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    constraint def Check {
        ref samples : Integer[0..*] nonunique;
        ref left : Integer[0..*] nonunique subsets samples;
        ref right : Integer[0..*] nonunique subsets samples;
        in a : Integer subsets left, right = 5;
        size(samples) == 1
    }
}
