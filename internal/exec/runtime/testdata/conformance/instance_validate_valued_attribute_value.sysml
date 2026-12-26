// A structured value an attribute is given explicitly is an object the
// validation reaches like one the attribute holds of itself: a constructed
// value, a calculation's result, each element of a multi-valued attribute, a
// default, a value given by a redefinition, a value of a more specific type
// than the attribute states or of an attribute stating none or a general one,
// one a conditional chooses, and one nested in another structured value. A scalar value adds no verdict.
package test {
    private import ScalarValues::Integer;

    attribute def Sample {
        attribute number : Integer;
        assert constraint positive { number > 0 }
    }

    abstract attribute def Reading;
    attribute def Counted :> Reading {
        attribute count : Integer;
        assert constraint counted { count > 0 }
    }

    attribute def Batch {
        attribute lead : Sample = new Sample(-4);
    }

    calc def MakeSample {
        in n : Integer;
        return : Sample = new Sample(n);
    }

    part def Holder {
        attribute inherited : Sample;
    }

    part example : Holder {
        attribute scale : Integer = 3;
        attribute constructed : Sample = new Sample(-1);
        attribute computed : Sample = MakeSample(-2);
        attribute several : Sample[2] = (new Sample(1), new Sample(-3));
        attribute defaulted : Sample default = new Sample(-5);
        attribute :>> inherited = new Sample(-6);
        attribute general : Reading = new Counted(-7);
        attribute untyped = new Sample(-8);
        attribute anything : Base::Anything = new Sample(-9);
        attribute listed : Base::Anything[*] = (new Sample(4), new Sample(-10));
        attribute chosen = if scale > 0 ? new Sample(-11) else new Sample(5);
        attribute anyChosen : Base::Anything = if scale > 0 ? new Sample(-12) else new Sample(6);
        attribute fallback = null ?? new Sample(-13);
        attribute batch : Batch;
        attribute valuedBatch : Batch = new Batch();
        attribute sound : Sample = new Sample(2);
        assert constraint rootRule { scale > 0 }
    }
}
