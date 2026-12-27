// A `for` loop whose variable is named as the collection it iterates over evaluates the collection
// before the variable is bound, so it iterates over the feature declared outside the loop.
package test {
    private import ScalarValues::*;
    attribute xs : Integer [*] = (1, 2, 3);
    action a {
        out attribute total : Integer := 0;
        for xs in xs {
            assign total := total + xs;
        }
    }
}
