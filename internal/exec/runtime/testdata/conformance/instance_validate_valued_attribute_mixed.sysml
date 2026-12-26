// A structured value an attribute's value only may state, or states beside
// plain data, does not make the plain data it holds read as objects.
package test {
    private import ScalarValues::Integer;

    attribute def Sample {
        attribute number : Integer;
        assert constraint positive { number > 0 }
    }

    calc def MakeRange {
        in s : Sample;
        return[*] = 1..15000;
    }

    part example {
        attribute scale : Integer = 3;
        attribute unset : Integer;
        attribute picked[*] = if scale < 0 ? new Sample(1) else 1..9000;
        attribute fallback[*] = (1..9000) ?? new Sample(1);
        attribute unread = if scale < 0 ? new Sample(1) else unset + 1;
        attribute ranged[*] = MakeRange(new Sample(1));
        attribute mixed[*] = (new Sample(1), 1..9000);
        attribute chosen = if scale > 0 ? new Sample(2) else unset + 1;
        assert constraint rootRule { scale > 0 }
    }
}
