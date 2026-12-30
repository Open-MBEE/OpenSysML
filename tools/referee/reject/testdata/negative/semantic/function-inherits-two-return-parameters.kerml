// Invalid: A function has exactly one return parameter, owned or inherited (KerML 8.3.4.7.4 Function; pilot validateFunctionResultParameterMembership).
package FunctionInheritsTwoReturnParameters {
    function F { return r; }
    function H { return s; }
    function G specializes F, H;
}
