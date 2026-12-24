package Lander {
    private import ScalarValues::*;

    part def Payload {
        attribute mass : Real[1];
    }

    requirement def PositivePayloadMass {
        subject payload : Payload;
        require constraint { payload.mass > 0.0 }
    }
    requirement positivePayload : PositivePayloadMass;
    requirement checkedPayload : PositivePayloadMass;

    part lander {
        part cabin : Payload {
            attribute redefines mass = 320.0;
        }
        assert satisfy positivePayload by cabin;
        satisfy positivePayload :> checkedPayload by cabin;
        satisfy requirement boundedPayload : PositivePayloadMass :> checkedPayload by cabin;
    }

    verification def PayloadCheck {
        subject tested : Payload;
        objective {
            verify positivePayload;
            verify positivePayload :>> checkedPayload;
            verify positivePayload :> checkedPayload;
            verify requirement boundedCheck : PositivePayloadMass :> checkedPayload;
        }
    }
}
