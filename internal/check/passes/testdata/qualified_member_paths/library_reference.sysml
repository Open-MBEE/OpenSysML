package P {
    part def V;
    part def L { part m; part k; }
    part lu : L;
    part def L2 :> L { part m2 :>> m; }
    calc def Ca1 { return r : ScalarValues::Integer = 1; }
    part def Owner {
        use case u3 { subject s3 : V; }
        use case u0;
        calc ca1 : Ca1;
        calc ca0;
        part x : L2 :> lu;
        ref q01 ::> UseCases::UseCase::subj;
        ref q02 ::> Cases::Case::subj;
        ref q03 ::> Performances::Evaluation::result;
        ref q04 ::> x::m;
        ref q05 ::> x::k;
        ref q06 ::> u0::subj;
        ref q07 ::> ca0::result;
        ref q08 ::> u3::obj;
        ref q09 ::> u3::start;
        ref q10 ::> lu::m;
        ref q11 ::> u3::subj;
        ref q12 ::> ca1::result;
        ref q13 ::> UseCases::useCases::subj;
    }
    ref p11 ::> Owner::u3::subj;
    ref p12 ::> Owner::u3::s3;
}
