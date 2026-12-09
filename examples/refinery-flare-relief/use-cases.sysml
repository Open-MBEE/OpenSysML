package FlareUseCases {
    private import FlareComponents::*;
    private import FlareSystem::*;
    use case def RelieveOverpressure {
        subject system : FlareAndReliefSystem;
        actor boardOperator : BoardOperator;
        objective { doc /* Dispose of emergency relief safely without overpressuring any unit. */ }
    }
    use case def RecoverFlareGas {
        subject system : FlareAndReliefSystem;
        actor boardOperator : BoardOperator;
        objective { doc /* Return routine flare gas to the fuel gas system instead of burning it. */ }
    }
    use case def KeepPilotsLit {
        subject system : FlareAndReliefSystem;
        actor fieldOperator : FieldOperator;
        objective { doc /* Keep a proven pilot flame at the tip at all times. */ }
    }
    use case def DrainKnockoutDrum {
        subject system : FlareAndReliefSystem;
        actor fieldOperator : FieldOperator;
        objective { doc /* Keep knockout drum level low so liquid never reaches the flare. */ }
    }
    use case def ReportFlaringEvent {
        subject system : FlareAndReliefSystem;
        actor environmentalEngineer : EnvironmentalEngineer;
        objective { doc /* Record the duration and quantity of each flaring event for the regulator. */ }
    }
    use case operateFlare {
        subject system : FlareAndReliefSystem;
        actor boardOperator : BoardOperator;
        actor fieldOperator : FieldOperator;
        actor environmentalEngineer : EnvironmentalEngineer;
        objective { doc /* Protect the refinery from overpressure while minimising flaring. */ }
        include use case relieve : RelieveOverpressure {
            subject system;
            actor boardOperator = operateFlare::boardOperator;
        }
        include use case recover : RecoverFlareGas {
            subject system;
            actor boardOperator = operateFlare::boardOperator;
        }
        include use case pilots : KeepPilotsLit {
            subject system;
            actor fieldOperator = operateFlare::fieldOperator;
        }
        include use case drain : DrainKnockoutDrum {
            subject system;
            actor fieldOperator = operateFlare::fieldOperator;
        }
        include use case report : ReportFlaringEvent {
            subject system;
            actor environmentalEngineer = operateFlare::environmentalEngineer;
        }
    }
}
