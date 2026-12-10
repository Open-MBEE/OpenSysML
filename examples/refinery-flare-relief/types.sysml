package FlareTypes {
    doc /* Streams, signals and port definitions of the flare and relief example.
           Quantities are scalar values whose unit is part of the attribute name:
           pressure in kPa gauge (KPag), mass flow in kg/h, length in m or mm,
           thermal radiation in kW/m2, time in s or min. */
    item def ReliefStream {
        doc /* Hydrocarbon vapour, possibly with entrained liquid, discharged by a relief device. */
    }
    item def FlareGas {
        doc /* Vapour routed to recovery or to the flare tip after liquid knockout. */
    }
    item def RecoveredGas {
        doc /* Compressed flare gas returned to the refinery fuel gas system. */
    }
    item def SlopLiquid {
        doc /* Hydrocarbon liquid and condensate pumped out of the knockout drum. */
    }
    item def FuelGas;
    item def Steam;
    item def SealWater;
    item def FlameFront;
    item def LevelReading;
    item def FlowReading;
    item def FlameStatus;
    item def PumpCommand;
    item def SteamDemand;
    item def RecoveryCommand;
    item def IgnitionCommand;
    item def FlaringAlarm;
    port def ReliefPort { out item relief : ReliefStream; }
    port def FlareGasPort { out item gas : FlareGas; }
    port def RecoveredGasPort { out item gas : RecoveredGas; }
    port def SlopPort { out item liquid : SlopLiquid; }
    port def FuelGasPort { out item fuel : FuelGas; }
    port def SteamPort { out item steam : Steam; }
    port def SealWaterPort { out item water : SealWater; }
    port def IgnitionPort { out item flameFront : FlameFront; }
    port def LevelSignalPort { out item reading : LevelReading; }
    port def FlowSignalPort { out item reading : FlowReading; }
    port def FlameSignalPort { out item status : FlameStatus; }
    port def PumpCommandPort { out item command : PumpCommand; }
    port def SteamDemandPort { out item demand : SteamDemand; }
    port def RecoveryCommandPort { out item command : RecoveryCommand; }
    port def IgnitionCommandPort { out item command : IgnitionCommand; }
    port def AlarmPort { out item alarm : FlaringAlarm; }
}
