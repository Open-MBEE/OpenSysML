// A feature whose value names a feature subsetting it holds the object that subsetter
// makes, whichever is read first (KerML 1.1 §7.3.4.4): `components` holds the object of
// `myComponent`, `members` holds `x` and the object of `extra`, and `sel` draws the `y`
// that `chosen` holds.
package test {
    part def Node;
    part def MySystem {
        part components : Node [*] = myComponent;
        part myComponent [1] subsets components;
        part x : Node;
        part y : Node;
        part members : Node [*] = (x, extra);
        part extra [1] subsets members;
        part chosen : Node [*] = if sel == x ? x else y;
        part sel [1] subsets chosen;
    }
    part system : MySystem;
}
