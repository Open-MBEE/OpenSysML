// A constraint's own parameter or attribute is not an object the check is
// about: beside one, a feature the enclosing type's own features subset still
// reads bare as `this.<feature>` reads it.
package test {
    private import ScalarValues::Integer;
    private import SequenceFunctions::size;

    part def Rack {
        part upper;
        part lower;

        assert constraint counted {
            in n : Integer = 2;
            attribute m : Integer = 2;
            size(subparts) == n and size(this.subparts) == n
            and size(subitems) == m and size(this.subitems) == m
        }
    }
}
