#!/usr/bin/env bash

# Single source of the normative SysML.json pin (KerML 10.4.1, OMG document ptc/25-04-32).
# The checksum is what every fetch verifies; change it and the URLs together.
OMG_SYSML_JSON_SCHEMA_URL="${OMG_SYSML_JSON_SCHEMA_URL:-https://www.omg.org/spec/SysML/20250201/SysML.json}"
OMG_SYSML_JSON_SCHEMA_SHA256="${OMG_SYSML_JSON_SCHEMA_SHA256:-bb0d8af159cf2cbe4a0df4ed6b903505a57e33d047068e5a50a7008a18d546c5}"
OMG_SYSML_JSON_SCHEMA_FILE="SysML.json"
# The file's asset in the mirror (scripts/omg-mirror.sh), and its copy at one commit of
# the pilot implementation, read when the mirror does not answer.
OMG_SYSML_JSON_SCHEMA_MIRROR_FILE="ptc-25-04-32.json"
OMG_SYSML_JSON_SCHEMA_PILOT_URL="${OMG_SYSML_JSON_SCHEMA_PILOT_URL:-https://raw.githubusercontent.com/Systems-Modeling/SysML-v2-Pilot-Implementation/82d26f18a72569263f1971e1156c0f5f100e0b05/org.omg.sysml/json-schema/SysML.json}"
