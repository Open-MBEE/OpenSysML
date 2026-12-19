// A redefined feature is not a member, under its name, of the type owning the redefinition or of
// what specializes it (KerML 1.0 §7.3.4.5, §8.3.3.1.10 removeRedefinedFeatures): a chain reading
// the removed name is unresolved on the evaluator as it is for the static read (`bus.own`,
// `bus.mass`), while the redefining name and a name an unnamed redefinition takes (`objective { … }`
// as `obj`) read the one value, and a namesake inherited along another path (`A2::a` beside
// `b :>> A1::a`) keeps the name. A chain also reads a name another general passes on, as the pilot
// resolves it: `u.subj` and `named.obj` through the library's `useCases`, with the redefining
// role's value.
package test {
    private import ScalarValues::*;
    private import SequenceFunctions::size;

    part def Comp { attribute mass : Real = 0.0; }
    part def Sys :> Comp { attribute own :>> mass = 1.5; }
    part def Bus :> Sys { attribute dry :>> own = 4.0; }
    part bus : Bus { attribute :>> dry = 7.0; }
    part def A1 { attribute a : Real default = 1.0; }
    part def A2 { attribute a : Real default = 2.0; }
    part def Both :> A1, A2 { attribute b :>> A1::a = 3.0; }
    part both : Both;

    use case def U {
        subject s : Integer = 3;
        objective { doc /* o */ }
    }
    use case u : U;
    use case def Named {
        subject s : Integer = 5;
        objective o { doc /* o */ }
    }
    use case named : Named;

    part reader {
        attribute busDry : Real = bus.dry;
        attribute busOwn : Real = bus.own;
        attribute busMass : Real = bus.mass;
        attribute survivingNamesake : Boolean = both.a->size() == 1;
        attribute subjectName : Integer = u.s;
        attribute subjectRole : Integer = u.subj;
        attribute subjectCount : Integer = u.s->size();
        attribute objectiveRole : Boolean = u.obj->size() == 1;
        attribute namedSubjectRole : Integer = named.subj;
        attribute namedObjectiveRole : Boolean = named.obj->size() == 1;
        attribute namedObjective : Boolean = named.o->size() == 1;
    }
}
