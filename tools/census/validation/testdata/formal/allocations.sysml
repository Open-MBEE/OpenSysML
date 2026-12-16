package A {
    part def Logical;
    part def Physical;
    part logical : Logical;
    part physical : Physical;
    allocation def AD {
        end l : Logical;
        end p : Physical;
        allocation nested : AD allocate logical to physical;
    }
    rendering def RD {
        rendering inner : RD;
    }
}
