package FlareComponents {
    private import ScalarValues::*;
    private import FlareTypes::*;
    part def ProtectedEquipment {
        doc /* Pressure equipment in a process unit. MAWP is its maximum allowable working pressure. */
        attribute mawpKPag : Real;
        out port reliefNozzle : ReliefPort;
    }
    abstract part def ReliefDevice {
        doc /* A device that opens to the flare header to limit pressure in protected equipment. */
        attribute ratedCapacityKgPerH : Real;
        in port inlet : ~ReliefPort;
        out port discharge : ReliefPort;
    }
    part def PressureReliefValve :> ReliefDevice {
        doc /* Spring-loaded valve that opens at its set pressure and reseats when pressure falls. */
        attribute setPressureKPag : Real;
        attribute builtUpBackPressurePercent : Real;
    }
    part def ConventionalReliefValve :> PressureReliefValve {
        doc /* Capacity and opening pressure are sensitive to back pressure in the header. */
    }
    part def BalancedBellowsReliefValve :> PressureReliefValve {
        doc /* A bellows isolates the spring from back pressure, allowing a higher header pressure. */
    }
    part def PilotOperatedReliefValve :> PressureReliefValve {
        doc /* A pilot senses vessel pressure and holds the main valve tight close to set pressure. */
    }
    part def DepressuringValve :> ReliefDevice {
        doc /* Actuated blowdown valve that deliberately vents a unit to flare in an emergency. */
        attribute depressuringTimeMin : Real;
    }
    part def ReliefSource {
        doc /* One process unit as the flare system sees it: protected equipment,
               its relief valve and the design relief load of that unit. */
        attribute designReliefLoadKgPerH : Real;
        part equipment : ProtectedEquipment;
        part reliefValve : PressureReliefValve;
        out port discharge : ReliefPort;
        connection reliefPath connect equipment.reliefNozzle to reliefValve.inlet;
        connection tailPipe connect reliefValve.discharge to discharge;
    }
    part def FlareHeader {
        doc /* Main collection header from the unit sub-headers to the knockout drum. */
        attribute diameterMm : Real default = 1200.0;
        attribute designMachNumber : Real default = 0.45;
        in port crude : ~ReliefPort;
        in port cracker : ~ReliefPort;
        in port hydrocracker : ~ReliefPort;
        in port blowdown : ~ReliefPort;
        out port outlet : ReliefPort;
    }
    part def KnockoutDrum {
        doc /* Horizontal drum that separates entrained liquid before the gas reaches the flare. */
        attribute liquidHoldupMin : Real default = 30.0;
        attribute dropletCutoffMicron : Real default = 300.0;
        in port inlet : ~ReliefPort;
        out port vapour : FlareGasPort;
        out port liquid : SlopPort;
    }
    abstract part def Instrument {
        doc /* A field instrument reporting to the flare controller. */
        attribute responseTimeS : Real default = 5.0;
    }
    part def LevelTransmitter :> Instrument {
        out port reading : LevelSignalPort;
    }
    part def FlareGasFlowMeter :> Instrument {
        doc /* Ultrasonic meter on the flare line; the basis of flaring event reports. */
        in port inlet : ~FlareGasPort;
        out port outlet : FlareGasPort;
        out port reading : FlowSignalPort;
    }
    part def PilotFlameDetector :> Instrument {
        doc /* Thermocouple proving that a pilot flame is present. */
        out port status : FlameSignalPort;
    }
    part def PumpOutPump {
        doc /* Returns knockout drum liquid to the refinery slop system. */
        attribute ratedFlowM3PerH : Real default = 60.0;
        in port suction : ~SlopPort;
        out port delivery : SlopPort;
        in port command : ~PumpCommandPort;
    }
    part def LiquidSealDrum {
        doc /* Water seal that sets flare header back pressure, diverts normal flow to
               recovery and stops air or a flame front from travelling back into the header. */
        attribute sealDepthMm : Real default = 600.0;
        in port inlet : ~FlareGasPort;
        out port toFlare : FlareGasPort;
        in port makeUp : ~SealWaterPort;
    }
    part def FlareGasRecoveryUnit {
        doc /* Liquid ring compressor that returns routine flare gas to the fuel gas system. */
        attribute capacityKgPerH : Real default = 4000.0;
        in port suction : ~FlareGasPort;
        out port delivery : RecoveredGasPort;
        in port command : ~RecoveryCommandPort;
    }
    part def FlareStack {
        doc /* Elevated self-supporting riser. Height is set by thermal radiation at grade. */
        attribute heightM : Real default = 110.0;
        attribute designRadiationAtGradeKWPerM2 : Real default = 4.5;
        in port base : ~FlareGasPort;
        out port riser : FlareGasPort;
    }
    part def FlareTip {
        doc /* Steam-assisted burner at the top of the stack. */
        attribute designCapacityKgPerH : Real default = 450000.0;
        attribute smokelessCapacityKgPerH : Real default = 90000.0;
        attribute designMachNumber : Real default = 0.5;
        in port gas : ~FlareGasPort;
        in port steam : ~SteamPort;
        in port pilotFlame : ~IgnitionPort;
    }
    part def PilotBurner {
        doc /* Continuously burning pilots that ignite any gas reaching the tip. */
        attribute pilotCount : Integer default = 3;
        in port fuel : ~FuelGasPort;
        in port ignition : ~IgnitionPort;
        out port flame : IgnitionPort;
    }
    part def FlameFrontGenerator {
        doc /* Grade-mounted igniter that sends a flame front up the ignition line to relight a pilot. */
        attribute relightTimeS : Real default = 30.0;
        in port fuel : ~FuelGasPort;
        in port command : ~IgnitionCommandPort;
        out port flameFront : IgnitionPort;
    }
    part def SteamControlValve {
        doc /* Meters assist steam to the tip in ratio to the measured flare gas flow. */
        in port supply : ~SteamPort;
        out port outlet : SteamPort;
        in port demand : ~SteamDemandPort;
    }
    part def FlareController {
        doc /* Control system functions for the flare: drum level, steam ratio,
               recovery compressor loading, pilot monitoring and flaring alarms. */
        attribute alarmDelayS : Real default = 10.0;
        in port level : ~LevelSignalPort;
        in port flareFlow : ~FlowSignalPort;
        in port pilotStatus : ~FlameSignalPort;
        out port pumpCommand : PumpCommandPort;
        out port steamDemand : SteamDemandPort;
        out port recoveryCommand : RecoveryCommandPort;
        out port ignitionCommand : IgnitionCommandPort;
        out port alarm : AlarmPort;
    }
    part def FuelGasSystem {
        doc /* Refinery fuel gas header: supplies pilots and igniter, receives recovered gas. */
        out port supply : FuelGasPort;
        in port recoveredGas : ~RecoveredGasPort;
    }
    part def SteamSystem { out port supply : SteamPort; }
    part def UtilityWaterSystem { out port supply : SealWaterPort; }
    part def SlopSystem { in port inlet : ~SlopPort; }
    part def ControlRoom {
        doc /* Operator console where flaring and pilot alarms are annunciated. */
        in port alarm : ~AlarmPort;
    }
    part def BoardOperator;
    part def FieldOperator;
    part def EnvironmentalEngineer;
}
