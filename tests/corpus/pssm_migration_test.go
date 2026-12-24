//go:build !sysml_re && !sysml_nov1

package corpus

import (
	"flag"
	"testing"
)

var updatePSSMMigration = flag.Bool("update-pssm-migration", false,
	"rewrite testdata/pssm_migration_expected.txt from the current results")

// The pinned suite, installed by scripts/download-pssm-suite.sh where the
// referee reads it; the gate shares the referee's require variable.
const pssmSuite = "../../build/pssm/PSSM_TestSuite.xmi"

var pssmMigrationGate = corpusGate{
	name:       "pssm-migration",
	expected:   "testdata/pssm_migration_expected.txt",
	requireEnv: "OPENSYSML_REQUIRE_PSSM_SUITE",
	absent:     "The OMG PSSM test suite is absent, so this run proves nothing about migrating it.",
	fetch:      "Fetch it with ./scripts/download-pssm-suite.sh and re-run",
	runPattern: "TestPSSMSuiteMigration",
	skipHint:   "PSSM test suite not downloaded (run ./scripts/download-pssm-suite.sh)",
}

// Byte-identical to the committed file's header, so regenerating without a
// movement rewrites it unchanged.
const pssmMigrationExpectedHeader = "# Migrating the pinned OMG PSSM test suite (build/pssm/PSSM_TestSuite.xmi) to\n" +
	"# SysML v2 notation: the migration report's totals by verdict and the number\n" +
	"# of error diagnostics the written notation analyses with, as \"<count>\\t<figure>\".\n" +
	"# The notation parsing clean is asserted, not recorded; these figures are a\n" +
	"# ratchet whose every movement is adjudicated. See docs/project/pssm-migration.md.\n" +
	"# Regenerate with:\n" +
	"#   go test ./tests/corpus -run TestPSSMSuiteMigration -update-pssm-migration\n"

// The migrated suite must parse (asserted); its report totals and validation
// errors ratchet in testdata/pssm_migration_expected.txt (docs/project/pssm-migration.md).
func TestPSSMSuiteMigration(t *testing.T) {
	migrationRatchet{
		gate:   pssmMigrationGate,
		source: pssmSuite,
		header: pssmMigrationExpectedHeader,
		update: *updatePSSMMigration,
		flag:   "-update-pssm-migration",
	}.run(t)
}
