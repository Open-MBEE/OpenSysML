// An attribute given plain data states no structured value, so validating its
// owner does not read it: a range past the walk's limit, arithmetic over an
// unset scalar, a tuple, null, or a conditional, index or call over them, under
// no type or under Base's general ones.
package test {
    private import ScalarValues::*;

    calc def Next {
        in n : Integer;
        return : Integer = n + 1;
    }

    part example {
        attribute scale : Integer = 3;
        attribute unset : Integer;
        attribute span[*] = 1..15000;
        attribute dataSpan : Base::DataValue[*] = 1..15000;
        attribute scalarSpan : ScalarValue[*] = 1..15000;
        attribute anySpan : Base::Anything[*] = 1..15000;
        attribute sum = unset + 1;
        attribute dataSum : Base::DataValue = unset + 1;
        attribute scalarSum : ScalarValue = unset + 1;
        attribute range = 1..5000;
        attribute few = (1, 2, 3);
        attribute nothing = null;
        attribute picked = if scale > 0 ? unset + 1 else 2;
        attribute anyPicked : Base::Anything = unset ?? unset + 1;
        attribute indexed = (unset, 2, 3)#(1);
        attribute last = (1, 2, unset)->SequenceFunctions::last();
        attribute joined[*] = SequenceFunctions::union(1..15000, unset);
        attribute next = Next(unset);
        attribute copied = sum;
        assert constraint rootRule { scale > 0 }
    }
}
