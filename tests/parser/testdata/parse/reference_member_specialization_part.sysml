package ReferenceMemberSpecializationPart {
    use case def U;
    action def A;
    state def S;
    constraint def C;
    occurrence def O;
    rendering def R;
    use case b : U;
    use case n :> b;
    action a0 : A;
    state s0 : S;
    constraint c0 : C;
    occurrence o0 : O;
    rendering r0 : R;
    concern k0;

    part base {
        include b;
        perform a0;
        exhibit s0;
    }

    part site :> base {
        include n :>> b;
        include n : U;
        include n :> b [0..1] { }
        include n [1] redefines b = b;
        perform a0 : A [0..1] :> a0;
        perform a0 :>> a0 [1] ordered;
        exhibit s0 : S [0..1];
        exhibit s0 :>> s0 [1];
        assert c0 : C;
        assert c0 : C [1];
        assert ReferenceMemberSpecializationPart::c0 : C;
        assert c0 subsets c0 { }
        assert not c0 :>> c0 [1] { }
        event o0 : O [1] :> o0;
    }

    view v {
        render r0 : R [1];
    }

    requirement q {
        frame k0 :> k0 [1];
    }

    constraint guarded {
        assert c0 : C;
        assert not ReferenceMemberSpecializationPart::c0 [1] :> c0;
        assert c0;
        assert c0 ordered : C;
        assert not c0 nonunique;
        assert c0 nonunique : C;
        assert c0 ordered;
    }

    calc measured {
        in x : C;
        assert c0 : C;
        assert c0 : C ordered nonunique;
        assert c0 ordered : C;
        assert c0 nonunique : C;
        assert c0 ordered;
        1
    }
}
