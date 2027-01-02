package StateAcceptShortNamedPayloadGuard {
    private import ScalarValues::*;

    attribute def Warning :> Integer;

    state Monitor {
        attribute level : Integer = 0;

        entry; then start;
        state start;
        state idle;
        state alerting;

        succession first start then idle;

        // The accept names its payload by a short name alone, and the transition's guard reads the
        // value the received occurrence carries under it before its effect does.
        transition first idle
            accept <w> : Warning if w > 2
            do assign level := w
            then alerting;

        transition first alerting then done;
    }
}
