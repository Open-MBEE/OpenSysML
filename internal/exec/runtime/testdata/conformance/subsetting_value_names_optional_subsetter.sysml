// A feature whose value names an optional feature subsetting it holds what the value states
// without it: the optional subsetter makes no object of its own and draws none from the value
// naming it (KerML 1.1 §7.3.4.4), so both hold nothing, whichever is read first.
package test {
    part def Node;
    part def Holder {
        part pool : Node [*] = s;
        part s [0..1] subsets pool;
    }
    part holder : Holder;
}
