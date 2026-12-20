package test {
    private import ScalarValues::*;
    item def Sample;
    // A parameter an assignment's body declares is a feature its steps may read:
    // it is no step of the body and no result of the enclosing action.
    action counter {
        attribute a : Integer := 0;
        attribute b : Integer := 0;
        attribute c : Integer := 0;
        attribute d : Integer := 0;
        attribute e : Integer := 0;
        attribute x : Integer := 0;
        attribute y : Integer := 0;
        attribute other : Integer := 0;
        assign a := 1 { out attribute result : Integer = 7; }
        then assign b := 2 { in item sample : Sample; }
        then assign c := d + 1 { in p : Integer = 5; out attribute q : Integer = 7; assign d := p + q; }
        then action named assign e := 4 { in item sample : Sample; out r : Integer; }
        then assign x := other + 1 { out q; assign other := 2; }
        then assign y := other + 1 { out q : Integer; out attribute u; inout v : Integer; assign other := 5; }
    }
}
