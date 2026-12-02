// A feature whose value names an optional feature subsetting it is a cycle: the optional
// subsetter makes no object of its own, so it can only draw from the feature its value is
// being evaluated for (KerML 1.1 §7.3.4.4). Every read of either reports it.
package test {
    part def Node;
    part def Holder {
        part pool : Node [*] = s;
        part s [0..1] subsets pool;
    }
    part holder : Holder;
}
