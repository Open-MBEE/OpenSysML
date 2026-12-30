// Invalid: A return parameter has direction out (KerML 8.3.4.6.4 ParameterMembership, 8.3.4.7.8 ReturnParameterMembership; pilot validateParameterMembershipDirection).
package CalcReturnParameterInout {
    calc def C { return inout s; }
}
