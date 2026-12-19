package P {
    private import ScalarValues::*;
    calc def Ca1 { return r : Integer = 1; }
    calc def Ca7 :> Ca1 { return s :>> r; }
    calc def Ca8 :> Ca1 { return t : Integer; }
    part def Owner {
        calc ca6 : Ca1 { return s : Integer; }
        calc ca7 : Ca7;
        calc ca8 : Ca8;
        calc ca9 :> ca6;
        calc caA :> ca6 { return v : Integer; }
        action ac1 { calc inner : Ca1; }
        attribute a1 = ca6.result;
        attribute a2 = ca6.r;
        attribute a3 = ca7.result;
        attribute a4 = ca7.r;
        attribute a5 = ca8.result;
        attribute a6 = ca8.r;
        attribute a7 = ca9.result;
        attribute a8 = ca9.s;
        attribute a9 = caA.result;
        attribute b1 = caA.s;
        attribute b2 = ac1.inner.result;
        attribute b3 = new Ca7().result;
        attribute b4 = new Ca7().r;
    }
}
