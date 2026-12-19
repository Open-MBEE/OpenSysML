package ReleaseProcedure {
	doc /* The OpenSysML release procedure: the steps in the order they are taken, and the evidence each one leaves, stated as constraints over a release's record. Sources: docs/project/releasing.md, the `release` workflow of .circleci/config.yml, CONTRIBUTING.md and AGENTS.md. See ../release-procedure.md. */

	private import DocumentQueries::*;
	private import KerML::Root::Element;
	private import ScalarValues::*;

	// The procedure. One action per step, in order; `-action` runs it through.

	action def Release {
		first start;
		then action prepareDevelop : PrepareDevelop;
		then action prepareBranch : PrepareBranch;
		then action gateLocally : GateLocally;
		then action rehearse : Rehearse;
		then action land : Land;
		then action tag : Tag;
		then action publish : Publish;
		then action verifyRelease : Verify;
		then action close : Close;
		then done;
	}

	action def PrepareDevelop {
		doc /* On develop, before the branch is cut. */
		first start;
		then action decideVersion {
			doc /* PATCH or MINOR by model compatibility (CONTRIBUTING.md, Versioning). */
		}
		then action readDevelopRun {
			doc /* Read the latest develop CircleCI run for stale baselines and slow or killed shards. */
		}
		then action auditDependencies {
			doc /* make sca-tools audit; fix each finding or record its CISA KEV check. */
		}
		then action tagExtensionsLibrary {
			doc /* Tag the Extensions Library at its manifest version, pin it, go test ./tests/kpar. */
		}
		then action recordPerformance {
			doc /* benchstat against the previous release, recorded under docs/project. */
		}
		then action readSonar {
			doc /* Read the develop SonarCloud analysis; the fixes are not this procedure's. */
		}
		then action readConformance {
			doc /* Read the specification conformance status of develop. */
		}
		then action checkDocs {
			doc /* The documentation states what develop does. */
		}
		then action checkKnownBugs {
			doc /* No known bug is open against the release. */
		}
		then action checkExternalRepos {
			doc /* The external repositories are in sync with develop. */
		}
		then done;
	}

	action def PrepareBranch {
		doc /* release/X.Y.Z, cut from develop; nothing but release work lands on it. */
		first start;
		then action cut {
			doc /* git checkout -b release/X.Y.Z from develop. */
		}
		then action foldChangelog {
			doc /* python3 scripts/changelog.py release X.Y.Z; commit CHANGELOG.md with the deleted fragments. */
		}
		then action renderCompliancePage {
			doc /* make spec-compliance-render; git add -f docs/project/spec-compliance.md; make spec-compliance-check SPEC_COMPLIANCE_PAGE=require. */
		}
		then action setClientVersions {
			doc /* Python, Node, the MCP runner, Java, Rust and .NET declare X.Y.Z; lockfiles regenerated. */
		}
		then action setEditorVersions {
			doc /* VS Code, JupyterLab, SysON and the Magic MDK declare X.Y.Z; lockfiles regenerated. */
		}
		then action promoteDotnetAPI {
			doc /* python3 client/dotnet/scripts/dotnet-gates.py promote-api; commit both PublicAPI files. */
		}
		then action checkWireCompatibility {
			doc /* make proto-breaking BUF_BREAKING_REF=origin/main. */
		}
		then action checkTranscripts {
			doc /* README.md and docs/guide transcripts match what the built binary prints. */
		}
		then action checkDocLinks {
			doc /* python3 scripts/check-doc-links.py. */
		}
		then action checkTestCounts {
			doc /* docs/project/roadmap.md and training-examples.md state the counts of a real run. */
		}
		then done;
	}

	action def GateLocally {
		doc /* On the exact head to be rehearsed. A new commit on the branch starts this again. */
		first start;
		then action formatBuildVet {
			doc /* gofmt -l . (empty); go build ./...; go vet ./... */
		}
		then action lint {
			doc /* make lint */
		}
		then action audit {
			doc /* make sca-tools audit */
		}
		then action raceSuite {
			doc /* go test -race -count=1 ./... */
		}
		then action stdlibConformance {
			doc /* go test -run TestStdlibConformance ./internal/workspace/libs */
		}
		then action trainingCorpus {
			doc /* ./scripts/download-training-examples.sh; OPENSYSML_REQUIRE_TRAINING_CORPUS=1 go test -count=1 ./tests/corpus -run TestTrainingExamples */
		}
		then action corporaSweep {
			doc /* TestExamplesSweepCorpora with the corpora downloaded and required. */
		}
		then action structureBaseline {
			doc /* TestSymbolStructureMatchesGraphStructure. */
		}
		then action wasmGate {
			doc /* go test ./tests/wasm */
		}
		then action pythonClientSuite {
			doc /* make build-grpc; install sysml-grpc; pytest client/python/tests/ */
		}
		then action dotnetClientSuite {
			doc /* make dotnet-test. The CircleCI release workflow has no .NET job, so nothing else runs it before the pull request. */
		}
		then action selfReview {
			doc /* Review the head against REVIEW.md (.agents/skills/reviewing-pull-requests) and fix what it finds. */
		}
		then done;
	}

	action def Rehearse {
		doc /* The release workflow on the branch with release_rehearsal=true: everything but the irreversible commands. */
		first start;
		then action requestTrigger {
			doc /* A maintainer authorized for the six contexts triggers it; config and checkout are both the release branch. */
		}
		then action readJobs {
			doc /* Every job green on the rehearsed head. */
		}
		then action nameWhatItCannotProve {
			doc /* PyPI and crates.io token validity, cosign keyless signing, the uploads, Central publish permission, a version published in between. */
		}
		then done;
	}

	action def Land {
		doc /* The pull request from release/X.Y.Z to main. */
		first start;
		then action openPullRequest {
			doc /* Base main from the start, ready for review. A re-pointed pull request keeps its develop-base run. */
		}
		then action readChecks {
			doc /* The pull-request workflow green on the rehearsed head. */
		}
		then action settleReview {
			doc /* Each review finding fixed, or ruled on by a maintainer and recorded on the pull request. */
		}
		then action recordAuditDecisions {
			doc /* Each remaining advisory with its CISA KEV check, in the pull request. */
		}
		then action handOver {
			doc /* A maintainer merges; main's build-test runs over the merged tree. */
		}
		then done;
	}

	action def Tag {
		doc /* vX.Y.Z on main of Open-MBEE/OpenSysML, on a maintainer's word. */
		first start;
		then action readMainBuild {
			doc /* main's build-test is green on the commit to tag. */
		}
		then action auditOnceMore {
			doc /* git checkout main and pull; make sca-tools audit. */
		}
		then action pushTag {
			doc /* git tag -a vX.Y.Z -m "vX.Y.Z"; git push origin vX.Y.Z */
		}
		then action writeReleaseNotes {
			doc /* scripts/changelog.py release-notes; gh release create --verify-tag, before CircleCI uploads; the platform caveats added by hand. */
		}
		then done;
	}

	// Each CircleCI step is named for the job it runs in the `release` workflow;
	// tests/hygiene/release_procedure_test.go holds the two lists to each other.
	action def Publish {
		doc /* What the tag starts. Nothing is published from a laptop. */
		action circleci {
			first start;
			then action 'verify-tree';
			then action 'go-static';
			then action 'go-vulncheck';
			then action 'go-race-test';
			then action 'go-race-sweep';
			then action 'go-coverage';
			then action 'go-coverage-merge';
			then action 'go-build';
			then action 'go-gates';
			then action 'python-test';
			then action 'node-test';
			then action 'java-test';
			then action 'rust-test';
			then action 'build-release-binaries';
			then action 'build-python-package';
			then action 'build-jupyter-kernel-package';
			then action 'build-npm-package';
			then action 'build-vscode-extension';
			then action 'build-cameo-plugin';
			then action 'build-syson-plugin';
			then action 'build-release';
			then action 'publish-github-release';
			then action 'python-zero-config-smoke';
			then action 'publish-npm';
			then action 'publish-maven';
			then action 'publish-crates';
			then action 'publish-docker';
			then action 'publish-textmate-grammars';
			then action 'announce-release-slack';
			then action 'pin-release-digests';
			then done;
		}
		fork gated;
		action githubActions {
			doc /* The workflows under .github/workflows the same tag starts; each waits for the CircleCI release. */
			first start;
			then action 'release-pypi.yml';
			then action 'release-nuget.yml';
			then action 'release-windows.yml';
			then action 'mcp-registry.yml';
			then done;
		}
		action approveWindowsSigning {
			doc /* Step 8 after the release: release-windows.yml parks its request in SignPath and waits for an Approver, so the approval is given while it runs. */
		}
		join published;

		succession first start then circleci;
		succession first circleci then gated;
		succession first gated then githubActions;
		succession first gated then approveWindowsSigning;
		succession first githubActions then published;
		succession first approveWindowsSigning then published;
		succession first published then done;
	}

	action def Verify {
		doc /* After the release, steps 1 to 11 of docs/project/releasing.md but step 8, which Publish takes. */
		first start;
		then action verifyDownload {
			doc /* Checksums, sysml --version, the signed manifest, the provenance, the SBOM, the Python client against the release's sysml-grpc. */
		}
		then action verifyNpm {
			doc /* The fourteen packages at the version; the runner starts under both names. */
		}
		then action verifyMavenCentral;
		then action verifyCratesIo;
		then action verifyPinPullRequests {
			doc /* chore/pin-vX.Y.Z against develop and hotfix/pin-vX.Y.Z against main exist. */
		}
		then action watchHomebrewTap;
		then action sayWhatIsNotSigned;
		then action checkWindowsInstaller;
		then action checkPyPI {
			doc /* opensysml and jupyter-opensysml-kernel at the version, with attestations. */
		}
		then action renderPackageManifests {
			doc /* Scoop, winget, MSYS2: rendered when a maintainer asks; nothing is submitted. */
		}
		then done;
	}

	action def Close {
		doc /* The pins and the back-merge; each is a pull request a maintainer merges. */
		first start;
		then action lockPinBranches {
			doc /* npm install --package-lock-only on hotfix/pin-vX.Y.Z once the platform packages answer on npm. */
		}
		then action backMerge {
			doc /* chore/back-merge-main-X.Y.Z from develop: git merge origin/main, git rm the combined compliance page. */
		}
		then done;
	}

	// The record. Each attribute is evidence read from a run, a pull request or a registry;
	// one nobody has valued leaves its constraint undecided, as a step not yet taken reads.

	// An advisory is settled once fixed or, with no fixed release and no CISA KEV listing,
	// recorded in the release pull request with that check and a tracking issue.
	part def DevelopEvidence {
		attribute versionDecidedByCompatibility : Boolean;
		attribute developRunClean : Boolean;
		attribute unsettledAdvisories : Integer;
		attribute extensionsLibraryPinnedAtTag : Boolean;
		attribute performanceRecorded : Boolean;
		attribute sonarRead : Boolean;
		attribute conformanceRead : Boolean;
		attribute docsCurrent : Boolean;
		attribute knownBugsOpen : Integer;
		attribute externalReposSynced : Boolean;

		assert constraint versionDecided { versionDecidedByCompatibility }
		assert constraint developRunHasNoStaleBaseline { developRunClean }
		assert constraint developAuditClean { unsettledAdvisories == 0 }
		assert constraint extensionsLibraryTagged { extensionsLibraryPinnedAtTag }
		assert constraint performanceOnRecord { performanceRecorded }
		assert constraint sonarReported { sonarRead }
		assert constraint conformanceReported { conformanceRead }
		assert constraint docsUpToDate { docsCurrent }
		assert constraint noKnownBugs { knownBugsOpen == 0 }
		assert constraint externalReposInSync { externalReposSynced }
	}

	part def BranchEvidence {
		attribute cutFromDevelop : Boolean;
		attribute changelogFolded : Boolean;
		attribute compliancePageCommitted : Boolean;
		attribute clientVersionsAgree : Boolean;
		attribute editorVersionsAgree : Boolean;
		attribute dotnetAPIPromoted : Boolean;
		attribute protoCompatibleWithMain : Boolean;
		attribute transcriptsMatchBinary : Boolean;
		attribute brokenDocLinks : Integer;
		attribute testCountsMatchRun : Boolean;
		attribute featuresLandedAfterCut : Integer;

		assert constraint branchCutFromDevelop { cutFromDevelop }
		assert constraint changelogIsFolded { changelogFolded }
		assert constraint compliancePageIsCommitted { compliancePageCommitted }
		assert constraint clientsInLockstep { clientVersionsAgree }
		assert constraint editorsInLockstep { editorVersionsAgree }
		assert constraint dotnetAPIShipped { dotnetAPIPromoted }
		assert constraint wireCompatible { protoCompatibleWithMain }
		assert constraint transcriptsCurrent { transcriptsMatchBinary }
		assert constraint docLinksResolve { brokenDocLinks == 0 }
		assert constraint testCountsCurrent { testCountsMatchRun }
		assert constraint onlyReleaseWork { featuresLandedAfterCut == 0 }
	}

	// Every suite here ran on `checkedHead`. Once that is not the release head, what was read
	// there decides nothing: each constraint is undecided again, whatever it was.
	// `readOnHead` is what such a constraint then asks for; no record values it.
	part def LocalGateEvidence {
		attribute releaseHead : String;
		attribute checkedHead : String;
		attribute onHead : Boolean = checkedHead == releaseHead;
		attribute readOnHead : Boolean;
		attribute formatBuildVetClean : Boolean;
		attribute lintClean : Boolean;
		attribute unsettledAdvisories : Integer;
		attribute raceSuiteGreen : Boolean;
		attribute stdlibConformanceGreen : Boolean;
		attribute trainingCorpusClean : Boolean;
		attribute corporaSweepGreen : Boolean;
		attribute structureBaselineGreen : Boolean;
		attribute wasmGateGreen : Boolean;
		attribute pythonClientSuiteGreen : Boolean;
		attribute dotnetClientSuiteGreen : Boolean;
		attribute selfReviewFindingsOpen : Integer;

		assert constraint formatBuildVet { if onHead ? formatBuildVetClean else readOnHead }
		assert constraint lint { if onHead ? lintClean else readOnHead }
		assert constraint auditClean { if onHead ? unsettledAdvisories == 0 else readOnHead }
		assert constraint raceSuite { if onHead ? raceSuiteGreen else readOnHead }
		assert constraint stdlibConformance { if onHead ? stdlibConformanceGreen else readOnHead }
		assert constraint trainingCorpus { if onHead ? trainingCorpusClean else readOnHead }
		assert constraint corporaSweep { if onHead ? corporaSweepGreen else readOnHead }
		assert constraint structureBaseline { if onHead ? structureBaselineGreen else readOnHead }
		assert constraint wasmGate { if onHead ? wasmGateGreen else readOnHead }
		assert constraint pythonClientSuite { if onHead ? pythonClientSuiteGreen else readOnHead }
		assert constraint dotnetClientSuite { if onHead ? dotnetClientSuiteGreen else readOnHead }
		assert constraint selfReviewed { if onHead ? selfReviewFindingsOpen == 0 else readOnHead }
	}

	part def RehearsalEvidence {
		attribute releaseHead : String;
		attribute rehearsedHead : String;
		attribute onHead : Boolean = rehearsedHead == releaseHead;
		attribute readOnHead : Boolean;
		attribute onReleaseBranch : Boolean;
		attribute jobsRun : Integer;
		attribute jobsFailed : Integer;
		attribute runsBeforeGreen : Integer;
		attribute unprovenNamed : Boolean;

		assert constraint ranOnReleaseBranch { if onHead ? onReleaseBranch else readOnHead }
		assert constraint everyJobRan { if onHead ? jobsRun == 30 else readOnHead }
		assert constraint everyJobGreen { if onHead ? jobsFailed == 0 else readOnHead }
		// A rehearsal that fails on a suite the local gate names means the gate was not run.
		assert constraint greenAtFirstRun { runsBeforeGreen == 0 }
		assert constraint limitsNamed { unprovenNamed }
	}

	part def PullRequestEvidence {
		attribute releaseHead : String;
		attribute pullRequestHead : String;
		attribute onHead : Boolean = pullRequestHead == releaseHead;
		attribute readOnHead : Boolean;
		attribute baseAtOpen : String;
		attribute openedAsDraft : Boolean;
		attribute checksFailed : Integer;
		attribute reviewFindingsOpen : Integer;
		attribute reviewFindingsAfterRehearsal : Integer;
		attribute advisoriesWithoutKEVCheck : Integer;
		attribute mergedByMaintainer : Boolean;

		assert constraint openedAgainstMain { baseAtOpen == "main" }
		assert constraint openedReady { not openedAsDraft }
		assert constraint checksGreen { if onHead ? checksFailed == 0 else readOnHead }
		assert constraint reviewSettled { reviewFindingsOpen == 0 }
		// A finding the review raises after the rehearsal is one the self-review should have raised before it.
		assert constraint noLateFinding { reviewFindingsAfterRehearsal == 0 }
		assert constraint auditDecisionsRecorded { advisoriesWithoutKEVCheck == 0 }
		assert constraint merged { mergedByMaintainer }
	}

	part def TagEvidence {
		attribute maintainerApproved : Boolean;
		attribute mainBuildGreen : Boolean;
		attribute unsettledAdvisories : Integer;
		attribute onCanonicalMain : Boolean;
		attribute releaseCreatedBeforeUpload : Boolean;
		attribute caveatsInNotes : Boolean;

		assert constraint approved { maintainerApproved }
		assert constraint mainBuildTestGreen { mainBuildGreen }
		assert constraint auditCleanAtTag { unsettledAdvisories == 0 }
		assert constraint tagOnCanonicalMain { onCanonicalMain }
		assert constraint notesBeforeAssets { releaseCreatedBeforeUpload }
		assert constraint platformCaveatsStated { caveatsInNotes }
	}

	part def PublicationEvidence {
		attribute circleciJobsFailed : Integer;
		attribute pypiPublished : Boolean;
		attribute nugetPublished : Boolean;
		attribute windowsWorkflowGreen : Boolean;
		attribute mcpRegistryListed : Boolean;

		assert constraint releaseWorkflowGreen { circleciJobsFailed == 0 }
		assert constraint onPyPI { pypiPublished }
		assert constraint onNuGet { nugetPublished }
		assert constraint windowsAssets { windowsWorkflowGreen }
		assert constraint inMCPRegistry { mcpRegistryListed }
	}

	part def VerificationEvidence {
		attribute downloadVerified : Boolean;
		attribute signatureAndProvenanceVerified : Boolean;
		attribute sbomVerified : Boolean;
		attribute pythonClientRunsAgainstRelease : Boolean;
		attribute npmVerified : Boolean;
		attribute mavenCentralVerified : Boolean;
		attribute cratesIoVerified : Boolean;
		attribute pinPullRequestsOpened : Integer;
		attribute homebrewFormulaAtVersion : Boolean;
		attribute pypiAttested : Boolean;

		assert constraint download { downloadVerified }
		assert constraint signatureAndProvenance { signatureAndProvenanceVerified }
		assert constraint sbom { sbomVerified }
		assert constraint pythonPairing { pythonClientRunsAgainstRelease }
		assert constraint npm { npmVerified }
		assert constraint mavenCentral { mavenCentralVerified }
		assert constraint cratesIo { cratesIoVerified }
		assert constraint bothPinPullRequests { pinPullRequestsOpened == 2 }
		assert constraint homebrew { homebrewFormulaAtVersion }
		assert constraint pypiAttestations { pypiAttested }
	}

	part def ClosingEvidence {
		attribute pinsMerged : Integer;
		attribute backMergeMerged : Boolean;
		attribute compliancePageOnDevelop : Boolean;
		attribute mainIsAncestorOfDevelop : Boolean;

		assert constraint bothPinsMerged { pinsMerged == 2 }
		assert constraint backMerged { backMergeMerged }
		assert constraint developDropsCompliancePage { not compliancePageOnDevelop }
		assert constraint mainFlowsIntoDevelop { mainIsAncestorOfDevelop }
	}

	// What whoever runs the procedure for the maintainers does not do, counted over the release.
	part def Conduct {
		attribute ciJobsAdded : Integer;
		attribute ciRunsStarted : Integer;
		attribute mergesOrQueueEntries : Integer;
		attribute tagsOrPublicationsWithoutApproval : Integer;
		attribute executorsAboveLarge : Integer;

		assert constraint addsNoCIJob { ciJobsAdded == 0 }
		assert constraint startsNoCIRun { ciRunsStarted == 0 }
		assert constraint mergesNothing { mergesOrQueueEntries == 0 }
		assert constraint publishesOnlyOnApproval { tagsOrPublicationsWithoutApproval == 0 }
		assert constraint staysOnLargeExecutors { executorsAboveLarge == 0 }
	}

	part def ReleaseRecord {
		attribute version : String;
		// The commit of release/X.Y.Z the release is to be made from.
		attribute head : String;

		part develop : DevelopEvidence;
		part branch : BranchEvidence;
		part localGate : LocalGateEvidence { attribute :>> releaseHead = head; }
		part rehearsal : RehearsalEvidence { attribute :>> releaseHead = head; }
		part pullRequest : PullRequestEvidence { attribute :>> releaseHead = head; }
		part tag : TagEvidence;
		part publication : PublicationEvidence;
		part postRelease : VerificationEvidence;
		part closing : ClosingEvidence;
		part conduct : Conduct;

		// Evidence is about a commit: once the branch moves, these three are violated and
		// a suite, a job count or a check read on the commit before it is undecided again.
		assert constraint localGateOnHead { localGate.checkedHead == head }
		assert constraint rehearsalOnHead { rehearsal.rehearsedHead == head }
		assert constraint pullRequestOnHead { pullRequest.pullRequestHead == head }
	}

	// Every assertion about the record bound to `root`.
	calc def Checks :> Query {
		in root : Element;
		Project(
			source = Verdicts(source = root),
			properties = ("path", "name", "verdict", "reason")
		)
	}

	// What does not hold.
	calc def Violations :> Query {
		in root : Element;
		Project(
			source = WhereFeature(
				source = Verdicts(source = root),
				'feature' = "verdict", operator = "==", value = "violated"
			),
			properties = ("path", "name", "reason")
		)
	}

	// What nobody has evidence for yet.
	calc def Open :> Query {
		in root : Element;
		Project(
			source = WhereFeature(
				source = Verdicts(source = root),
				'feature' = "verdict", operator = "==", value = "undecided"
			),
			properties = ("path", "name")
		)
	}
}
