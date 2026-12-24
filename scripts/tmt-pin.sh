#!/usr/bin/env bash
# Single source of the OpenMBEE TMT SysML model pin, sourced by the script that
# fetches it.
#
# The model is the Thirty Meter Telescope SysML v1 model OpenMBEE publishes under
# Apache-2.0 at https://github.com/Open-MBEE/TMT-SysML-Model. The commit names the
# revision; the checksum is what the fetch verifies. Change them together.
TMT_MODEL_REPO="${TMT_MODEL_REPO:-https://github.com/Open-MBEE/TMT-SysML-Model}"
TMT_MODEL_COMMIT="${TMT_MODEL_COMMIT:-b2a33b71c65678498b538195dcb947a7962ca75b}"
TMT_MODEL_FILE="TMT.mdzip"
TMT_MODEL_URL="${TMT_MODEL_URL:-$TMT_MODEL_REPO/raw/$TMT_MODEL_COMMIT/$TMT_MODEL_FILE}"
TMT_MODEL_SHA256="${TMT_MODEL_SHA256:-9ffd7a2c3b7f3fca8f64092949309012bb75cad5f86da2edfee140ab49d20581}"

# tmt_pin is the stamp a fetched destination records.
tmt_pin() {
	printf '%s %s %s' "$TMT_MODEL_COMMIT" "$TMT_MODEL_SHA256" "$TMT_MODEL_URL"
	return 0
}
