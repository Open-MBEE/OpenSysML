package test {
    private import ScalarValues::Integer;

    part def Device {
        attribute number : Integer default = 0;
        ref peer : Device[0..1];
        assert constraint positive { number > 0 }
    }

    part alpha : Device {
        ref :>> peer = beta;
    }
    part beta : Device {
        attribute :>> number = 2;
        ref :>> peer = alpha;
    }
    part gamma : Device;

    part example {
        ref device : Device = alpha;
        ref again : Device = beta;
        ref absent : Device[0..1];
        ref several : Device[*] = (beta, gamma);
        ref count : Integer = 3;
        ref untyped = 4;
        assert constraint rootRule { count > 0 }
    }
}
