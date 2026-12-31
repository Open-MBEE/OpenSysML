// Invalid: An expression has exactly one return parameter, owned or inherited (KerML 8.3.4.7.3 Expression; pilot validateExpressionResultParameterMembership).
package ExprInheritsTwoReturnParameters {
    function F { return r; }
    function H { return s; }
    expr e : F, H;
}
