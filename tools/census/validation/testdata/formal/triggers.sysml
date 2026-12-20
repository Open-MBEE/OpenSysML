package Cx {
    private import ScalarValues::*;
    attribute def Sig;
    part def Tank;
    metadata def MD;
    metadata def Sem :> Metaobjects::SemanticMetadata { :>> baseType = base meta SysML::PartUsage; }
    part base;
    part target : Tank { @MD; metadata m2 : MD; }
    #Sem part tagged;
    action def AD {
        attribute v : Integer := 0;
        assign v := 1;
        send new Sig() to target;
        for i in (1,2,3) { }
        while v < 3 { }
        action o; terminate o;
        accept when v > 2;
        accept after 5 [SI::s];
        accept sg : Sig via target;
    }
    state def SD {
        state a; state b;
        transition t first a accept s : Sig via target if true do action eff then b;
    }
    requirement def R { subject s : Tank; }
    requirement r : R;
    satisfy r by target;
    satisfy requirement r2 : R by target;
}
