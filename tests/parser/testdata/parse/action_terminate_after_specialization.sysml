package TerminateAfterSpecialization {
    action def T;
    action def B {
        action base;
    }
    action def A :> B {
        ref action process : T;
        action n1 : T terminate;
        action n2[1] terminate;
        action n3[1] : T terminate;
        action n4[1] :> base terminate;
        action n5 : T[1] :> base terminate;
        action n6[1] ordered : T terminate process { doc /* ends the process */ }
    }
}
