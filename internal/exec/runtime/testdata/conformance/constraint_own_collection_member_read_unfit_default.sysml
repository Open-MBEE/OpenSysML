// A `default` giving values its feature cannot hold, over an input nothing binds: the declaration
// contradicts itself whether or not the default applies, so the read is an error, as in the checker.
package test {
    private import ScalarValues::*;
    private import SequenceFunctions::size;

    calc def Two { return : Integer[0..*] = (1, 2); }

    part def P {
        attribute many : Integer[0..*] = (1, 2);
        attribute text : ScalarValue = "s";
        constraint over {
            ref xs : Integer[1] default = many;
            in a : Integer[0..1] subsets xs;
            true
        }
        constraint computed {
            ref xs : Integer[1] default = Two();
            in a : Integer[0..1] subsets xs;
            true
        }
        constraint under {
            ref xs : Integer[0..*];
            ref mid : Integer[1] subsets xs default = many;
            in a : Integer[0..1] subsets mid;
            true
        }
        constraint typed {
            ref xs : Integer[1] default = text;
            in a : Integer[0..1] subsets xs;
            true
        }
        constraint replaced {
            ref xs : Integer[1] default = many;
            in a : Integer[0..1] subsets xs = 5;
            true
        }
        attribute overHolds : Boolean = size(over.xs) == 1;
        attribute computedHolds : Boolean = size(computed.xs) == 1;
        attribute underHolds : Boolean = size(under.xs) == 1;
        attribute typedHolds : Boolean = size(typed.xs) == 1;
        attribute replacedHolds : Boolean = size(replaced.xs) == 1;
    }
    part p : P;
}
