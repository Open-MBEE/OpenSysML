// A structured attribute value an object owns is an object the validation
// reaches: the asserted constraints of its attribute definition, and those of
// a structured value nested in it, are checked on it and named by its path. A
// scalar attribute holds no object, so it adds no verdict.
package test {
    private import ScalarValues::Integer;

    attribute def Limits {
        attribute floor : Integer = 1;
        assert constraint floorPositive { floor > 0 }
    }

    attribute def Sample {
        attribute number : Integer = 0;
        attribute limits : Limits;
        assert constraint positive { number > 0 }
    }

    part example {
        attribute count : Integer = 3;
        attribute sample : Sample;
        attribute spares : Sample[2];
        assert constraint rootRule { count > 0 }
    }
}
