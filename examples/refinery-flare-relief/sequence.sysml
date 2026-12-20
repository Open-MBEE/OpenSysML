package FlareSequence {
    item def ReliefDischarge;
    item def GasToFlare;
    item def FlowSignal;
    item def SteamSetpoint;
    item def AssistSteam;
    item def FlaringNotice;
    item def FlameLostSignal;
    item def RelightCommand;
    item def IgnitionPulse;
    item def FlameProvenSignal;
    item def PilotNotice;

    occurrence def PowerFailureRelief {
        doc /* Site power failure: relief reaches the tip and steam follows measured flow. */
        part reliefValve {
            event occurrence dischargeSent;
        }
        part knockoutDrum {
            event occurrence dischargeReceived;
            then event occurrence gasSent;
        }
        part flowMeter {
            event occurrence gasReceived;
            then event occurrence flowSent;
            then event occurrence gasForwarded;
        }
        part controller {
            event occurrence flowReceived;
            then event occurrence steamSetpointSent;
            then event occurrence noticeSent;
        }
        part steamValve {
            event occurrence steamSetpointReceived;
            then event occurrence steamSent;
        }
        part flareTip {
            event occurrence gasArrived;
            then event occurrence steamReceived;
        }
        part boardOperator {
            event occurrence noticeReceived;
        }
        message discharge of ReliefDischarge from reliefValve.dischargeSent to knockoutDrum.dischargeReceived;
        message gas of GasToFlare from knockoutDrum.gasSent to flowMeter.gasReceived;
        message measuredFlow of FlowSignal from flowMeter.flowSent to controller.flowReceived;
        message toTip of GasToFlare from flowMeter.gasForwarded to flareTip.gasArrived;
        message steamSetpoint of SteamSetpoint from controller.steamSetpointSent to steamValve.steamSetpointReceived;
        message steam of AssistSteam from steamValve.steamSent to flareTip.steamReceived;
        message notice of FlaringNotice from controller.noticeSent to boardOperator.noticeReceived;
    }

    occurrence def PilotFlameOut {
        doc /* A pilot goes out, is relit from grade and is proven again. */
        part flameDetector {
            event occurrence lossSent;
            then event occurrence provenSent;
        }
        part controller {
            event occurrence lossReceived;
            then event occurrence relightSent;
            then event occurrence alarmSent;
            then event occurrence provenReceived;
            then event occurrence clearSent;
        }
        part igniter {
            event occurrence relightReceived;
            then event occurrence pulseSent;
        }
        part pilot {
            doc /* The detector proves the flame only after the pilot has taken the ignition pulse. */
            event occurrence pulseReceived;
        }
        part boardOperator {
            event occurrence alarmReceived;
            then event occurrence clearReceived;
        }
        first pilot.pulseReceived then flameDetector.provenSent;
        message loss of FlameLostSignal from flameDetector.lossSent to controller.lossReceived;
        message relight of RelightCommand from controller.relightSent to igniter.relightReceived;
        message pulse of IgnitionPulse from igniter.pulseSent to pilot.pulseReceived;
        message pilotAlarm of PilotNotice from controller.alarmSent to boardOperator.alarmReceived;
        message proven of FlameProvenSignal from flameDetector.provenSent to controller.provenReceived;
        message pilotClear of PilotNotice from controller.clearSent to boardOperator.clearReceived;
    }
}
