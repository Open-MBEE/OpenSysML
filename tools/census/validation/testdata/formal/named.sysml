package E {
    private import ScalarValues::*;
    attribute def Sig;
    part def Tank;
    part target : Tank;
    part host {
        attribute v : Integer := 0;
        action o;
        action asg assign v := 1;
        action snd send new Sig() to target;
        action lp for i in (1,2,3) { }
        action wl while v < 3 { }
        action tm terminate o;
    }
    action def Ctl {
        attribute v : Integer := 0;
        action a; action b; action c;
        first a then d;
        decide d;
        if v > 1 then b;
        else c;
        first b then m; first c then m;
        merge m;
    }
    state def SD {
        state a; state b;
        transition t first a accept s : Sig if true do action eff then b;
    }
    requirement def R { subject s : Tank; }
    part p2 : Tank { satisfy requirement rq : R; }
}
