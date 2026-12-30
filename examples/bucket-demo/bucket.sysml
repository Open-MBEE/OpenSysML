package BucketDemo {
    private import ScalarValues::*;
    private import SI::*;
    private import VectorFunctions::*;
    private import StateSpaceRepresentation::*;
    private import StateSpaceIntegration::*;

    attribute def WaterVolume :> StateSpace;
    attribute def TapFlow :> Input;
    attribute def Reading :> Output;

    // The one rule: a bucket never holds more water than it can.
    requirement def NeverOverflows {
        subject bucket : Bucket;
        require constraint { bucket.fill.stateSpace.elements#(1) <= bucket.capacity }
    }

    // A 10-litre bucket under a running tap, with a leak that grows with the water in it.
    part def Bucket {
        attribute capacity : Real = 10.0;    // litres
        attribute inflow : Real default = 3.0;      // litres per second from the tap
        attribute leak : Real = 0.25;        // fraction of the water lost per second

        // Every bucket is asserted to satisfy the rule, as its subject.
        satisfy requirement neverOverflows : NeverOverflows;

        // Filling it: dV/dt = inflow - leak * V, from an empty bucket.
        perform action fill : ContinuousStateSpaceDynamics, FixedStepDynamics {
            in :>> input : TapFlow = 1 [L] * VectorOf((inflow));
            :>> stateSpace : WaterVolume = 1 [L] * VectorOf((0.0));
            :>> timeStep = 0.5 [s];
            :>> stopTime = 20 [s];

            calc :>> getDerivative {
                in input : TapFlow;
                in stateSpace : WaterVolume;
                return : StateDerivative = (input - leak * stateSpace) / 1 [s];
            }
            calc :>> getOutput {
                in input : TapFlow;
                in stateSpace : WaterVolume;
                return : Reading = 1.0 * stateSpace;
            }
        }
    }

    part bucket : Bucket;

    // The control: with the tap turned down the level settles at 8 litres.
    part gentleBucket : Bucket {
        attribute :>> inflow = 2.0;
    }
}
