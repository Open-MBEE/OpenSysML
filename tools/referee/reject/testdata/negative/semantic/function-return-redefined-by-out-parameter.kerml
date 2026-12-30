// Invalid: A function has exactly one return parameter, and one redefined by an ordinary parameter is not inherited (KerML 8.3.4.7.4 Function; pilot validateFunctionResultParameterMembership).
package FunctionReturnRedefinedByOutParameter {
    function F { return r; }
    function G specializes F { out x redefines r; }
}
