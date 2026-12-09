package K {
    private import ScalarValues::*;
    class C { composite feature sub : C; portion feature por : C; composite step st : Bh; }
    struct S { composite feature so : S; composite step own : Bh; feature m : Integer [1..n]; feature n : Integer; }
    behavior Bh { composite step inner : Bh; step enc : Bh; }
    assoc Link { end feature a : C; end feature b : C; }
    assoc Sub specializes Link { end feature a1 : C redefines a; end feature b1 : C redefines b; }
    assoc struct LS { end [1] feature x : S; end [0..*] feature y : S; }
    assoc struct LS2 specializes LS { end [1] feature x2 : S redefines x; end [0..1] feature y2 : S redefines y; }
    assoc struct Tri { end feature p : S; end feature q : S; end feature r : S; }
    feature s1 : S; feature s2 : S; feature s3 : S;
    connector cb : LS from s1 to s2;
    connector ct : Tri (s1, s2, s3);
    feature c1 : C { out feature o : Integer; in feature i : Integer; }
    feature c2 : C { out feature o : Integer; in feature i : Integer; }
    flow fl of Integer from c1.o to c2.i;
    flow bare;
    succession flow sf of Integer from c2.o to c1.i;
    function F { in x : Integer; return : Integer; x + 1 }
    predicate P { in x : Integer; x > 0 }
    bool bx { true }
    expr ex : F { 1 }
    feature lit = 1;
    feature inv = Bh();
    metaclass MC;
    metadata md : MC about C;
    feature annotated { @MC; }
    metaclass Sem specializes Metaobjects::SemanticMetadata { :>> baseType = s1 meta KerML::Feature; }
    feature tagged { @Sem; }
}
