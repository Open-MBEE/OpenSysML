package L {
    item def Fuel;
    item ext : Fuel;
    item spare : Fuel;
    flow def Carry { end a; end b; ref item cargo : Fuel; ref item coolant : Fuel; ref item payload; }
}
