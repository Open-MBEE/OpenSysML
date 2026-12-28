// Nothing below `selected` holds a value, and `abstract` makes no object of its
// own: its values are those of `combined`, which is bound to them. The model
// determines neither, so the assertion reading them is undecided, not passed.
package test {
    part def Example {
        derived abstract part combined : Parts::Part [*] = selected;
        abstract part selected :> combined;
        assert constraint check { selected != null }
    }
}
