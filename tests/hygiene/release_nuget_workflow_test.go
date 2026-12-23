package hygiene

import (
	"reflect"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// .github/workflows/release-nuget.yml publishes a `v*` tag's .NET packages, or a night's, to nuget.org;
// these tests hold it to docs/project/releasing.md § Releasing the .NET client to NuGet.

const releaseNuGetWorkflow = ".github/workflows/release-nuget.yml"

func loadReleaseNuGetWorkflow(t *testing.T) (releasePyPISpec, string) {
	t.Helper()
	raw := readRepoFile(t, releaseNuGetWorkflow)
	var workflow releasePyPISpec
	if err := yaml.Unmarshal([]byte(raw), &workflow); err != nil {
		t.Fatalf("parse %s: %v", releaseNuGetWorkflow, err)
	}
	return workflow, raw
}

func TestReleaseNuGetRunsOnTheReleaseTagAndWritesNothingToTheRepository(t *testing.T) {
	workflow, _ := loadReleaseNuGetWorkflow(t)
	if !reflect.DeepEqual(workflow.On.Push.Tags, []string{"v*"}) {
		t.Errorf("the workflow runs on tags %v, not v*; the release tag is what publishes the packages", workflow.On.Push.Tags)
	}
	inputs := workflow.On.WorkflowDispatch.Inputs
	if tag, ok := inputs["tag"]; !ok || !tag.Required {
		t.Error("the workflow cannot be dispatched for an existing tag, so a publication a transient failure interrupted cannot be finished")
	}
	if dry, ok := inputs["dry_run"]; !ok || dry.Type != "boolean" {
		t.Error("the workflow has no boolean dry_run input; the rehearsal packs and verifies without publishing")
	}
	if !reflect.DeepEqual(workflow.Permissions, map[string]string{"contents": "read"}) {
		t.Errorf("the workflow's permissions are %v, not contents: read alone", workflow.Permissions)
	}
	if len(workflow.Jobs) != 2 {
		t.Errorf("the workflow has %d jobs, not pack and nuget", len(workflow.Jobs))
	}
	pack, ok := workflow.Jobs["pack"]
	if !ok {
		t.Fatalf("%s has no pack job", releaseNuGetWorkflow)
	}
	if len(pack.Permissions) != 0 || pack.Environment != "" {
		t.Errorf("the pack job has permissions %v and environment %q; the job that runs the tag's build must not be able to mint the publishing identity", pack.Permissions, pack.Environment)
	}
}

// The pack job takes the binaries from the gated release, verifies the signed manifest, packs
// against it and runs the packed client, in that order.
func TestReleaseNuGetPacksTheBytesCircleCISigned(t *testing.T) {
	workflow, _ := loadReleaseNuGetWorkflow(t)
	runs := workflow.Jobs["pack"].runSteps()
	order := []struct {
		what      string
		fragments []string
	}{
		{"resolve the version and refuse an unshipped API", []string{"pack-nuget.py version --tag", "promote-api --check"}},
		{"wait for the gated release", []string{"scripts/wait-for-release-gate.sh"}},
		{"download the five binaries and the signed manifest", []string{
			"gh release download", "SHA256SUMS.txt.bundle",
			"sysml-grpc-linux-amd64", "sysml-grpc-linux-arm64", "sysml-grpc-darwin-amd64", "sysml-grpc-darwin-arm64", "sysml-grpc-windows-amd64.exe",
		}},
		{"verify the manifest's signature", []string{"cosign verify-blob SHA256SUMS.txt", `--certificate-oidc-issuer "$OIDC_ISSUER"`, `--certificate-identity-regexp "$IDENTITY_REGEXP"`}},
		{"pack against the verified manifest", []string{"--locked-mode", "pack-nuget.py pack", `${CORE:+--core "$CORE"}`, "--manifest release/SHA256SUMS.txt"}},
		{"run the packed client against the packaged service", []string{"pack-nuget.py smoke"}},
	}
	last := -1
	for _, step := range order {
		index := stepIndex(runs, step.fragments...)
		if index < 0 {
			t.Errorf("the pack job does not %s", step.what)
			continue
		}
		if index <= last {
			t.Errorf("the pack job must %s after the step before it", step.what)
		}
		last = index
	}
	pypi, _ := loadReleasePyPIWorkflow(t)
	for _, name := range []string{"MANIFEST_OIDC_ISSUER", "MANIFEST_IDENTITY_REGEXP", "SNAPSHOT_OIDC_ISSUER", "SNAPSHOT_IDENTITY_REGEXP"} {
		if workflow.Env[name] == "" || workflow.Env[name] != pypi.Env[name] {
			t.Errorf("%s is %q, not the %q release-pypi.yml verifies the same manifest under", name, workflow.Env[name], pypi.Env[name])
		}
	}
}

// A night's packages are the snapshot of the core its wheel was built at, packed from the
// night's binaries under the nightly's signing identity; a release keeps CircleCI's.
func TestReleaseNuGetPacksANightAsTheSnapshotItsReleaseCarries(t *testing.T) {
	workflow, _ := loadReleaseNuGetWorkflow(t)
	pack := workflow.Jobs["pack"]
	version := stepIndex(pack.runSteps(), "nightly-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]-[0-9a-f]*)",
		`"$(git rev-parse --verify --quiet "${commit}^{commit}")" != "$(git rev-parse HEAD)"`,
		`gh release view "$TAG" --json assets`, `opensysml-\(.*\)-py3-none-any\.whl`, `*.dev"$date") CORE="${WHEEL%".dev$date"}"`,
		`pack-nuget.py version --tag "$TAG" --core "$CORE"`,
		`OIDC_ISSUER="$SNAPSHOT_OIDC_ISSUER"`, `IDENTITY_REGEXP="$SNAPSHOT_IDENTITY_REGEXP"`,
		`OIDC_ISSUER="$MANIFEST_OIDC_ISSUER"`, `IDENTITY_REGEXP="$MANIFEST_IDENTITY_REGEXP"`)
	if version < 0 {
		t.Error("the pack job does not take a night's core version from the wheel its release carries, at the commit its tag names, under the nightly's signing identity")
	}
	for _, step := range pack.Steps {
		if strings.Contains(step.Run, "cosign verify-blob") && (step.Env["OIDC_ISSUER"] != "${{ steps.version.outputs.oidc-issuer }}" || step.Env["IDENTITY_REGEXP"] != "${{ steps.version.outputs.identity-regexp }}") {
			t.Errorf("the manifest is verified under %q and %q, not the identity the tag's kind selected", step.Env["OIDC_ISSUER"], step.Env["IDENTITY_REGEXP"])
		}
	}
	if pack.Outputs["kind"] != "${{ steps.version.outputs.kind }}" {
		t.Errorf("the pack job's kind output is %q; the nuget job tells a night from a release by it", pack.Outputs["kind"])
	}
	for _, step := range workflow.Jobs["nuget"].Steps {
		if step.ID != "index" {
			continue
		}
		if step.Env["KIND"] != "${{ needs.pack.outputs.kind }}" || !containsAll(step.Run, `[ -z "$missing" ] && [ "$KIND" = "snapshot" ]`, "the night is published") {
			t.Error("the index step fails a night whose packages are all published, so re-running a night's failed jobs could never succeed")
		}
	}
}

func TestReleaseNuGetReachesTheIndexThroughTrustedPublishing(t *testing.T) {
	workflow, raw := loadReleaseNuGetWorkflow(t)
	for _, forbidden := range []string{"secrets.", "NUGET_TOKEN", "--skip-duplicate", "nuget setapikey"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("%s mentions %q; the index is reached with the workflow's OIDC identity, never a stored key or a silent skip", releaseNuGetWorkflow, forbidden)
		}
	}
	job, ok := workflow.Jobs["nuget"]
	if !ok {
		t.Fatalf("%s has no nuget job", releaseNuGetWorkflow)
	}
	if needs := job.needs(); len(needs) != 1 || needs[0] != "pack" {
		t.Errorf("the nuget job needs %v, not the pack job alone", needs)
	}
	if job.Environment != "nuget" {
		t.Errorf("the nuget job runs in environment %q; the trusted publishing policy is registered for `nuget`", job.Environment)
	}
	if !reflect.DeepEqual(job.Permissions, map[string]string{"contents": "read", "id-token": "write"}) {
		t.Errorf("the nuget job's permissions are %v, not contents: read and id-token: write", job.Permissions)
	}
	for _, step := range job.Steps {
		if strings.HasPrefix(step.Uses, "actions/checkout@") {
			t.Error("the nuget job checks the repository out; it publishes the packages the pack job verified and runs none of the tag's code")
		}
	}

	login, push, index := -1, -1, -1
	for i, step := range job.Steps {
		switch {
		case strings.HasPrefix(step.Uses, "NuGet/login@"):
			login = i
			if step.If != "steps.index.outputs.packages != ''" {
				t.Errorf("the login step runs if %q; a dry run and a complete release mint no key", step.If)
			}
		case strings.Contains(step.Run, "dotnet nuget push"):
			push = i
			if step.If != "steps.index.outputs.packages != ''" {
				t.Errorf("the push step runs if %q; it runs only when the index lacks packages and the run is not a dry run", step.If)
			}
			if !strings.Contains(step.Env["NUGET_API_KEY"], "steps.login.outputs.NUGET_API_KEY") {
				t.Errorf("the push step's key is %q, not the short-lived one the login step exchanged", step.Env["NUGET_API_KEY"])
			}
		case step.ID == "index":
			index = i
			if !containsAll(step.Run, "${NUGET_FLAT_CONTAINER}", "404)", "200)", "not publishing blind", `[ "$DRY_RUN" = "true" ]`, "already on nuget.org", "exit 1") {
				t.Error("the index step does not ask nuget.org for each package, refuse an answer it cannot read, stand down on a dry run, and fail when the whole release is already there")
			}
			if workflow.Jobs["pack"].Outputs["packages"] != "${{ steps.pack.outputs.packages }}" {
				t.Errorf("the pack job's packages output is %q; the nuget job needs the tag's own packed package list", workflow.Jobs["pack"].Outputs["packages"])
			}
			if step.Env["PACKED"] != "${{ needs.pack.outputs.packages }}" {
				t.Errorf("the index step's PACKED env is %q, not the pack job's packages output", step.Env["PACKED"])
			}
			if !containsAll(step.Run, `if [ -z "$PACKED" ]`, `for id in $PACKED; do`, `dist/nuget/${id}.${VERSION}.nupkg`) {
				t.Error("the index step does not verify and iterate over the package list produced by the pack job")
			}
			if strings.Contains(step.Run, "OpenMBEE.OpenSysML") {
				t.Error("the index step hard-codes package names instead of checking what the tag's own packer produced")
			}
		}
	}
	if index < 0 || login <= index || push <= login {
		t.Errorf("the nuget job must ask the index (step %d), then log in (step %d), then push (step %d)", index, login, push)
	}
}

// A release tag's version check runs check_version.py, which imports packaging; a night passes
// --core and never reaches it, so only a release tag would find it missing.
func TestReleaseNuGetInstallsPackagingBeforeResolvingATag(t *testing.T) {
	workflow, _ := loadReleaseNuGetWorkflow(t)
	installed := false
	for _, step := range workflow.Jobs["pack"].Steps {
		if step.Uses == pipInstallAction && strings.Contains(" "+step.With["packages"], " packaging==") {
			installed = true
		}
		if strings.Contains(step.Run, "pack-nuget.py version --tag") {
			if !installed {
				t.Errorf("the pack job resolves a release tag's version before installing packaging through %s", pipInstallAction)
			}
			return
		}
	}
	t.Error("the pack job never resolves the version from the tag")
}
