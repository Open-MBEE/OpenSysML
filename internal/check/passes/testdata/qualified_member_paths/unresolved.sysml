package P {
    private import ScalarValues::*;
    part def V;
    use case def UD { subject s : V; }
    use case def UO { objective o { doc /* o */ } }
    case def CD { subject c : V; return r : Integer = 1; }
    calc def Ca1 { return r : Integer = 1; }
    part def A { part a; }
    part def B :> A { part b :>> a; }
    part def C :> B { part c :>> A::a; }
    part def Plain :> A;
    part def D :> B, Plain;
    part def Owner {
        use case u3 { subject s3 : V; }
        use case u4 { objective o4 { doc /* o */ } }
        use case u5 : UD { subject s5 :>> s; }
        calc ca1 : Ca1;
        part w : C;
        part d : D;
        ref q01 :> u3::subj;
        ref q02 :> u4::obj;
        ref q03 :> u5::subj;
        ref q04 :> u5::s;
        ref q05 :> ca1::result;
        ref q06 :> ca1::r;
        ref q07 :> w::b;
        ref q08 :> w::a;
        ref q09 :> d::a;
        ref q10 :> UD::subj;
        ref q11 :> UD::s;
        ref q12 :> CD::result;
        ref q13 :> Ca1::result;
        ref q14 :> C::b;
        ref q15 :> C::a;
        ref q16 :> D::a;
        ref q17 :> u3::s3;
        ref q18 :> u3.subj;
        ref q19 :> ca1.result;
        ref q20 :> d.a;
    }
}
