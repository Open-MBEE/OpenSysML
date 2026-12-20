package Release0140 {
	doc /* The record of the 0.14.0 release as read on 2026-12-19, before the tag, with the release pull request #3209 open. Only what was read from a run, a pull request or the branch is valued; the rest stays undecided. See ../release-procedure.md. */

	private import ReleaseProcedure::*;

	part release : ReleaseRecord {
		attribute :>> version = "0.14.0";
		// origin/release/0.14.0, after #3212 and #3213 merged into it.
		attribute :>> head = "3a973e38f2";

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

		part :>> rehearsal {
			// CircleCI workflow 63963632-68fb-4f50-bf02-fd93b6ddd1f0: 30 of 30, on the head
			// before #3212 and #3213. No `release` workflow has run on the branch since.
			attribute :>> rehearsedHead = "a8a1082f4d";
			attribute :>> onReleaseBranch = true;
			attribute :>> jobsRun = 30;
			attribute :>> jobsFailed = 0;
			// 5efa4d6112 and 1560d5b6cf (gates, race, coverage), 9367594554 three
			// times (race; cancelled; `Python client tests`, fixed by #3204).
			attribute :>> runsBeforeGreen = 5;
		}

		part :>> pullRequest {
			attribute :>> pullRequestHead = "3a973e38f2";
			// Opened against develop; re-pointed to main at 04:53:17Z on 2026-12-19.
			attribute :>> baseAtOpen = "develop";
			attribute :>> openedAsDraft = false;
			doc /* `checksFailed` is not valued. pr.yml run 13582 (50495932557) on this head was cancelled within a minute: every job is cancelled, and GitHub shows the `Build and test` roll-up failed for it, from the cancel. At 8440743766 67 checks passed and none failed; at a8a1082f4d four failed. */
			// An action output with no binding aborts a state run: raised by the
			// review after the green rehearsal and fixed by #3213, merged as this head.
			attribute :>> reviewFindingsOpen = 0;
			attribute :>> reviewFindingsAfterRehearsal = 1;
		}

		part :>> conduct {
			// 39 CircleCI jobs and 19 GitHub workflows on develop and on the branch;
			// #3191 adds a node to `go-race-test`, not a job. No `xlarge` in the config.
			attribute :>> ciJobsAdded = 0;
			attribute :>> executorsAboveLarge = 0;
			doc /* Five runs on #3209, each started by devin-ai-integration[bot]; GitHub names the app, not the session. The reopen at 05:06Z started pr.yml run 13561 (50446972408, failed after 54 minutes), validate-action.yml run 1431 (50446972370) and a pip-cache.yml run (50446972384). Two are re-runs: attempt 2 of pr.yml run 13560 (50445718980, the develop-base run) at 05:01Z, cancelled, and attempt 2 of run 13561 at 06:15Z, which failed the four checks #3212 fixed. */
			attribute :>> ciRunsStarted = 5;
			// No v0.14.0 tag exists.
			attribute :>> tagsOrPublicationsWithoutApproval = 0;
		}
	}
}
