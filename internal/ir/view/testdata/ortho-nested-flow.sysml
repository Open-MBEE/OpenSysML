package NestedFlow {
    port def Signal;
    part def Device {
        in port input : Signal;
        out port output : Signal;
    }
    part def Station {
        part bay {
            part primary : Device;
            part standby : Device;
            connection handoff connect primary.output to standby.input;
        }
        ref part monitor : Device;
    }
    view structure : StandardViewDefinitions::InterconnectionView {
        expose Station;
    }
}
