package test {
    // A transition's effect is nothing, or the action `do` names with no keyword
    // (SysML.xtext EffectBehaviorUsage: EmptyActionUsage | PerformedActionUsage,
    // whose PerformActionUsageDeclaration has no `perform`): `do then active`
    // performs nothing and `do bump` performs bump as the transition fires, so
    // `counter` ends at 11 only if that effect ran.
    action def Bump {
        inout counter : Integer;

        first start;

        action bumping {
            assign counter := counter + 10;
        }

        done;

        succession first start then bumping;
        succession first bumping then done;
    }

    state TestTransitionEffectDeclared {
        attribute counter : Integer = 1;

        action bump : Bump;

        entry; then init;
        state init;
        state active;

        transition first init do then active;
        transition first active do bump then done;
    }
}
