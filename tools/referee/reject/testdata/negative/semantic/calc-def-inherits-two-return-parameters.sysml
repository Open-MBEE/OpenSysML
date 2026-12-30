// Invalid: A calculation definition has exactly one return parameter, owned or inherited (KerML 8.3.4.7.4 Function; pilot validateFunctionResultParameterMembership).
package CalcDefInheritsTwoReturnParameters {
    calc def F { return r; }
    calc def H { return s; }
    calc def G :> F, H;
}
