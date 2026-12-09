package A {
    private import ScalarValues::*;
    attribute def Sig;
    part def Tank;
    part target : Tank;
    attribute v : Integer := 0;
    state st {
        entry accept s : Sig;
        do send new Sig() to target;
        exit assign v := 1;
    }
    action flow1 {
        action a; action b; action c;
        first start; then decide d;
        if v > 1 then a; else b;
        first a then m; first b then m;
        merge m; then c;
        succession s1 first a if v > 0 then c;
    }
    view def VD { viewpoint vp; }
    view vw { viewpoint vp2; }
    part p { metadata def MD; @MD; }
    metadata def MD2;
    part q { @MD2; }
}
