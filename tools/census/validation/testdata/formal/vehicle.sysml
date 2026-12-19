package M {
    private import ScalarValues::*;
    attribute def Sig { attribute x : Integer; }
    part def Ctl { port p; }
    item def Fuel;
    part def Tank { item fuel : Fuel; out item fuelOut : Fuel; in item fuelIn : Fuel; }
    requirement def R { subject s : Tank; require constraint { true } }
    part vehicle {
        attribute n : Integer = 3;
        attribute s : String = "a";
        attribute b : Boolean = true;
        attribute r : Real = 1.5;
        attribute inf = *;
        attribute nul = null;
        attribute idx = (1,2,3)#(2);
        part t1 : Tank;
        part t2 : Tank;
        flow of Fuel from t1.fuelOut to t2.fuelIn;
        succession flow sf of Fuel from t2.fuelOut to t1.fuelIn;
        connect t1 to t2;
        item it { item sub; }
        individual part def Ind;
        snapshot snap; timeslice ts;
        event occurrence ev;
        metadata def MD; @MD;
        attribute mta = t1.metadata;
        state sm {
            entry action e1; do action d1; exit action x1;
            state a; state b2 { state inner; }
            transition first a accept Sig if b do action eff then b2;
            state par parallel { state p1; state p2; }
        }
        action act {
            in x : Integer; out y : Integer;
            attribute v : Integer := 0;
            action a1 { action a11; }
            first start; then fork fk; then a1; then a2; first a1 then jn; first a2 then jn;
            action a2;
            join jn; then decide dc; if x > 1 then m1; else m1;
            merge m1;
            then assign v := x + 1;
            then action snd send new Sig(1) via vehicle.t1 to vehicle.t2;
            then action acc accept s1 : Sig via vehicle.t1;

            then if x > 0 { action th; } else { action el; }
            then while v < 3 { assign v := v + 1; } until v > 5;
            then for i in (1,2,3) { action body; }
            then action term terminate a1;
            then done;
        }
        assert constraint ac { n > 0 }
        requirement rq : R;
        satisfy rq by t1;
        calc c { in q : Integer; q * 2 }
        view vw { expose M::*; }
        viewpoint vp { frame concern cn; }
    }
}
