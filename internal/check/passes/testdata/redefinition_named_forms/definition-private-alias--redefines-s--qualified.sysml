package X {
    item def Fuel;
    item ext : Fuel;
    item spare : Fuel;
    flow def Carry { end a; end b; ref item cargo : Fuel; ref item coolant : Fuel; ref item payload; }
}

package User {
    
    part def P {
        private alias e for X::ext;
        private alias s for X::spare;
        part a { out o; } part b { in i; }
        flow f of x redefines X::spare from a.o to b.i;
    }
}
