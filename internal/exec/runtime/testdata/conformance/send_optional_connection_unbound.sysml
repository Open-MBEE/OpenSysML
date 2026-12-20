// A connection usage whose multiplicity admits zero and that nothing binds holds no
// connector (KerML 1.1 Beta 2 §7.4.12, as extent_nested_connection_multiplicity pins), so
// it joins nothing: a send through a port only it names reaches no receiving port and is
// reported where it was written, rather than delivered over a connection that is not there.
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
        attribute heard : Integer = system.m.heard;
        attribute links : Integer = size(link);
    }
}
