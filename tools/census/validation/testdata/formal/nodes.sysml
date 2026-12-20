package B {
    private import ScalarValues::*;
    attribute def Sig;
    part def Tank;
    part target : Tank;
    part host {
        attribute v : Integer := 0;
        action other;
        state st {
            entry assign v := 1;
            do send new Sig() to target;
            exit terminate other;
        }
        state st2 {
            entry for i in (1,2,3) { action body; }
            do while v < 3 { action wbody; }
        }
        action ctl {
            action a; action b; action c;
            first start; then fork fk; then a; then b;
            first a then jn; first b then jn; join jn;
            then decide d;
            if v > 1 then a; else b;
            first a then m; first b then m;
            merge m; then c;
        }
        metadata def MD;
        @MD;
        attribute lit = 1.5;
        attribute bl = true;
        attribute bexp = v > 1 and v < 3;
        calc cc { in q : Integer; q * 2 }
        calc def CD { in q : Integer; q + 1 }
        part t1 : Tank { out item o; in item i; }
        part t2 : Tank { out item o; in item i; }
        flow t1.o to t2.i;
        succession flow t2.o to t1.i;
        message msg of Sig;
    }
}
