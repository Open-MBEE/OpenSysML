package test {
    part def Example {
        part items : Parts::Part [*] = source;
        part selected :> items default null;
        part source [1] :> items :> selected;
        attribute held : ScalarValues::Integer = SequenceFunctions::size(selected);
        attribute includesSource : ScalarValues::Boolean = selected->SequenceFunctions::includes(source);
        assert constraint check { selected->SequenceFunctions::includes(source) }
    }
    part example : Example;
}
