package Ctl {
    private import ScalarValues::*;
    action def AD {
        attribute v : Integer := 0;
        assign v := 1;
        if v < 2 { assign v := 2; } else { assign v := 3; }
        for i in (1,2,3) { }
        while v < 3 { } until v > 5;
        part holder { attribute w : Integer; }
        assign holder.w := 4;
        action sub;
        terminate sub;
    }
}
