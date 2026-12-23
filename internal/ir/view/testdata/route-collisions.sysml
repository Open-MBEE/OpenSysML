package RouteCollisions {
    private import Views::*;
    private import StandardViewDefinitions::*;
    attribute def Signal;
    state def Controller {
        entry; then monitoring;
        state monitoring;
        state alarm;
        transition monitoringLoop first monitoring accept Signal then monitoring;
        transition raiseAlarm first monitoring then alarm;
        transition resetAlarm first alarm then monitoring;
    }
    view stateLoops : StateTransitionView {
        expose Controller;
    }

    port def Telemetry;
    part def Hub {
        out port report : Telemetry;
        in port returnTelemetry : Telemetry;
    }
    part def Wiring {
        part hub : Hub;
        connection diagnosticLoop connect hub.report to hub.returnTelemetry;
    }
    view wiringView {
        expose Wiring;
        render asInterconnectionDiagram;
    }

    port def ExtremelyLongTelemetryAndStatusReportPortType;
    part def DenseHub {
        out port primaryNavigationTelemetryReport : ExtremelyLongTelemetryAndStatusReportPortType;
        out port secondaryNavigationTelemetryReport : ExtremelyLongTelemetryAndStatusReportPortType;
        out port tertiaryNavigationTelemetryReport : ExtremelyLongTelemetryAndStatusReportPortType;
        out port fourthNavigationTelemetryReport : ExtremelyLongTelemetryAndStatusReportPortType;
        out port fifthNavigationTelemetryReport : ExtremelyLongTelemetryAndStatusReportPortType;
        in port returnTelemetry : ExtremelyLongTelemetryAndStatusReportPortType;
    }
    part def Receiver {
        in port record : ExtremelyLongTelemetryAndStatusReportPortType;
    }
    part def DenseWiring {
        part hub : DenseHub;
        part leftReceiver : Receiver;
        part centerReceiver : Receiver;
        part rightReceiver : Receiver;
        connection firstLongTelemetryTransmission connect hub.primaryNavigationTelemetryReport to leftReceiver.record;
        connection secondLongTelemetryTransmission connect hub.secondaryNavigationTelemetryReport to centerReceiver.record;
        connection thirdLongTelemetryTransmission connect hub.tertiaryNavigationTelemetryReport to rightReceiver.record;
        connection fourthLongTelemetryTransmission connect hub.fourthNavigationTelemetryReport to centerReceiver.record;
        connection fifthLongTelemetryTransmission connect hub.fifthNavigationTelemetryReport to leftReceiver.record;
        connection diagnosticLoop connect hub.primaryNavigationTelemetryReport to hub.returnTelemetry;
    }
    view densePorts {
        expose DenseWiring;
        render asInterconnectionDiagram;
    }
}
