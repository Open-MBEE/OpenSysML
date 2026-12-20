package hygiene

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// These tests hold the ci:rebaseline workflow to its guards: the label, the same-repository head, the generated-path allowlist,
// every recorder, the movement check, a re-record over each merge it pushes, and the branch's code kept in jobs that write nothing.

type rebaselineWorkflow struct {
	On          yaml.Node             `yaml:"on"`
	Permissions map[string]string     `yaml:"permissions"`
	Env         map[string]string     `yaml:"env"`
	Jobs        map[string]actionsJob `yaml:"jobs"`
}

// The jobs that run the branch's recorders, the ones that push what they recorded, and the one that reports.
var (
	rebaselineRecordJobs = []string{"record", "record-again"}
	rebaselinePushJobs   = []string{"push", "push-again"}
)

const rebaselineReportJob = "report"

const (
	rebaselineWorkflowPath = "../../.github/workflows/rebaseline.yml"
	rebaselineRecordAction = "./.github/actions/rebaseline-record"
	rebaselineMergeScript  = "rebaseline-merge.sh"
	// rebaselineMergeRun is how a step runs develop's copy of the merge script on a head.
	rebaselineMergeRun    = `"$RUNNER_TEMP/` + rebaselineMergeScript + `" "$`
	rebaselineApplyScript = "rebaseline-apply.sh"
	// rebaselineOutsideScript is the one statement of what the merge, the recorders and the patch may touch.
	rebaselineOutsideScript = "rebaseline-outside.sh"
	trainingExpectation     = "tests/corpus/testdata/training_examples_expected.txt"
)

func loadRebaselineWorkflow(t *testing.T) (rebaselineWorkflow, actionsJob) {
	t.Helper()
	raw, err := os.ReadFile(rebaselineWorkflowPath)
	if err != nil {
		t.Fatalf("read %s: %v", rebaselineWorkflowPath, err)
	}
	var workflow rebaselineWorkflow
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatalf("parse %s: %v", rebaselineWorkflowPath, err)
	}
	for _, name := range slices.Concat(rebaselineRecordJobs, rebaselinePushJobs, []string{rebaselineReportJob}) {
		if _, ok := workflow.Jobs[name]; !ok {
			t.Fatalf("%s has no %s job", rebaselineWorkflowPath, name)
		}
	}
	if len(workflow.Jobs) != 5 {
		t.Fatalf("%s has %d jobs; these tests know which of five runs the branch's code and which writes", rebaselineWorkflowPath, len(workflow.Jobs))
	}
	return workflow, workflow.Jobs["record"]
}

// loadRebaselineRecord is the steps of the action that records one merge.
func loadRebaselineRecord(t *testing.T) []actionsStep {
	t.Helper()
	path := filepath.Join("../..", rebaselineRecordAction, "action.yml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var action struct {
		Runs struct {
			Steps []actionsStep `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(raw, &action); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return action.Runs.Steps
}

// rebaselineScript is the text of one of the scripts the workflow copies from develop.
func rebaselineScript(t *testing.T, name string) string {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("../../scripts", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(script)
}

// rebaselineRuns is every script the workflow runs: its jobs' steps, the record action's, and the merge,
// apply and allowed-paths scripts.
func rebaselineRuns(t *testing.T, workflow rebaselineWorkflow) string {
	t.Helper()
	runs := []string{rebaselineScript(t, rebaselineMergeScript), rebaselineScript(t, rebaselineApplyScript), rebaselineScript(t, rebaselineOutsideScript)}
	steps := loadRebaselineRecord(t)
	for _, name := range []string{"record", "push", rebaselineReportJob} {
		steps = slices.Concat(steps, workflow.Jobs[name].Steps)
	}
	for _, step := range steps {
		runs = append(runs, step.Run)
	}
	return strings.Join(runs, "\n")
}

func TestRebaselineRunsOnTheLabelOfARepositoryBranchOnly(t *testing.T) {
	workflow, _ := loadRebaselineWorkflow(t)
	var triggers map[string]struct {
		Types []string `yaml:"types"`
	}
	if err := workflow.On.Decode(&triggers); err != nil {
		t.Fatalf("decode on: %v", err)
	}
	// pull_request_target: GitHub creates no pull_request run for a pull request in conflict with develop.
	if len(triggers) != 1 || len(triggers["pull_request_target"].Types) != 1 || triggers["pull_request_target"].Types[0] != "labeled" {
		t.Fatalf("rebaseline.yml triggers on %v, want pull_request_target [labeled] alone", triggers)
	}
	// The first job and the report guard themselves; every other job needs the first, so it is skipped with it.
	for _, name := range []string{"record", rebaselineReportJob} {
		job := workflow.Jobs[name]
		if !strings.Contains(job.If, "github.event.label.name == 'ci:rebaseline'") {
			t.Errorf("job %s does not guard on the ci:rebaseline label: %q", name, job.If)
		}
		if !strings.Contains(job.If, "github.event.pull_request.head.repo.full_name == github.repository") {
			t.Errorf("job %s does not refuse a fork's branch: %q", name, job.If)
		}
	}
	for name, needs := range map[string]string{"push": "record", "record-again": "push", "push-again": "record-again"} {
		job := workflow.Jobs[name]
		if !slices.Contains(job.needs(), needs) || strings.Contains(job.If, "always()") {
			t.Errorf("job %s (needs %v, if: %q) runs though %s did not", name, job.needs(), job.If, needs)
		}
	}
	if len(workflow.Permissions) != 1 || workflow.Permissions["contents"] != "read" {
		t.Errorf("workflow permissions %v, want contents: read alone", workflow.Permissions)
	}
	want := map[string]map[string]string{rebaselineReportJob: {"pull-requests": "write", "statuses": "write"}}
	for _, name := range rebaselineRecordJobs {
		want[name] = map[string]string{"contents": "read"}
	}
	for _, name := range rebaselinePushJobs {
		want[name] = map[string]string{"actions": "read", "contents": "write"}
	}
	for name, permissions := range want {
		if got := workflow.Jobs[name].Permissions; len(got) != len(permissions) {
			t.Errorf("job %s permissions %v, want %v", name, got, permissions)
		} else {
			for scope, access := range permissions {
				if got[scope] != access {
					t.Errorf("job %s permissions %v, want %v", name, got, permissions)
				}
			}
		}
	}
}

// stepText is everything of a step an expression or a command can sit in.
func stepText(step actionsStep) string {
	text := []string{step.Uses, step.Run, step.If, step.Dir}
	for _, values := range []map[string]string{step.With, step.Env} {
		for _, key := range slices.Sorted(maps.Keys(values)) {
			text = append(text, key, values[key])
		}
	}
	return strings.Join(text, "\n")
}

// The recorders are the labelled branch's code. The jobs that run them hold nothing that writes to the
// repository; the jobs that do run develop's scripts alone and take what was recorded as a patch.
func TestRebaselineKeepsTheBranchsCodeFromWhatWrites(t *testing.T) {
	workflow, _ := loadRebaselineWorkflow(t)
	for name, job := range workflow.Jobs {
		for _, step := range job.Steps {
			if strings.HasPrefix(step.Uses, "actions/checkout@") && step.With["persist-credentials"] != "false" {
				t.Errorf("job %s step %q leaves the token in the clone", name, step.Name)
			}
			if step.With["token"] != "" {
				t.Errorf("job %s step %q is given a token", name, step.Name)
			}
		}
	}
	for _, name := range rebaselineRecordJobs {
		job := workflow.Jobs[name]
		for key, value := range job.Env {
			if strings.Contains(value, "secrets.") || strings.Contains(value, "github.token") {
				t.Errorf("job %s holds %s beside the branch's recorders", name, key)
			}
		}
		recorded := false
		for _, step := range job.Steps {
			for _, credential := range []string{"secrets.", "github.token", "GH_TOKEN", "GITHUB_TOKEN", "git push"} {
				if strings.Contains(stepText(step), credential) {
					t.Errorf("job %s step %q reads %s beside the branch's recorders", name, step.Name, credential)
				}
			}
			recorded = recorded || step.Uses == rebaselineRecordAction
		}
		if !recorded {
			t.Errorf("job %s does not run %s", name, rebaselineRecordAction)
		}
	}
	for _, step := range loadRebaselineRecord(t) {
		for _, credential := range []string{"secrets.", "github.token", "GH_TOKEN", "GITHUB_TOKEN", "git push"} {
			if strings.Contains(stepText(step), credential) {
				t.Errorf("record step %q reads %s", step.Name, credential)
			}
		}
	}
	if workflow.Env["GH_TOKEN"] != "" || workflow.Env["GITHUB_TOKEN"] != "" {
		t.Error("the workflow gives every job a token")
	}

	// A job that writes checks out develop alone, with the head in a worktree outside it as data: a step run
	// in the worktree runs develop's copies outside it, and a step run in develop's tree does not reach into it.
	const worktree = "${{ runner.temp }}/branch"
	fromTree := regexp.MustCompile(`(^|[\s(|;&"'])(\./|make\s|go\s|python3?\s|bash\s|sh\s|npm\s|npx\s|node\s|source\s|\. )|GITHUB_WORKSPACE|github\.workspace`)
	for _, name := range slices.Concat(rebaselinePushJobs, []string{rebaselineReportJob}) {
		added := false
		for _, step := range workflow.Jobs[name].Steps {
			use, _, _ := strings.Cut(step.Uses, "@")
			switch use {
			case "", "actions/setup-go":
			case "actions/download-artifact":
				// The artifact is the branch's to fill; a job that pushes takes it through develop's bounded fetch.
				if name != rebaselineReportJob {
					t.Errorf("job %s step %q extracts the recorders' artifact unbounded", name, step.Name)
				}
			case "actions/checkout":
				if step.With["ref"] != "develop" || step.With["path"] != "" {
					t.Errorf("job %s step %q checks out %q at %q beside a token that writes, not develop", name, step.Name, step.With["ref"], step.With["path"])
				}
			default:
				t.Errorf("job %s step %q uses %s beside a token that writes", name, step.Name, step.Uses)
			}
			switch step.Dir {
			case worktree:
				if treeScript.MatchString(step.Run) || fromTree.MatchString(step.Run) {
					t.Errorf("job %s step %q runs something of the branch's tree beside a token that writes", name, step.Name)
				}
			case "":
				run := strings.Replace(step.Run, `git worktree add -q --detach "$RUNNER_TEMP/branch" "$HEAD"`, "", 1)
				added = added || run != step.Run
				if strings.Contains(run, "/branch") {
					t.Errorf("job %s step %q reaches into the branch's tree from develop's", name, step.Name)
				}
			default:
				t.Errorf("job %s step %q runs in %q", name, step.Name, step.Dir)
			}
		}
		if name != rebaselineReportJob && !added {
			t.Errorf("job %s does not add the head as a worktree outside develop's", name)
		}
	}
	for _, step := range workflow.Jobs[rebaselineReportJob].Steps {
		if strings.HasPrefix(step.Uses, "actions/checkout@") {
			t.Errorf("the report job checks the branch out: step %q", step.Name)
		}
	}

	for _, name := range rebaselinePushJobs {
		var order []string
		for _, step := range workflow.Jobs[name].Steps {
			switch {
			case strings.HasPrefix(step.Run, `scripts/rebaseline-fetch.sh "$RECORDED" "$RUNNER_TEMP/recorded" `):
				if strings.Contains(stepText(step), "secrets.") || step.Env["GH_TOKEN"] != "${{ github.token }}" || len(step.Env) != 1 {
					t.Errorf("job %s step %q does not fetch the artifact with the job's own token alone", name, step.Name)
				}
				order = append(order, "fetch")
			case strings.Contains(step.Run, "git merge-base --is-ancestor \"$theirs\" origin/develop"):
				order = append(order, "develop")
			case strings.Contains(step.Run, `cp scripts/`):
				for _, script := range []string{rebaselineMergeScript, rebaselineOutsideScript, rebaselineApplyScript} {
					if !strings.Contains(step.Run, ` scripts/`+script+` `) {
						t.Errorf("job %s does not copy develop's %s", name, script)
					}
				}
				order = append(order, "install")
			case strings.Contains(step.Run, rebaselineMergeRun):
				if !strings.Contains(step.Run, `"$HEAD" "${{ steps.develop.outputs.theirs }}"`) {
					t.Errorf("job %s does not merge the develop the recorders merged: %q", name, step.Run)
				}
				order = append(order, "merge")
			case strings.Contains(step.Run, `"$RUNNER_TEMP/`+rebaselineApplyScript+`" "$RUNNER_TEMP/recorded/`):
				if !strings.HasSuffix(step.Run, ` "$(head -c 41 "$RUNNER_TEMP/recorded/tree")"`) {
					t.Errorf("job %s does not hold its merge to the tree the recorders ran over: %q", name, step.Run)
				}
				order = append(order, "apply")
			case strings.Contains(step.Run, "remote push origin "):
				if strings.Count(stepText(step), "secrets.") != 1 || !strings.Contains(step.Env["TOKEN"], "secrets.REBASELINE_TOKEN || github.token") {
					t.Errorf("job %s step %q is not the one given the token that pushes", name, step.Name)
				}
				order = append(order, "push")
			default:
				if strings.Contains(stepText(step), "secrets.") || strings.Contains(stepText(step), "github.token") {
					t.Errorf("job %s step %q holds a token and does not push", name, step.Name)
				}
			}
		}
		if want := []string{"fetch", "develop", "install", "merge", "apply", "push"}; !slices.Equal(order, want) {
			t.Errorf("job %s runs %v, want %v", name, order, want)
		}
	}

	apply := rebaselineScript(t, rebaselineApplyScript)
	for _, want := range []string{
		`"$(git rev-parse 'HEAD^{tree}')" != "$tree"`,
		`git apply --cached`,
		`"$outside" "$GENERATED_PATHS"$'\n'"$DOC_COUNT_PATHS"`,
		trainingExpectation,
		`$2 != "100644" && $2 != "000000"`,
	} {
		if !strings.Contains(apply, want) {
			t.Errorf("%s does not hold the patch to %q", rebaselineApplyScript, want)
		}
	}
	for _, runs := range []string{"git apply --index", "git apply --3way", "git am ", "git checkout -- ", "patch -p"} {
		if strings.Contains(apply, runs) {
			t.Errorf("%s writes the patch to the working tree before it is checked: %q", rebaselineApplyScript, runs)
		}
	}
}

func TestRebaselineConflictAllowlistIsGeneratedPathsOnly(t *testing.T) {
	workflow, _ := loadRebaselineWorkflow(t)
	generated := strings.Fields(workflow.Env["GENERATED_PATHS"])
	if len(generated) == 0 {
		t.Fatal("GENERATED_PATHS is empty")
	}
	for _, path := range generated {
		if path == trainingExpectation {
			t.Errorf("GENERATED_PATHS names %s, which is asserted clean and never re-recorded", path)
		}
		if strings.HasPrefix(path, "tests/corpus/testdata/") && !strings.HasSuffix(path, "_expected.txt") {
			t.Errorf("GENERATED_PATHS names %s, not an expectation", path)
		}
	}
	for _, want := range []string{
		"docs/project/api-json-differential-baseline.json",
		"internal/semantic/metamodel/derived_census_baseline.json",
		"internal/semantic/metamodel/derived_census_records.tsv",
		"internal/translate/export/testdata/structure_differential_expected.txt",
		"docs/project/library-and-prefix-sweep-outcomes.txt",
		"tests/corpus/testdata/corpus_roundtrip_expected.txt",
		"tests/corpus/testdata/api_json_roundtrip_expected.txt",
		"tests/corpus/testdata/pilot_corpora_expected.txt",
		"tests/corpus/testdata/spec_examples_expected.txt",
		"tests/export/testdata/convert",
		"api/proto/sysml.pb.go",
	} {
		found := false
		for _, path := range generated {
			found = found || path == want
		}
		if !found {
			t.Errorf("GENERATED_PATHS does not list %s", want)
		}
	}
	runs := rebaselineRuns(t, workflow)
	if !strings.Contains(rebaselineScript(t, rebaselineOutsideScript), "*/testdata/*.sysml|*/testdata/*.kerml|*/testdata/*.ttl) ok=0") {
		t.Errorf("%s does not refuse to treat a source fixture under a golden directory as generated", rebaselineOutsideScript)
	}
	// The merge, the recorders' change check and the patch are all held to that one script.
	if !strings.Contains(rebaselineScript(t, rebaselineMergeScript), `"$outside" "$GENERATED_PATHS" <<< "$conflicts"`) {
		t.Errorf("%s does not settle conflicts through %s", rebaselineMergeScript, rebaselineOutsideScript)
	}
	checked := false
	for _, step := range loadRebaselineRecord(t) {
		checked = checked || strings.Contains(step.Run, `"$RUNNER_TEMP/`+rebaselineOutsideScript+`" "$GENERATED_PATHS"$'\n'"$DOC_COUNT_PATHS" <<< "$changed"`)
	}
	if !checked {
		t.Errorf("the record action does not check what changed through develop's %s", rebaselineOutsideScript)
	}
	if !strings.Contains(runs, trainingExpectation) || !strings.Contains(runs, "never re-recorded") {
		t.Error("no step fails the run when the recorders change the training expectation")
	}
	if strings.Contains(runs, "-update-training") {
		t.Error("a step re-records the training expectation")
	}
}

func TestRebaselineRunsEveryRecorderThenChecksTheMovement(t *testing.T) {
	workflow, job := loadRebaselineWorkflow(t)
	runs := rebaselineRuns(t, workflow)
	for _, recorder := range []string{
		"make stdlib-snapshot",
		"make proto-buf proto-ts proto-rust python-proto proto-csharp",
		"go run -C tools ./cmd/pilot-apijson-diff -update -pilot-record build/pilot-apijson-record",
		"go run -C tools ./cmd/derived-census -update -recorded-pilot ||",
		"go run -C tools ./cmd/derived-census -update\n",
		"-update-pilot-corpora", "-update-spec-examples", "-update-pssm-migration",
		"-update-corpus-roundtrip", "-update-api-json-roundtrip",
		"-update-structure-differential", "-update-library-prefix-sweep",
		"go test -count=1 ./tests/export -run ",
		"make docs-counts",
		"scripts/rebaseline-movement.py",
		"--remove-label",
		"gh pr comment",
		"/statuses/",
	} {
		if !strings.Contains(runs, recorder) {
			t.Errorf("no step runs %q", recorder)
		}
	}
	corpora, stubs := false, false
	for _, step := range job.Steps {
		corpora = corpora || step.Uses == "./.github/actions/corpora"
		stubs = stubs || step.Uses == pipInstallAction && strings.Contains(step.With["packages"], "grpcio-tools==")
	}
	report := workflow.Jobs[rebaselineReportJob]
	if !strings.Contains(report.If, "always()") {
		t.Errorf("the report job must run whatever the outcome, got if: %q", report.If)
	}
	for _, name := range slices.Concat(rebaselineRecordJobs, rebaselinePushJobs) {
		if !slices.Contains(report.needs(), name) {
			t.Errorf("the report job does not wait for %s", name)
		}
	}
	// download-artifact extracts a pattern's only match into the path itself, so each summary is fetched by
	// name into the directory the comment reads it from.
	for _, artifact := range []string{"rebaseline-record", "rebaseline-record-again"} {
		directory := "${{ runner.temp }}/recorded/" + artifact
		fetched := false
		for _, step := range report.Steps {
			if !strings.HasPrefix(step.Uses, "actions/download-artifact@") {
				continue
			}
			if step.With["pattern"] != "" || step.With["name"] == "" {
				t.Errorf("report step %q does not fetch one artifact by name", step.Name)
			}
			fetched = fetched || step.With["name"] == artifact && step.With["path"] == directory && strings.Contains(step.If, "always()")
		}
		if !fetched {
			t.Errorf("the report job does not fetch %s into %s whatever the outcome", artifact, directory)
		}
		read := false
		for _, step := range report.Steps {
			read = read || strings.Contains(step.Run, `$RUNNER_TEMP/recorded/`+artifact+`/rebaseline-summary.md`)
		}
		if !read {
			t.Errorf("the report job does not read the summary of %s where it is fetched", artifact)
		}
	}
	for _, step := range report.Steps {
		if (strings.Contains(step.Run, "--remove-label") || strings.Contains(step.Run, "gh pr comment")) && !strings.Contains(step.If, "always()") {
			t.Errorf("step %q must run whatever the outcome, got if: %q", step.Name, step.If)
		}
	}
	if !corpora {
		t.Error("the corpora are not provisioned through .github/actions/corpora")
	}
	if !stubs {
		t.Errorf("no step installs a pinned grpcio-tools through %s", pipInstallAction)
	}
	record := loadRebaselineRecord(t)
	for i, step := range record {
		if strings.Contains(step.Run, "rebaseline-movement.py") {
			for _, later := range record[i+1:] {
				if strings.Contains(later.Run, "-update") || strings.Contains(later.Run, "make docs-counts") {
					t.Errorf("recorder step %q runs after the movement check", later.Name)
				}
			}
			for _, earlier := range record[:i] {
				if strings.Contains(earlier.Run, "git commit") {
					t.Errorf("step %q commits before the movement check", earlier.Name)
				}
			}
		}
	}
}

// Each push is of one merge the recorders ran over, and the second only when the branch or develop moved under the first.
func TestRebaselinePushesWhatWasRecordedOverEachMerge(t *testing.T) {
	workflow, record := loadRebaselineWorkflow(t)
	var order []string
	for _, step := range record.Steps {
		switch {
		case strings.Contains(step.Run, rebaselineMergeRun):
			order = append(order, "merge")
		case step.Uses == rebaselineRecordAction:
			order = append(order, "record")
		case strings.Contains(step.Run, `git diff --binary --full-index --no-renames "$MERGED" HEAD > "$RUNNER_TEMP/recorded/rebaseline.patch"`):
			if !strings.Contains(step.Run, `echo "$THEIRS" > "$RUNNER_TEMP/recorded/theirs"`) || !strings.Contains(step.Run, `git rev-parse "$MERGED^{tree}" > "$RUNNER_TEMP/recorded/tree"`) {
				t.Errorf("step %q does not name the develop and the merged tree the patch was recorded over", step.Name)
			}
			order = append(order, "patch")
		case strings.HasPrefix(step.Uses, "actions/upload-artifact@"):
			if step.With["name"] != "rebaseline-${{ github.job }}" {
				t.Errorf("the patch is handed on as %q, not under the name of the job that recorded it", step.With["name"])
			}
			order = append(order, "upload")
		}
	}
	if want := []string{"merge", "record", "patch", "upload"}; !slices.Equal(order, want) {
		t.Errorf("the record job runs %v, want %v", order, want)
	}

	// The second pair of jobs is the first pair's steps over the head the first push found.
	pairs := []struct{ record, push, recorded, last string }{
		{"record", "push", "rebaseline-record", "false"},
		{"record-again", "push-again", "rebaseline-record-again", "true"},
	}
	for _, pair := range pairs {
		push := workflow.Jobs[pair.push]
		if !slices.Contains(push.needs(), pair.record) || push.Env["RECORDED"] != pair.recorded || push.Env["LAST"] != pair.last {
			t.Errorf("job %s (needs %v, env %v) does not push what %s recorded", pair.push, push.needs(), push.Env, pair.record)
		}
		if push.Env["HEAD"] != workflow.Jobs[pair.record].Env["HEAD"] {
			t.Errorf("job %s merges %q, but %s recorded over %q", pair.push, push.Env["HEAD"], pair.record, workflow.Jobs[pair.record].Env["HEAD"])
		}
		fetched := false
		for _, step := range push.Steps {
			fetched = fetched || step.Run == `scripts/rebaseline-fetch.sh "$RECORDED" "$RUNNER_TEMP/recorded" rebaseline.patch theirs tree rebaseline-summary.md`
		}
		if !fetched {
			t.Errorf("job %s does not fetch the patch its record job handed on", pair.push)
		}
	}
	for _, pair := range [][2]string{{"record", "record-again"}, {"push", "push-again"}} {
		first, again := workflow.Jobs[pair[0]].Steps, workflow.Jobs[pair[1]].Steps
		if !slices.EqualFunc(first, again, func(a, b actionsStep) bool { return stepText(a) == stepText(b) && a.ID == b.ID && a.Name == b.Name }) {
			t.Errorf("job %s does not run the steps of %s", pair[1], pair[0])
		}
	}
	if workflow.Jobs["record"].Env["HEAD"] != "${{ github.event.pull_request.head.sha }}" {
		t.Errorf("the first merge is of %q, not the head the label was applied to", workflow.Jobs["record"].Env["HEAD"])
	}
	const restart = "needs.push.outputs.restart"
	again := workflow.Jobs["record-again"]
	if again.If != restart || again.Env["HEAD"] != "${{ "+restart+" }}" {
		t.Errorf("the second merge runs if %q over %q, want only when the first push was held back, from the branch's new head", again.If, again.Env["HEAD"])
	}
	if workflow.Jobs["push"].Outputs["restart"] != "${{ steps.push.outputs.restart }}" {
		t.Error("the first push job does not hand on the head to start again from")
	}
	for _, step := range workflow.Jobs["push"].Steps {
		if step.ID != "push" {
			continue
		}
		if !strings.Contains(step.Run, `"$(git rev-parse FETCH_HEAD)" = "$HEAD"`) {
			t.Error("the push does not tell a moved branch from any other refusal")
		}
		if !strings.Contains(step.Run, "git merge-tree --write-tree HEAD origin/develop") {
			t.Error("the push does not look for a conflict with the develop of the moment")
		}
		if !strings.Contains(step.Run, `[ "$LAST" = true ]`) {
			t.Error("the second push starts a third merge")
		}
	}
}

// tests/export is re-recorded by name, so the names are held to the tests that record: the callers of checkGolden.
func TestRebaselineNamesEveryExportRecorder(t *testing.T) {
	workflow, _ := loadRebaselineWorkflow(t)
	named := regexp.MustCompile(`go test -count=1 \./tests/export -run '\^\(([A-Za-z|]+)\)\$' -update\n`).FindStringSubmatch(rebaselineRuns(t, workflow))
	if named == nil {
		t.Fatal("no step re-records tests/export through an anchored -run alternation")
	}
	got := strings.Split(named[1], "|")
	slices.Sort(got)

	files, err := filepath.Glob("../export/*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("tests/export test files: %v, %v", files, err)
	}
	var want []string
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range parsed.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			records := false
			ast.Inspect(fn.Body, func(node ast.Node) bool {
				if call, ok := node.(*ast.CallExpr); ok {
					if callee, ok := call.Fun.(*ast.Ident); ok && callee.Name == "checkGolden" {
						records = true
					}
				}
				return !records
			})
			if !records {
				continue
			}
			if !strings.HasPrefix(fn.Name.Name, "Test") {
				t.Errorf("%s: %s calls checkGolden but is no test, so the tests reaching it cannot be named", file, fn.Name.Name)
				continue
			}
			want = append(want, fn.Name.Name)
		}
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(source), "*update") && filepath.Base(file) != "golden_test.go" {
			t.Errorf("%s reads -update outside checkGolden, so a recorder may go unnamed", file)
		}
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("rebaseline re-records tests/export through %v, but the tests that record are %v", got, want)
	}
}

// treeScript matches a step running a script or a make target of the working tree, not develop's copy outside it.
var treeScript = regexp.MustCompile(`(^|[\s(|;&])(\./)?scripts/|(^|[\s(|;&])make\s`)

const (
	rebaselineScriptsScript = "rebaseline-scripts.sh"
	// rebaselineDevelopsScripts and rebaselineBranchsScripts are how a step makes the tree's scripts and
	// actions develop's, and the branch's again.
	rebaselineDevelopsScripts = `"$RUNNER_TEMP/` + rebaselineScriptsScript + `" develop "$`
	rebaselineBranchsScripts  = `"$RUNNER_TEMP/` + rebaselineScriptsScript + `" branch "${{ inputs.theirs }}"`
)

// The record job provisions the corpora and tools recorded against, so no script or local action it runs is the labelled
// branch's (the recorders alone are): each runs between the step that makes them develop's and the one that puts the branch's back.
func TestRebaselineRunsDevelopsScriptsAndActionsOnly(t *testing.T) {
	_, job := loadRebaselineWorkflow(t)
	develops, installed := false, false
	for _, step := range job.Steps {
		if strings.Contains(step.Run, `cp "$RUNNER_TEMP/develop/scripts/`) && strings.Contains(step.Run, `/scripts/`+rebaselineScriptsScript+`" "$RUNNER_TEMP/"`) {
			installed = true
		}
		merge := strings.Index(step.Run, rebaselineMergeRun)
		swap := strings.Index(step.Run, rebaselineDevelopsScripts)
		switch {
		case swap >= 0 && swap > merge:
			if !installed {
				t.Errorf("step %q runs %s before it is copied from develop", step.Name, rebaselineScriptsScript)
			}
			develops = true
			continue
		case merge >= 0 || strings.Contains(step.Run, "git reset") || strings.HasPrefix(step.Uses, "actions/checkout@"):
			// The tree is the branch's again; a record step has put the branch's back itself.
			develops = false
			continue
		}
		local := strings.HasPrefix(step.Uses, "./")
		if (local || treeScript.MatchString(step.Run)) && !develops {
			t.Errorf("step %q runs a script or action of the tree while it is the branch's", step.Name)
		}
		if step.Uses == rebaselineRecordAction {
			develops = false
		}
	}
	if !installed {
		t.Errorf("no step copies develop's %s out of the tree", rebaselineScriptsScript)
	}

	record := loadRebaselineRecord(t)
	back := -1
	for i, step := range record {
		if strings.Contains(step.Run, rebaselineBranchsScripts) {
			back = i
		}
	}
	if back < 0 {
		t.Fatalf("the record action never puts the branch's scripts back: no step runs %s", rebaselineBranchsScripts)
	}
	for _, later := range record[back+1:] {
		if later.Uses != "" || treeScript.MatchString(later.Run) {
			t.Errorf("record step %q runs a script or action of the tree once it is the branch's again", later.Name)
		}
	}
	committed := false
	for _, earlier := range record[:back] {
		committed = committed || strings.Contains(earlier.Run, "git add") || strings.Contains(earlier.Run, "git commit")
	}
	if committed {
		t.Error("the record action stages or commits while the tree holds develop's scripts")
	}
	for _, want := range []string{"git add -N .", "git commit"} {
		found := false
		for _, later := range record[back+1:] {
			found = found || strings.Contains(later.Run, want)
		}
		if !found {
			t.Errorf("no record step runs %q over the branch's own scripts", want)
		}
	}
}

// loadActionSteps is the steps of a local composite action and the default of its save input.
func loadActionSteps(t *testing.T, action string) ([]actionsStep, string) {
	t.Helper()
	path := filepath.Join("../..", action, "action.yml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	var parsed struct {
		Inputs map[string]struct {
			Default string `yaml:"default"`
		} `yaml:"inputs"`
		Runs struct {
			Steps []actionsStep `yaml:"steps"`
		} `yaml:"runs"`
	}
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	return parsed.Runs.Steps, parsed.Inputs["save"].Default
}

// A pull_request_target job runs a pull request's code in develop's cache scope, so no step of one can
// save a cache: an entry saved when the job ends would hold whatever that code left behind.
func TestRebaselineSavesNoCache(t *testing.T) {
	workflow, _ := loadRebaselineWorkflow(t)
	var triggers map[string]yaml.Node
	if err := workflow.On.Decode(&triggers); err != nil {
		t.Fatalf("decode on: %v", err)
	}
	if _, target := triggers["pull_request_target"]; !target {
		t.Fatal("rebaseline.yml no longer runs on pull_request_target; this test holds its jobs to that trigger's cache scope")
	}
	walk := cacheSaveWalk{t: t, seen: map[string]bool{}}
	for name, job := range workflow.Jobs {
		walk.steps("job "+name, job.Steps, "", false)
	}
	// The walk is over something: the actions that cache are reached, and their saves are the skipped ones.
	for _, action := range []string{corporaAction, fumlSuiteAction, aptInstallAction, pipInstallAction, pilotValidatorAction} {
		if !walk.seen[action+" save false"] {
			t.Errorf("the walk did not reach %s with save false", action)
		}
	}
	if walk.skipped < 5 {
		t.Errorf("the walk found %d save steps skipped for save false, want one in each of five actions at least", walk.skipped)
	}
}

// cacheSaveWalk reads every step a job reaches, through each local action it uses and those they use.
type cacheSaveWalk struct {
	t       *testing.T
	seen    map[string]bool
	skipped int
}

// steps reports each step that can save a cache; save is what the action holding them was given, "" in a job.
func (w *cacheSaveWalk) steps(where string, steps []actionsStep, save string, inAction bool) {
	for _, step := range steps {
		use, _, _ := strings.Cut(step.Uses, "@")
		switch {
		case use == "":
		case use == "actions/checkout" || use == "actions/cache/restore" || use == "actions/upload-artifact" || use == "actions/download-artifact":
		case use == "actions/cache" || use == "actions/cache/save":
			gated := strings.HasSuffix(step.If, "inputs.save == 'true'") || strings.HasPrefix(step.If, "inputs.save == 'true' && ")
			if !inAction || !gated || save != "false" {
				w.t.Errorf("%s step %q saves a cache: save is %q, if: %q", where, step.Name, save, step.If)
				continue
			}
			w.skipped++
			if use == "actions/cache" && !restoreOnlyTwin(steps, step) {
				w.t.Errorf("%s step %q has no restore-only twin of its path and key for save false", where, step.Name)
			}
		case use == "actions/setup-go":
			// setup-go caches unless told not to.
			if step.With["cache"] != "false" {
				w.t.Errorf("%s step %q sets up Go with cache %q, want false", where, step.Name, step.With["cache"])
			}
		case use == "actions/setup-node":
			// setup-node caches for a package manager package.json names unless told not to.
			if step.With["cache"] != "" || step.With["package-manager-cache"] != "false" {
				w.t.Errorf("%s step %q sets up Node with cache %q and package-manager-cache %q, want none and false", where, step.Name, step.With["cache"], step.With["package-manager-cache"])
			}
		case strings.HasPrefix(use, "actions/setup-"):
			if step.With["cache"] != "" {
				w.t.Errorf("%s step %q caches %q", where, step.Name, step.With["cache"])
			}
		case strings.HasPrefix(use, "./"):
			inner, passed := loadActionSteps(w.t, use)
			if given, ok := step.With["save"]; ok {
				passed = given
			}
			if passed == "${{ inputs.save }}" && inAction {
				passed = save
			}
			if key := use + " save " + passed; !w.seen[key] {
				w.seen[key] = true
				w.steps(where+" > "+use, inner, passed, true)
			}
		default:
			w.t.Errorf("%s step %q uses %s, which this test does not know to save no cache", where, step.Name, use)
		}
	}
}

// restoreOnlyTwin reports whether a caching step has a restore of its path and key for when save is not true.
func restoreOnlyTwin(steps []actionsStep, step actionsStep) bool {
	for _, other := range steps {
		if strings.HasPrefix(other.Uses, "actions/cache/restore@") &&
			other.With["path"] == step.With["path"] && other.With["key"] == step.With["key"] &&
			other.If == strings.Replace(step.If, "inputs.save == 'true'", "inputs.save != 'true'", 1) {
			return true
		}
	}
	return false
}
