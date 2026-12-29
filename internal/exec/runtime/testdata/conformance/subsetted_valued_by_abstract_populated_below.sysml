// `child` is required and subsets `selected`, so its one object is a value of
// `selected`, and `combined` is bound to those values: neither is empty, whichever
// is read first. `abstract` makes no object of `selected`'s own, and none is needed.
package test {
    part def Example {
        derived abstract part combined : Parts::Part [*] = selected;
        abstract part selected :> combined;
        part child [1] :> selected;
        assert constraint check { selected != null }
    }
}
