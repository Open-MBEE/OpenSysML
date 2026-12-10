package FlareSystem {
    private import ScalarValues::*;
    private import FlareTypes::*;
    private import FlareComponents::*;
    private import FlareBehavior::*;
    part def FlareAndReliefSystem {
        doc /* Refinery flare and relief system: relief devices on three process units
               discharge to a common header, liquid is knocked out, routine gas is
               recovered to fuel gas and emergency loads are burned at an elevated,
               steam-assisted flare. Values are illustrative, not a design basis. */
        part collection {
            part crudeUnit : ReliefSource {
                attribute redefines designReliefLoadKgPerH = 120000.0;
                part redefines equipment { attribute redefines mawpKPag = 350.0; }
                part redefines reliefValve : ConventionalReliefValve {
                    attribute redefines setPressureKPag = 350.0;
                    attribute redefines ratedCapacityKgPerH = 130000.0;
                    attribute redefines builtUpBackPressurePercent = 8.0;
                }
            }
            part catalyticCracker : ReliefSource {
                attribute redefines designReliefLoadKgPerH = 180000.0;
                part redefines equipment { attribute redefines mawpKPag = 420.0; }
                part redefines reliefValve : BalancedBellowsReliefValve {
                    attribute redefines setPressureKPag = 400.0;
                    attribute redefines ratedCapacityKgPerH = 200000.0;
                    attribute redefines builtUpBackPressurePercent = 25.0;
                }
            }
            part hydrocracker : ReliefSource {
                attribute redefines designReliefLoadKgPerH = 90000.0;
                part redefines equipment { attribute redefines mawpKPag = 17500.0; }
                part redefines reliefValve : PilotOperatedReliefValve {
                    attribute redefines setPressureKPag = 17000.0;
                    attribute redefines ratedCapacityKgPerH = 95000.0;
                    attribute redefines builtUpBackPressurePercent = 30.0;
                }
            }
            part hydrocrackerBlowdown : DepressuringValve {
                attribute redefines ratedCapacityKgPerH = 60000.0;
                attribute redefines depressuringTimeMin = 15.0;
            }
            part header : FlareHeader;
            connection crudeSubHeader connect crudeUnit.discharge to header.crude;
            connection crackerSubHeader connect catalyticCracker.discharge to header.cracker;
            connection hydrocrackerSubHeader connect hydrocracker.discharge to header.hydrocracker;
            connection blowdownLine connect hydrocrackerBlowdown.discharge to header.blowdown;
        }
        part liquidHandling {
            part knockoutDrum : KnockoutDrum;
            part level : LevelTransmitter;
            part pumpOut : PumpOutPump;
            connection drumDrain connect knockoutDrum.liquid to pumpOut.suction;
        }
        part recovery {
            part sealDrum : LiquidSealDrum;
            part compressor : FlareGasRecoveryUnit;
        }
        part combustion {
            part flowMeter : FlareGasFlowMeter;
            part stack : FlareStack;
            part tip : FlareTip;
            part pilots : PilotBurner;
            part igniter : FlameFrontGenerator;
            part flameDetector : PilotFlameDetector;
            part steamValve : SteamControlValve;
            connection meteredGas connect flowMeter.outlet to stack.base;
            connection riserGas connect stack.riser to tip.gas;
            connection assistSteam connect steamValve.outlet to tip.steam;
            connection ignitionLine connect igniter.flameFront to pilots.ignition;
            connection pilotIgnition connect pilots.flame to tip.pilotFlame;
        }
        part control {
            part controller : FlareController;
        }
        in port fuelGas : ~FuelGasPort;
        in port steam : ~SteamPort;
        in port sealWater : ~SealWaterPort;
        out port recoveredGas : RecoveredGasPort;
        out port slop : SlopPort;
        out port alarm : AlarmPort;
        connection headerToDrum connect collection.header.outlet to liquidHandling.knockoutDrum.inlet;
        connection drumToSeal connect liquidHandling.knockoutDrum.vapour to recovery.sealDrum.inlet;
        connection recoverySuction connect liquidHandling.knockoutDrum.vapour to recovery.compressor.suction;
        connection sealToFlare connect recovery.sealDrum.toFlare to combustion.flowMeter.inlet;
        connection levelSignal connect liquidHandling.level.reading to control.controller.level;
        connection flowSignal connect combustion.flowMeter.reading to control.controller.flareFlow;
        connection pilotSignal connect combustion.flameDetector.status to control.controller.pilotStatus;
        connection pumpControl connect control.controller.pumpCommand to liquidHandling.pumpOut.command;
        connection steamControl connect control.controller.steamDemand to combustion.steamValve.demand;
        connection recoveryControl connect control.controller.recoveryCommand to recovery.compressor.command;
        connection relightControl connect control.controller.ignitionCommand to combustion.igniter.command;
        connection pilotFuel connect fuelGas to combustion.pilots.fuel;
        connection igniterFuel connect fuelGas to combustion.igniter.fuel;
        connection steamHeader connect steam to combustion.steamValve.supply;
        connection sealMakeUp connect sealWater to recovery.sealDrum.makeUp;
        connection recoveredGasLine connect recovery.compressor.delivery to recoveredGas;
        connection slopLine connect liquidHandling.pumpOut.delivery to slop;
        connection alarmLine connect control.controller.alarm to alarm;
        attribute governingReliefLoadKgPerH : Real = collection.crudeUnit.designReliefLoadKgPerH
            + collection.catalyticCracker.designReliefLoadKgPerH
            + collection.hydrocracker.designReliefLoadKgPerH;
        assert constraint flareCapacityBudget {
            doc /* Governing case is a site-wide power failure: all three units relieve together. */
            governingReliefLoadKgPerH <= combustion.tip.designCapacityKgPerH
        }
        part operations {
            doc /* The behaviors the system carries out, allocated below to the equipment that performs each step. */
            action relieve : HandleReliefEvent;
            action relight : RelightPilot;
        }
        allocation crudeOpening allocate operations.relieve.open to collection.crudeUnit.reliefValve;
        allocation crackerOpening allocate operations.relieve.open to collection.catalyticCracker.reliefValve;
        allocation hydrocrackerOpening allocate operations.relieve.open to collection.hydrocracker.reliefValve;
        allocation collecting allocate operations.relieve.collect to collection.header;
        allocation separating allocate operations.relieve.separate to liquidHandling.knockoutDrum;
        allocation sealBreaking allocate operations.relieve.breakSeal to recovery.sealDrum;
        allocation measuring allocate operations.relieve.measure to combustion.flowMeter;
        allocation alarming allocate operations.relieve.alarm to control.controller;
        allocation steamRatio allocate operations.relieve.ratioSteam to combustion.steamValve;
        allocation burning allocate operations.relieve.burn to combustion.tip;
        allocation draining allocate operations.relieve.pumpOut to liquidHandling.pumpOut;
        allocation crudeReseating allocate operations.relieve.reseat to collection.crudeUnit.reliefValve;
        allocation crackerReseating allocate operations.relieve.reseat to collection.catalyticCracker.reliefValve;
        allocation hydrocrackerReseating allocate operations.relieve.reseat to collection.hydrocracker.reliefValve;
        allocation detection allocate operations.relight.detect to combustion.flameDetector;
        allocation commanding allocate operations.relight.command to control.controller;
        allocation ignition allocate operations.relight.ignite to combustion.igniter;
        allocation lighting allocate operations.relight.light to combustion.pilots;
        allocation confirmation allocate operations.relight.confirm to combustion.flameDetector;
        state operatingMode : FlareOperatingMode;
    }
    part def Refinery {
        doc /* The flare system in its refinery context: utilities, slop and the control room. */
        part flare : FlareAndReliefSystem;
        part fuelGas : FuelGasSystem;
        part steam : SteamSystem;
        part utilityWater : UtilityWaterSystem;
        part slop : SlopSystem;
        part controlRoom : ControlRoom;
        part boardOperator : BoardOperator;
        part fieldOperator : FieldOperator;
        connection pilotGas connect fuelGas.supply to flare.fuelGas;
        connection steamSupply connect steam.supply to flare.steam;
        connection sealMakeUp connect utilityWater.supply to flare.sealWater;
        connection gasReturn connect flare.recoveredGas to fuelGas.recoveredGas;
        connection slopReturn connect flare.slop to slop.inlet;
        connection flaringAlarm connect flare.alarm to controlRoom.alarm;
    }
    part refinery : Refinery;
}
