package StateAcceptBothNamesPayload {
    private import ScalarValues::*;

    attribute def Warning :> Integer;

    state Monitor {
        attribute level : Integer = 0;

        entry; then start;
        state start;
        state idle;
        state alerting;

        succession first start then idle;

        // The accept gives its payload a short name and a name, and the value the received
        // occurrence carries is readable by the transition's effect under either.
        transition first idle
            accept <w> ww : Warning
            do assign level := w + ww
            then alerting;

        transition first alerting then done;
    }
}
