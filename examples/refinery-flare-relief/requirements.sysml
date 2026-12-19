package FlareRequirements {
    private import ScalarValues::*;
    private import FlareComponents::*;
    private import FlareSystem::*;
    doc /* Limits follow common refinery practice for pressure-relieving and flare
           systems (for example API Standards 520, 521 and 537). The numbers are
           illustrative for this example and are not a design basis. Satisfaction
           assertions and verification cases are model declarations, not evidence. */
    requirement def <'FLR-001'> OverpressureProtection {
        doc /* A relief valve shall be set at or below the maximum allowable working
               pressure of the equipment it protects. */
        subject source : ReliefSource;
        require constraint setPressureBound {
            source.reliefValve.setPressureKPag <= source.equipment.mawpKPag
        }
    }
    requirement def <'FLR-002'> ReliefCapacity {
        doc /* A relief valve shall pass at least the design relief load of its unit. */
        subject source : ReliefSource;
        require constraint capacityBound {
            source.reliefValve.ratedCapacityKgPerH >= source.designReliefLoadKgPerH
        }
    }
    requirement def <'FLR-003'> BackPressureLimit {
        doc /* Built-up back pressure at a relief valve shall not exceed the limit for
               its type, as a percentage of set pressure. */
        subject valve : PressureReliefValve;
        attribute maximumPercent : Real;
        require constraint backPressureBound { valve.builtUpBackPressurePercent <= maximumPercent }
    }
    requirement def <'FLR-004'> HeaderVelocity {
        doc /* The main flare header shall not exceed Mach 0.5 at the governing relief load. */
        subject header : FlareHeader;
        attribute maximumMach : Real default = 0.5;
        require constraint machBound { header.designMachNumber <= maximumMach }
    }
    requirement def <'FLR-005'> LiquidKnockout {
        doc /* The knockout drum shall remove liquid droplets of 300 micron and larger. */
        subject drum : KnockoutDrum;
        attribute maximumMicron : Real default = 300.0;
        require constraint dropletBound { drum.dropletCutoffMicron <= maximumMicron }
    }
    requirement def <'FLR-006'> LiquidHoldup {
        doc /* The knockout drum shall hold at least 20 minutes of liquid relief. */
        subject drum : KnockoutDrum;
        attribute minimumMin : Real default = 20.0;
        require constraint holdupBound { drum.liquidHoldupMin >= minimumMin }
    }
    requirement def <'FLR-007'> FlareCapacity {
        doc /* The flare tip shall burn the governing relief load. */
        subject system : FlareAndReliefSystem;
        require constraint loadBound {
            system.combustion.tip.designCapacityKgPerH >= system.governingReliefLoadKgPerH
        }
    }
    requirement def <'FLR-008'> ThermalRadiation {
        doc /* Radiation at grade shall not exceed 4.73 kW/m2 at the governing relief
               load, where personnel may need a few minutes of emergency action. */
        subject stack : FlareStack;
        attribute maximumKWPerM2 : Real default = 4.73;
        require constraint radiationBound { stack.designRadiationAtGradeKWPerM2 <= maximumKWPerM2 }
    }
    requirement def <'FLR-009'> SmokelessOperation {
        doc /* The tip shall burn without visible smoke up to 20 percent of its design capacity. */
        subject tip : FlareTip;
        attribute minimumFraction : Real default = 0.2;
        require constraint smokelessBound {
            tip.smokelessCapacityKgPerH >= minimumFraction * tip.designCapacityKgPerH
        }
    }
    requirement def <'FLR-010'> PilotRelight {
        doc /* A lost pilot flame shall be detected and relit within 60 seconds. */
        subject system : FlareAndReliefSystem;
        attribute maximumS : Real default = 60.0;
        require constraint relightBound {
            system.combustion.flameDetector.responseTimeS + system.combustion.igniter.relightTimeS <= maximumS
        }
    }
    requirement def <'FLR-011'> SealIntegrity {
        doc /* The liquid seal shall keep at least 450 mm of water over the inlet dip leg. */
        subject sealDrum : LiquidSealDrum;
        attribute minimumMm : Real default = 450.0;
        require constraint sealBound { sealDrum.sealDepthMm >= minimumMm }
    }
    requirement def <'FLR-012'> RoutineGasRecovery {
        doc /* Flare gas recovery shall take the routine base load of 3000 kg/h so
               that the flare burns only in upsets and emergencies. */
        subject unit : FlareGasRecoveryUnit;
        attribute baseLoadKgPerH : Real default = 3000.0;
        require constraint recoveryBound { unit.capacityKgPerH >= baseLoadKgPerH }
    }
    requirement crudeSetPressure : OverpressureProtection;
    requirement crackerSetPressure : OverpressureProtection;
    requirement hydrocrackerSetPressure : OverpressureProtection;
    requirement crudeCapacity : ReliefCapacity;
    requirement crackerCapacity : ReliefCapacity;
    requirement hydrocrackerCapacity : ReliefCapacity;
    requirement crudeBackPressure : BackPressureLimit {
        doc /* Conventional valve: 10 percent of set pressure. */
        attribute redefines maximumPercent = 10.0;
    }
    requirement crackerBackPressure : BackPressureLimit {
        doc /* Balanced bellows valve: 30 percent of set pressure. */
        attribute redefines maximumPercent = 30.0;
    }
    requirement hydrocrackerBackPressure : BackPressureLimit {
        doc /* Pilot-operated valve: 50 percent of set pressure. */
        attribute redefines maximumPercent = 50.0;
    }
    requirement headerVelocity : HeaderVelocity;
    requirement knockout : LiquidKnockout;
    requirement holdup : LiquidHoldup;
    requirement flareCapacity : FlareCapacity;
    requirement radiation : ThermalRadiation;
    requirement smokeless : SmokelessOperation;
    requirement pilotRelight : PilotRelight;
    requirement seal : SealIntegrity;
    requirement gasRecovery : RoutineGasRecovery;
    assert satisfy crudeSetPressure by FlareSystem::refinery.flare.collection.crudeUnit;
    assert satisfy crackerSetPressure by FlareSystem::refinery.flare.collection.catalyticCracker;
    assert satisfy hydrocrackerSetPressure by FlareSystem::refinery.flare.collection.hydrocracker;
    assert satisfy crudeCapacity by FlareSystem::refinery.flare.collection.crudeUnit;
    assert satisfy crackerCapacity by FlareSystem::refinery.flare.collection.catalyticCracker;
    assert satisfy hydrocrackerCapacity by FlareSystem::refinery.flare.collection.hydrocracker;
    assert satisfy crudeBackPressure by FlareSystem::refinery.flare.collection.crudeUnit.reliefValve;
    assert satisfy crackerBackPressure by FlareSystem::refinery.flare.collection.catalyticCracker.reliefValve;
    assert satisfy hydrocrackerBackPressure by FlareSystem::refinery.flare.collection.hydrocracker.reliefValve;
    assert satisfy headerVelocity by FlareSystem::refinery.flare.collection.header;
    assert satisfy knockout by FlareSystem::refinery.flare.liquidHandling.knockoutDrum;
    assert satisfy holdup by FlareSystem::refinery.flare.liquidHandling.knockoutDrum;
    assert satisfy flareCapacity by FlareSystem::refinery.flare;
    assert satisfy radiation by FlareSystem::refinery.flare.combustion.stack;
    assert satisfy smokeless by FlareSystem::refinery.flare.combustion.tip;
    assert satisfy pilotRelight by FlareSystem::refinery.flare;
    assert satisfy seal by FlareSystem::refinery.flare.recovery.sealDrum;
    assert satisfy gasRecovery by FlareSystem::refinery.flare.recovery.compressor;
    verification def CheckReliefSizing {
        doc /* Review of relief valve sizing calculations against the unit relief loads. */
        subject system : FlareAndReliefSystem;
        objective sizingCheck {
            verify crudeCapacity;
            verify crackerCapacity;
            verify hydrocrackerCapacity;
        }
    }
    verification def CheckRadiation {
        doc /* Radiation survey at grade during a planned high-rate flaring test. */
        subject system : FlareAndReliefSystem;
        objective radiationCheck { verify radiation; }
    }
    verification def CheckPilotRelight {
        doc /* Pilot trip test: extinguish one pilot and time detection and relight. */
        subject system : FlareAndReliefSystem;
        objective relightCheck { verify pilotRelight; }
    }
    verification sizingReview : CheckReliefSizing { subject system = FlareSystem::refinery.flare; }
    verification radiationSurvey : CheckRadiation { subject system = FlareSystem::refinery.flare; }
    verification pilotTripTest : CheckPilotRelight { subject system = FlareSystem::refinery.flare; }
}
