// A member read of a check whose input nothing binds: the input may hold a value or none, so the
// collection holds that value or its default (KerML 1.1 7.4.11), and its size where both agree.
// A default that may not apply and cannot be evaluated does not fail the read.
package test {
    private import ScalarValues::*;
    private import SequenceFunctions::size;

    part def P {
        attribute n : Integer;
        constraint none { ref xs : Integer[0..*] default = 9; in a : Integer[0] subsets xs; true }
        constraint one { ref xs : Integer[0..*] default = 9; in a : Integer[0..1] subsets xs; true }
        constraint two { ref xs : Integer[0..*] default = (1, 2); in a : Integer[0..1] subsets xs; true }
        constraint upToN { ref xs : Integer[0..*] default = 9; in a : Integer[0..n] subsets xs; true }
        constraint below {
            ref xs : Integer[0..*];
            ref mid : Integer[0..*] subsets xs default = 9;
            in a : Integer[0..1] subsets mid;
            true
        }
        attribute zero : Integer = 0;
        constraint computed { ref xs : Integer[0..*] default = zero + 1; in a : Integer[0..1] subsets xs; true }
        constraint unread { ref xs : Rational[0..*] default = 1 / zero; in a : Rational[0..1] subsets xs; true }
        attribute noneValue : Integer[0..*] = none.xs;
        attribute oneValue : Integer[0..*] = one.xs;
        attribute oneSize : Integer = size(one.xs);
        attribute twoSize : Integer = size(two.xs);
        attribute twoValue : Integer[0..*] = two.xs;
        attribute upToNSize : Integer = size(upToN.xs);
        attribute belowSize : Integer = size(below.xs);
        attribute computedSize : Integer = size(computed.xs);
        attribute unreadSize : Integer = size(unread.xs);
        attribute unreadValue : Rational[0..*] = unread.xs;
    }
    part p : P;
}
