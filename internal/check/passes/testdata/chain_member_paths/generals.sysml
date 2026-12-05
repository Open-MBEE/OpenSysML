package P {
    part def P2;
    part def BLO { ref source : P2; }
    part def BC :> BLO { ref source : P2 :>> BLO::source; }
    part def Cn :> BC { ref e1 : P2 :>> BC::source; }
    part def Top;
    part blos : BLO;
    part bcs : Top :> blos;
    part def BLO2 { ref s0 : P2; }
    part def BC2 :> BLO2 { ref s1 : P2 :>> s0; }
    part def Cn2 :> BC2 { ref e : P2 :>> s1; }
    part blos2 : BLO2;
    connection def Cn1 { end e1 : P2; end e2 : P2; }
    part p2 : P2;
    part p3 : P2;
    part def Owner {
        part cn : Cn :> bcs;
        part cnp : Cn;
        part cn2 : Cn2 :> blos2;
        part cn3 : Cn2;
        connection cn4 : Cn1;
        connection cn5 : Cn1 :> Connections::binaryConnections;
        connection cn6 :> Connections::binaryConnections;
        connection cn7 : Cn1 { end :>> e1; end :>> e2; }
        ref q01 = cn.source;
        ref q02 = cnp.source;
        ref q03 = new Cn().source;
        ref q04 = cn2.s0;
        ref q05 = cn3.s0;
        ref q06 = new Cn2().s0;
        ref q07 = cn4.source;
        ref q08 = cn5.source;
        ref q09 = cn6.source;
        ref q10 = cn7.source;
        ref q11 = cn2.s1;
    }
}
