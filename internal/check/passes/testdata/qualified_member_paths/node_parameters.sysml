package P {
    private import ScalarValues::*;
    action def Base {
        attribute count : Integer := 0;
        action nested;
        action assignCount assign count := count + 1;
        action whileAct while count < 5 { assign count := count + 1; }
        action termAct terminate nested;
        action bare terminate;
        ref q1 :> assignCount::target;
        ref q2 :> termAct::terminatedOccurrence;
        ref q3 :> bare::terminatedOccurrence;
        ref q4 :> whileAct::body;
        ref q5 :> assignCount.target;
        ref q6 :> termAct.terminatedOccurrence;
        ref q7 :> whileAct.body;
        ref q8 :> bare.terminatedOccurrence;
    }
}
