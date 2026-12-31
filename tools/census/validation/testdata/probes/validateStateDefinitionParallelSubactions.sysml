// Census: validateStateDefinitionParallelSubactions
// Expect: error: A parallel state cannot have transitions to or from its substates.
package P { state def S parallel { state a; state b; transition first a then b; } }
