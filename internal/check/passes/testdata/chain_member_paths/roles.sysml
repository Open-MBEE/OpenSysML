package P {
    private import ScalarValues::*;
    part def V;
    use case def UD { subject s : V; }
    use case def UO { objective o { doc /* o */ } }
    requirement def RD { subject x : V; }
    case def CD { subject c : V; return r : Integer = 1; }
    verification def VD { subject v : V; }
    analysis def AD { subject a : V; }
    calc def KD { in p : Integer; return r : Integer = 1; }
    action def ActD { in p : Integer; }
    part def Owner {
        use case u3 { subject s3 : V; }
        use case u4 { objective o4 { doc /* o */ } }
        use case u5 : UD { subject s5 :>> s; }
        use case u6 : UD { subject :>> s; }
        requirement r3 { subject x3 : V; }
        case c3 { subject cs : V; return cr : Integer = 1; }
        verification v3 { subject vs : V; }
        analysis a3 { subject as1 : V; }
        calc k3 { in kp : Integer; return kr : Integer = 1; }
        ref q01 = u3.subj;
        ref q02 = u4.obj;
        ref q03 = u5.subj;
        ref q04 = u5.s;
        ref q05 = u6.subj;
        ref q06 = r3.subj;
        ref q07 = c3.subj;
        ref q08 = c3.result;
        ref q09 = v3.subj;
        ref q10 = a3.subj;
        ref q11 = k3.result;
        ref q12 = new UD().subj;
        ref q13 = new RD().subj;
        ref q14 = new CD().subj;
        ref q15 = new CD().result;
        ref q16 = new UO().obj;
        ref q17 = u3.s3;
        ref q18 = new VD().subj;
        ref q19 = new AD().subj;
    }
}
