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
    item def RecoveryStopped;
    item def RecoveryOverloaded;
    item def FlowSubsided;
    item def SmokelessLimitExceeded;
    item def ReliefEnded;
    item def PilotFlameLost;
    item def PilotFlameProven;
    item def ShutdownRequested;
    item def TurnaroundComplete;
    state def FlareOperatingMode {
        doc /* Operating modes of the flare system: in service, or isolated for a turnaround.
               In service there are two concurrent regions: where the relief gas goes, and
               whether a pilot flame is proven. Losing the pilot flame does not change where
               the gas goes, and a relight changes only the pilot status. A turnaround leaves
               both regions, so no pilot is proven on gas-freed equipment.
               Transitions name their trigger; no guard is evaluated and no live plant state
               is represented. */
        entry; then inService;
        state inService parallel {
            doc /* The flare is lined up to receive relief gas. */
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
                transition startRecovery first standby accept RecoveryStarted then recovering;
                transition stopRecovery first recovering accept RecoveryStopped then standby;
                transition sealBreak first recovering accept RecoveryOverloaded then smokelessFlaring;
                transition sealRestore first smokelessFlaring accept FlowSubsided then recovering;
                transition majorRelief first smokelessFlaring accept SmokelessLimitExceeded then emergencyFlaring;
                transition reliefOver first emergencyFlaring accept ReliefEnded then smokelessFlaring;
            }
            state pilotStatus {
                doc /* Whether a pilot flame is proven, in every relief mode. */
                entry; then pilotOut;
                state pilotOut {
                    doc /* No proven pilot flame; lighting or relight in progress. */
                }
                state pilotProven {
                    doc /* The flame detector proves a pilot flame. */
                }
                transition lit first pilotOut accept PilotFlameProven then pilotProven;
                transition flameOut first pilotProven accept PilotFlameLost then pilotOut;
            }
        }
        state turnaround {
            doc /* System isolated and gas-freed for inspection; pilots extinguished. */
        }
        transition shutDown first inService.reliefMode.standby accept ShutdownRequested then turnaround;
        transition restart first turnaround accept TurnaroundComplete then inService;
    }
}
