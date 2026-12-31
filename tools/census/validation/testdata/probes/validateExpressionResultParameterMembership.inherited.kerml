// Census: validateExpressionResultParameterMembership
// Expect: error: Only one (owned or inherited) return parameter is allowed
package P { function F { return r; } function H { return s; } expr e : F, H; }
