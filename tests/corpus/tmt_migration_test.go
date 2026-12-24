//go:build !sysml_re && !sysml_nov1

package corpus

import (
	"flag"
	"testing"
)

var updateTMTMigration = flag.Bool("update-tmt-migration", false,
	"rewrite testdata/tmt_migration_expected.txt from the current results")

// The pinned model, installed by scripts/download-tmt-model.sh.
const tmtModel = "../../build/tmt/TMT.mdzip"

var tmtMigrationGate = corpusGate{
	name:       "tmt-migration",
	expected:   "testdata/tmt_migration_expected.txt",
	requireEnv: "OPENSYSML_REQUIRE_TMT_MODEL",
	absent:     "The OpenMBEE TMT SysML model is absent, so this run proves nothing about migrating it.",
	fetch:      "Fetch it with ./scripts/download-tmt-model.sh and re-run",
	runPattern: "TestTMTModelMigration",
	skipHint:   "TMT model not downloaded (run ./scripts/download-tmt-model.sh)",
}

// Byte-identical to the committed file's header, so regenerating without a
// movement rewrites it unchanged.
const tmtMigrationExpectedHeader = "# Migrating the pinned OpenMBEE TMT SysML model (build/tmt/TMT.mdzip) to\n" +
	"# SysML v2 notation: the migration report's totals by verdict and the number\n" +
	"# of error diagnostics the written notation analyses with, as \"<count>\\t<figure>\".\n" +
	"# The notation parsing clean is asserted, not recorded; these figures are a\n" +
	"# ratchet whose every movement is adjudicated. See docs/project/tmt-migration.md.\n" +
	"# Regenerate with:\n" +
	"#   go test ./tests/corpus -run TestTMTModelMigration -update-tmt-migration\n"

// The migrated model must parse (asserted); its report totals and validation
// errors ratchet in testdata/tmt_migration_expected.txt (docs/project/tmt-migration.md).
func TestTMTModelMigration(t *testing.T) {
	migrationRatchet{
		gate:   tmtMigrationGate,
		source: tmtModel,
		header: tmtMigrationExpectedHeader,
		update: *updateTMTMigration,
		flag:   "-update-tmt-migration",
	}.run(t)
}
