package Dispatch {
    private import RequirementDerivation::*;
    private import Occurrences::MatesWith;

    attribute def Approach;
    attribute def Rate;
    port def CommandPort;

    calc def Derivative {
        in input : Rate;
        return : Rate;
    }

    part def Station {
        part left;
        part right;
        connection : MatesWith connect [1] left to [1] right;
        calc change : Derivative;
    }

    part def Console :> Station {
        port command : CommandPort;
        attribute approach : Approach;
        attribute issued : Rate;

        action orderApproach {
            send approach via command;
        }
        action report {
            send approach to command;
        }
        calc :>> change : Derivative {
            in input : Rate;
            return : Rate = input + issued;
        }
    }

    requirement massLimit;
    requirement vehicleMass;
    #derivation connection {
        end #original ::> massLimit;
        end #derive ::> vehicleMass;
    }
}
