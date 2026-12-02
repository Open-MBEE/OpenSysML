package BodyMemberNoKind {
    private import ControlFunctions::*;
    calc def F { in f; return : ScalarValues::Integer; }
    attribute y : ScalarValues::Integer;
    attribute xs : ScalarValues::Integer[*];
    attribute withBody = F({ a { attribute q = 1; attribute r = q; } 1 });
    attribute bare = F({ a; a });
    attribute valued = F({ a = 1; a });
    attribute subsetting = F({ a :> y { } a });
    attribute typed = F({ a : ScalarValues::Integer = 1; a });
    attribute typedDefault = F({ a : ScalarValues::Integer default 1; a });
    attribute typedSubsetting = F({ a : ScalarValues::Integer :> y; a });
    attribute ordering = F({ a[1..*] ordered nonunique; a });
    attribute shorthand = xs->collect { a : ScalarValues::Integer; a };
}
