// Census: validateFunctionResultParameterMembership
// Expect: error: Only one (owned or inherited) return parameter is allowed
package P { function F { return r; } function H { return s; } function G :> F, H; }
