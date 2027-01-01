// An optional subsetter without a value holds none, so the default of what it subsets applies (KerML 1.1 7.4.11).
package test {
    private import ScalarValues::Integer;

    constraint def Check {
        ref samples : Integer[0..*];
        ref some : Integer[0..*] subsets samples default = 9;
        attribute sample : Integer[0..1] subsets some;
        samples == 9
    }
}
