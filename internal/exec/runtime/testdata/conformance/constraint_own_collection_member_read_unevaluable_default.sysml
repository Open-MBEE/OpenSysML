// A subsetter's default that cannot be evaluated, over an input nothing binds: the input may hold a
// value, so the default may not apply and fails no read (KerML 1.1 7.3.4.4, 7.4.11). One that can be
// evaluated leaves the same read undetermined: xs holds the value of a or 7.0, and its own default never.
package test {
    private import ScalarValues::*;
    private import SequenceFunctions::size;

    part def P {
        constraint under {
            ref xs : Real[0..*] default = 9.0;
            ref mid : Real[0..*] subsets xs default = 1.0 / 0.0;
            in a : Real[0..1] subsets mid;
            true
        }
        constraint valid {
            ref xs : Real[0..*] default = 9.0;
            ref mid : Real[0..*] subsets xs default = 7.0;
            in a : Real[0..1] subsets mid;
            true
        }
        constraint single {
            ref xs : Real[0..*] default = 9.0;
            ref mid : Real[1] subsets xs default = 1.0 / 0.0;
            in a : Real[0..1] subsets mid;
            true
        }
        constraint one {
            ref xs : Real[1] default = 1.0 / 0.0;
            in a : Real[0..1] subsets xs;
            true
        }
        constraint above {
            ref xs : Real[1];
            ref mid : Real[0..1] subsets xs default = 1.0 / 0.0;
            in a : Real[0..1] subsets mid;
            true
        }
        constraint unstated {
            ref xs : Real[0..*] default = 9.0;
            ref mid : Real subsets xs default = 1.0 / 0.0;
            in a : Real[0..1] subsets mid;
            true
        }
        constraint beside {
            ref xs : Real[0..*];
            ref mid : Real[0..*] subsets xs default = 1.0 / 0.0;
            in a : Real[0..1] subsets mid;
            in b : Real subsets xs = 5.0;
            true
        }
        attribute underValue : Real[0..*] = under.xs;
        attribute underHolds : Boolean = under.xs == 9.0;
        attribute validValue : Real[0..*] = valid.xs;
        attribute validHolds : Boolean = valid.xs == 9.0;
        attribute singleSize : Integer = size(single.xs);
        attribute oneSize : Integer[0..*] = size(one.xs);
        attribute oneHolds : Boolean = size(one.xs) == 1;
        attribute aboveHolds : Boolean = size(above.xs) == 1;
        attribute unstatedValue : Real[0..*] = unstated.xs;
        attribute besideValue : Real[0..*] = beside.xs;
        attribute besideHolds : Boolean = size(beside.xs) >= 1;
    }
    part p : P;
}
