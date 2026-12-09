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
        ref part valve : PressureReliefValve;
        ref part header : FlareHeader;
        ref part drum : KnockoutDrum;
        ref part sealDrum : LiquidSealDrum;
        ref part meter : FlareGasFlowMeter;
        ref part controller : FlareController;
        ref part steamValve : SteamControlValve;
        ref part tip : FlareTip;
        ref part pump : PumpOutPump;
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
        allocation opening allocate open to valve;
        allocation collecting allocate collect to header;
        allocation separating allocate separate to drum;
        allocation sealBreaking allocate breakSeal to sealDrum;
        allocation measuring allocate measure to meter;
        allocation alarming allocate alarm to controller;
        allocation steamRatio allocate ratioSteam to steamValve;
        allocation burning allocate burn to tip;
        allocation draining allocate pumpOut to pump;
        allocation reseating allocate reseat to valve;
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
        ref part detector : PilotFlameDetector;
        ref part controller : FlareController;
        ref part igniter : FlameFrontGenerator;
        ref part pilots : PilotBurner;
        action detect : DetectFlameLoss;
        action command : CommandIgnition;
        action ignite : SendFlameFront;
        action light : LightPilot;
        action confirm : ConfirmFlame;
        allocation detection allocate detect to detector;
        allocation commanding allocate command to controller;
        allocation ignition allocate ignite to igniter;
        allocation lighting allocate light to pilots;
        allocation confirmation allocate confirm to detector;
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
    state def FlareOperatingMode {
        doc /* Operating modes of the flare system. Transitions name their trigger;
               no guard is evaluated and no live plant state is represented. */
        entry; then standby;
        state standby {
            doc /* Pilots lit, header purged, no gas to the tip. */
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
        state pilotOut {
            doc /* No proven pilot flame; relight in progress. */
        }
        state turnaround {
            doc /* System isolated and gas-freed for inspection. */
        }
        transition startRecovery first standby accept RecoveryStarted then recovering;
        transition sealBreak first recovering accept RecoveryOverloaded then smokelessFlaring;
        transition sealRestore first smokelessFlaring accept FlowSubsided then recovering;
        transition majorRelief first smokelessFlaring accept SmokelessLimitExceeded then emergencyFlaring;
        transition reliefOver first emergencyFlaring accept ReliefEnded then smokelessFlaring;
        transition flameOutIdle first standby accept PilotFlameLost then pilotOut;
        transition flameOutRecovering first recovering accept PilotFlameLost then pilotOut;
        transition flameOutSmokeless first smokelessFlaring accept PilotFlameLost then pilotOut;
        transition flameOutEmergency first emergencyFlaring accept PilotFlameLost then pilotOut;
        transition relit first pilotOut accept PilotFlameProven then standby;
        transition shutDown first standby accept ShutdownRequested then turnaround;
        transition restart first turnaround accept TurnaroundComplete then standby;
    }
}
