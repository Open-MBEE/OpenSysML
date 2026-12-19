package Release0140 {
	doc /* The record of the 0.14.0 release as read on 2026-12-19, before the tag, with the release pull request #3209 open. Only what was read from a run, a pull request or the branch is valued; the rest stays undecided. See ../release-procedure.md. */

	private import ReleaseProcedure::*;

	part release : ReleaseRecord {
		attribute :>> version = "0.14.0";
		// origin/release/0.14.0
		attribute :>> head = "a8a1082f4d";

		part :>> develop {
			doc /* develop's CircleCI build-test at the cut commit 3726b9e4a7 (workflow 03ac1066) failed `Go coverage shards`, as it had on the three commits before. The branch's rehearsals then failed on a corpus baseline (#3189), a race node over the one-hour limit (#3191) and one over the runner's memory (#3202). */
			attribute :>> developRunClean = false;
			// #3115 pins v1.1.0; #3203 records the head against 0.13.0.
			attribute :>> extensionsLibraryPinnedAtTag = true;
			attribute :>> performanceRecorded = true;
		}

		part :>> branch {
			// The merge base with develop is develop's head, 3726b9e4a7.
			attribute :>> cutFromDevelop = true;
			// f9a5513bd6, chore(release): prepare 0.14.0.
			attribute :>> changelogFolded = true;
		}

		part :>> localGate {
			doc /* `.NET client tests` fails on Linux, macOS and Windows in #3209 at this head; #3212 holds the fix. Nothing read says the local gate ran on this head, so `checkedHead` has no value. */
			attribute :>> dotnetClientSuiteGreen = false;
		}

		part :>> rehearsal {
			// CircleCI workflow 63963632-68fb-4f50-bf02-fd93b6ddd1f0: 30 of 30.
			attribute :>> rehearsedHead = "a8a1082f4d";
			attribute :>> onReleaseBranch = true;
			attribute :>> jobsRun = 30;
			attribute :>> jobsFailed = 0;
			// 5efa4d6112 and 1560d5b6cf (gates, race, coverage), 9367594554 three
			// times (race; cancelled; `Python client tests`, fixed by #3204).
			attribute :>> runsBeforeGreen = 5;
		}

		part :>> pullRequest {
			attribute :>> pullRequestHead = "a8a1082f4d";
			// Opened against develop; re-pointed to main at 04:53:17Z on 2026-12-19.
			attribute :>> baseAtOpen = "develop";
			attribute :>> openedAsDraft = false;
			// `.NET client tests` on three hosts, and the `Build and test` roll-up.
			attribute :>> checksFailed = 4;
			// An action output with no binding aborts a state run: raised by the
			// review after the green rehearsal; its fix is being prepared.
			attribute :>> reviewFindingsOpen = 1;
			attribute :>> reviewFindingsAfterRehearsal = 1;
		}

		part :>> conduct {
			// 39 CircleCI jobs and 19 GitHub workflows on develop and on the branch;
			// #3191 adds a node to `go-race-test`, not a job. No `xlarge` in the config.
			attribute :>> ciJobsAdded = 0;
			attribute :>> executorsAboveLarge = 0;
			// #3209 was closed and reopened at 05:06Z; pr.yml runs on a reopened pull request.
			attribute :>> ciRunsStarted = 1;
			// No v0.14.0 tag exists.
			attribute :>> tagsOrPublicationsWithoutApproval = 0;
		}
	}
}
