// The same optional connection usage made present routes: a connection subsetting it
// contributes the one connector `link` holds (KerML 1.1 Beta 2 §7.4.12), whose ends join
// the operator's port to the system's, so the send arrives and is counted once.
package test {
    private import ScalarValues::*;
    private import SequenceFunctions::*;
    item def Ping;
    port def Wire { in item request : Ping; }
    part box {
        part system {
            port inp : Wire;
            exhibit state m {
                attribute heard : Integer = 0;
                entry; then waiting;
                state waiting;
                state counted;
                transition first waiting accept Ping via inp
                    do assign heard := heard + 1
                    then counted;
            }
        }
        part operator {
            port outp : ~Wire;
            perform action go {
                first start;
                then action p send new Ping() via outp;
                then done;
            }
        }
        interface link [0..*] connect operator.outp to system.inp;
        interface wired :> link connect operator.outp to system.inp;
        attribute heard : Integer = system.m.heard;
        attribute links : Integer = size(link);
    }
}
