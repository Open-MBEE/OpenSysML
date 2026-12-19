package X {
    item def Fuel;
    item ext : Fuel;
    item spare : Fuel;
    flow def Carry { end a; end b; ref item cargo : Fuel; ref item coolant : Fuel; ref item payload; }
}

package User {
    private import X::ext;
        private import X::spare;
    part def P {
        
        part a { out o; } part b { in i; }
        flow f of x redefines spare from a.o to b.i;
    }
}
