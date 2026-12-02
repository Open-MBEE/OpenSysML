// A connection an action declares is a feature of each performance of it: one whose
// multiplicity admits none and that nothing binds holds no connector there, so a send
// over the port it names is unroutable;
// a connection subsetting it is present, and the send is delivered (KerML §7.4.12).
package test {
    private import ScalarValues::*;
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
        }
        perform action go {
            interface link [0..*] connect operator.outp to system.inp;
            interface wired :> link connect operator.outp to system.inp;
            first start;
            then action p send new Ping() via operator.outp;
            then done;
        }
        attribute heard : Integer = system.m.heard;
    }
}
