package FlareBehavior {
    private import FlareTypes::*;
    private import FlareComponents::*;
    action def OpenReliefValve { out item relief : ReliefStream; }
    action def CollectRelief { in item relief : ReliefStream; out item collected : ReliefStream; }
    action def SeparateLiquid {
        in item collected : ReliefStream;
        out item gas : FlareGas;
        out item liquid : SlopLiquid;
    }
    action def BreakSeal { in item gas : FlareGas; out item toFlare : FlareGas; }
    action def MeasureFlareGas { in item gas : FlareGas; out item metered : FlareGas; out item reading : FlowReading; }
    action def RatioSteam { in item reading : FlowReading; out item steam : Steam; }
    action def BurnGas { in item gas : FlareGas; in item steam : Steam; }
    action def PumpOutLiquid { in item liquid : SlopLiquid; }
    action def RaiseAlarm { in item reading : FlowReading; out item alarm : FlaringAlarm; }
    action def ReseatValve;
    action def HandleReliefEvent {
        doc /* Emergency relief from overpressure to safe combustion. Successions state
               order and item flows state transfers; nothing here is executed or timed. */
        action open : OpenReliefValve;
        action collect : CollectRelief;
        action separate : SeparateLiquid;
        action breakSeal : BreakSeal;
        action measure : MeasureFlareGas;
        action alarm : RaiseAlarm;
        action ratioSteam : RatioSteam;
        action burn : BurnGas;
        action pumpOut : PumpOutLiquid;
        action reseat : ReseatValve;
        first start then open;
        first open then collect;
        first collect then separate;
        first separate then breakSeal;
        first breakSeal then measure;
        first measure then alarm;
        first alarm then ratioSteam;
        first ratioSteam then burn;
        first burn then pumpOut;
        first pumpOut then reseat;
        first reseat then done;
        flow from open.relief to collect.relief;
        flow from collect.collected to separate.collected;
        flow from separate.gas to breakSeal.gas;
        flow from separate.liquid to pumpOut.liquid;
        flow from breakSeal.toFlare to measure.gas;
        flow from measure.reading to alarm.reading;
        flow from measure.reading to ratioSteam.reading;
        flow from measure.metered to burn.gas;
        flow from ratioSteam.steam to burn.steam;
    }
    action def DetectFlameLoss { out item status : FlameStatus; }
    action def CommandIgnition { in item status : FlameStatus; out item command : IgnitionCommand; }
    action def SendFlameFront { in item command : IgnitionCommand; out item flameFront : FlameFront; }
    action def LightPilot { in item flameFront : FlameFront; }
    action def ConfirmFlame;
    action def RelightPilot {
        doc /* Automatic pilot relight after a flame-out. */
        action detect : DetectFlameLoss;
        action command : CommandIgnition;
        action ignite : SendFlameFront;
        action light : LightPilot;
        action confirm : ConfirmFlame;
        first start then detect;
        first detect then command;
        first command then ignite;
        first ignite then light;
        first light then confirm;
        first confirm then done;
        flow from detect.status to command.status;
        flow from command.command to ignite.command;
        flow from ignite.flameFront to light.flameFront;
    }
    item def RecoveryStarted;
    item def RecoveryOverloaded;
    item def FlowSubsided;
    item def SmokelessLimitExceeded;
    item def ReliefEnded;
    item def PilotFlameLost;
    item def PilotFlameProven;
    item def ShutdownRequested;
    item def TurnaroundComplete;
    state def FlareOperatingMode parallel {
        doc /* Operating modes of the flare system, as two concurrent regions: where the
               relief gas goes, and whether a pilot flame is proven. Losing the pilot flame
               does not change where the gas goes, so a relight returns to the same relief mode.
               Transitions name their trigger; no guard is evaluated and no live plant state
               is represented. */
        state reliefMode {
            doc /* Where the relief gas goes. */
            entry; then standby;
            state standby {
                doc /* Header purged, no gas to the tip. */
            }
            state recovering {
                doc /* Routine gas is compressed back to fuel gas; the liquid seal is intact. */
            }
            state smokelessFlaring {
                doc /* The seal is broken; assist steam keeps the flame smokeless. */
            }
            state emergencyFlaring {
                doc /* Relief beyond smokeless capacity; smoke is accepted for the duration. */
            }
            state turnaround {
                doc /* System isolated and gas-freed for inspection. */
            }
            transition startRecovery first standby accept RecoveryStarted then recovering;
            transition sealBreak first recovering accept RecoveryOverloaded then smokelessFlaring;
            transition sealRestore first smokelessFlaring accept FlowSubsided then recovering;
            transition majorRelief first smokelessFlaring accept SmokelessLimitExceeded then emergencyFlaring;
            transition reliefOver first emergencyFlaring accept ReliefEnded then smokelessFlaring;
            transition shutDown first standby accept ShutdownRequested then turnaround;
            transition restart first turnaround accept TurnaroundComplete then standby;
        }
        state pilotStatus {
            doc /* Whether a pilot flame is proven, in every relief mode. */
            entry; then pilotProven;
            state pilotProven {
                doc /* The flame detector proves a pilot flame. */
            }
            state pilotOut {
                doc /* No proven pilot flame; relight in progress. */
            }
            transition flameOut first pilotProven accept PilotFlameLost then pilotOut;
            transition relit first pilotOut accept PilotFlameProven then pilotProven;
        }
    }
}
