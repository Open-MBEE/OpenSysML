// An attribute given plain data under no declared type — a range, a list of
// numbers, a sum — states no structured value: validating its
// owner does not read it, so the object is shown valid on its assertions alone.
package test {
    private import ScalarValues::Integer;

    part example {
        attribute scale : Integer = 3;
        attribute span = 1..5000;
        attribute few = (1, 2, 3);
        attribute sum = scale + 1;
        assert constraint rootRule { scale > 0 }
    }
}
