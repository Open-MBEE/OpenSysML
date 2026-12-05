// An optional connection usage bound to a required one holds that one's connector: the
// binding identifies the two, and the end that may hold nothing
// makes up none of its own, so neither reads empty whichever is read first and the send routes.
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
        interface real connect operator.outp to system.inp;
        bind link = real;
        attribute heard : Integer = system.m.heard;
        attribute links : Integer = size(link);
        attribute reals : Integer = size(real);
    }
}
