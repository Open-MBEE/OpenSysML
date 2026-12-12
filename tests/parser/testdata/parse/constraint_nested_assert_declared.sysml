package P {
    constraint def C { true }
    constraint outer {
        assert constraint typed : C { true }
        assert not constraint <s1> long { false }
        assert constraint <s2> { true }
        assert constraint sub :> typed;
        assert constraint { true }
    }
}
