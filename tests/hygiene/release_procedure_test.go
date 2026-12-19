package hygiene

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

const (
	releaseProcedureModel = "../../docs/project/release-procedure/procedure.sysml"
	release0140Record     = "../../docs/project/release-procedure/release-0.14.0.sysml"
)

// releaseProcedureSteps returns the steps the model lists inside the action
// named, in order: its quoted `then action` names up to the action's `then done`.
func releaseProcedureSteps(t *testing.T, action string) []string {
	t.Helper()

	source, err := os.ReadFile(releaseProcedureModel)
	if err != nil {
		t.Fatal(err)
	}
	_, body, found := strings.Cut(string(source), "\taction "+action+" {")
	if !found {
		t.Fatalf("%s declares no action %s", releaseProcedureModel, action)
	}
	body, _, _ = strings.Cut(body, "then done;")
	var steps []string
	for _, match := range regexp.MustCompile(`then action '([^']+)';`).FindAllStringSubmatch(body, -1) {
		steps = append(steps, match[1])
	}
	return steps
}

// The publication steps are what a tag starts: the `release` workflow's jobs in its
// order and the GitHub workflows on a `v*` tag, so a new job needs a step here.
func TestReleaseProcedureNamesEveryReleaseJob(t *testing.T) {
	config, err := os.ReadFile(filepath.Join("..", "..", ".circleci", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var circleci struct {
		Workflows struct {
			Release struct {
				Jobs []yaml.Node `yaml:"jobs"`
			} `yaml:"release"`
		} `yaml:"workflows"`
	}
	if err := yaml.Unmarshal(config, &circleci); err != nil {
		t.Fatal(err)
	}
	var jobs []string
	for _, job := range circleci.Workflows.Release.Jobs {
		switch job.Kind {
		case yaml.ScalarNode:
			jobs = append(jobs, job.Value)
		case yaml.MappingNode:
			jobs = append(jobs, job.Content[0].Value)
		default:
			t.Fatalf("the release workflow lists a job of YAML kind %d", job.Kind)
		}
	}
	if len(jobs) == 0 {
		t.Fatal("the release workflow lists no job")
	}
	if steps := releaseProcedureSteps(t, "circleci"); !slices.Equal(steps, jobs) {
		t.Errorf("procedure.sysml lists the CircleCI steps\n  %v\nthe release workflow runs\n  %v", steps, jobs)
	}

	source, err := os.ReadFile(releaseProcedureModel)
	if err != nil {
		t.Fatal(err)
	}
	rehearsed := regexp.MustCompile(`assert constraint everyJobRan \{ if onHead \? jobsRun == (\d+) else readOnHead \}`).FindSubmatch(source)
	if rehearsed == nil || string(rehearsed[1]) != strconv.Itoa(len(jobs)) {
		t.Errorf("procedure.sysml holds a rehearsal to %s jobs, the release workflow has %d", rehearsed, len(jobs))
	}

	workflows, err := filepath.Glob(filepath.Join("..", "..", ".github", "workflows", "*.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var onTag []string
	for _, path := range workflows {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var workflow struct {
			On struct {
				Push struct {
					Tags []string `yaml:"tags"`
				} `yaml:"push"`
			} `yaml:"on"`
		}
		if err := yaml.Unmarshal(content, &workflow); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if slices.Contains(workflow.On.Push.Tags, "v*") {
			onTag = append(onTag, filepath.Base(path))
		}
	}
	steps := releaseProcedureSteps(t, "githubActions")
	slices.Sort(steps)
	if !slices.Equal(steps, onTag) {
		t.Errorf("procedure.sysml lists the tag's GitHub workflows %v, .github/workflows has %v", steps, onTag)
	}
}

// releaseVerdicts runs the procedure's `Checks` query over the record named and
// returns each assertion's verdict by "<path>.<name>" below the record.
func releaseVerdicts(t *testing.T, record string, files ...string) map[string]string {
	t.Helper()

	client, err := opensysml.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	model, err := client.ParseFiles(ctx, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, diagnostic := range model.Diagnostics {
		t.Errorf("%v: %+v", files, diagnostic)
	}
	rows, err := client.RunDocumentQuery(ctx, model, "ReleaseProcedure::Checks",
		opensysml.Bind("root", opensysml.Element{ID: record}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"path", "name", "verdict", "reason"}; !slices.Equal(rows.Columns, want) {
		t.Fatalf("Checks projects %v, want %v", rows.Columns, want)
	}
	verdicts := map[string]string{}
	for _, row := range rows.Rows {
		path := strings.TrimPrefix(opensysml.CellText(row.Cells[0][0]), record)
		key := strings.TrimPrefix(path+"."+opensysml.CellText(row.Cells[1][0]), ".")
		if _, twice := verdicts[key]; twice {
			t.Errorf("%s is answered twice", key)
		}
		verdicts[key] = opensysml.CellText(row.Cells[2][0])
	}
	return verdicts
}

// The procedure runs through every step to its end, and a record nobody has
// valued violates nothing and decides nothing.
func TestReleaseProcedureRunsAndLeavesAnUnvaluedRecordOpen(t *testing.T) {
	client, err := opensysml.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	ctx := context.Background()
	model, err := client.ParseFile(ctx, releaseProcedureModel)
	if err != nil {
		t.Fatal(err)
	}
	check, err := client.CheckAction(ctx, model, "ReleaseProcedure::Release")
	if err != nil {
		t.Fatal(err)
	}
	if check.Verdict != "holds" {
		t.Errorf("checking Release answered %q, want holds:\n%s", check.Verdict, strings.Join(check.Lines, "\n"))
	}

	const blank = "package Blank { private import ReleaseProcedure::*; part release : ReleaseRecord; }"
	path := filepath.Join(t.TempDir(), "blank.sysml")
	if err := os.WriteFile(path, []byte(blank), 0o600); err != nil {
		t.Fatal(err)
	}
	verdicts := releaseVerdicts(t, "Blank::release", releaseProcedureModel, path)
	if len(verdicts) == 0 {
		t.Fatal("the record carries no assertion")
	}
	for name, verdict := range verdicts {
		if verdict != "undecided" {
			t.Errorf("%s is %s on a record with no evidence, want undecided", name, verdict)
		}
	}
}

// Pins what the 0.14.0 record violates, so an edit to the procedure that stops
// flagging one is a decision, and that nothing after the tag is decided.
func TestRelease0140RecordViolations(t *testing.T) {
	verdicts := releaseVerdicts(t, "Release0140::release", releaseProcedureModel, release0140Record)

	var violated []string
	for name, verdict := range verdicts {
		if verdict == "violated" {
			violated = append(violated, name)
		}
	}
	slices.Sort(violated)
	want := []string{
		"conduct.startsNoCIRun",
		"develop.developRunHasNoStaleBaseline",
		"pullRequest.checksGreen",
		"pullRequest.noLateFinding",
		"pullRequest.openedAgainstMain",
		"pullRequest.reviewSettled",
		"rehearsal.greenAtFirstRun",
	}
	if !slices.Equal(violated, want) {
		t.Errorf("the 0.14.0 record violates\n  %v\nwant\n  %v", violated, want)
	}
	for _, phase := range []string{"tag", "publication", "postRelease", "closing"} {
		for name, verdict := range verdicts {
			if strings.HasPrefix(name, phase+".") && verdict != "undecided" {
				t.Errorf("%s is %s before the tag, want undecided", name, verdict)
			}
		}
	}
}

// Evidence read on an earlier commit decides nothing for the head: a suite, a rehearsal
// or a pull-request check is undecided again whether it passed there, failed or was never read.
func TestReleaseProcedureEvidenceOffTheHeadDoesNotHold(t *testing.T) {
	const moved = `package Moved {
	private import ReleaseProcedure::*;
	part release : ReleaseRecord {
		attribute :>> head = "new";
		part :>> localGate { attribute :>> checkedHead = "old"; attribute :>> raceSuiteGreen = true; attribute :>> lintClean = false; }
		part :>> rehearsal { attribute :>> rehearsedHead = "old"; attribute :>> jobsRun = 30; attribute :>> jobsFailed = 0; }
		part :>> pullRequest { attribute :>> pullRequestHead = "old"; attribute :>> checksFailed = 0; }
	}
}`
	path := filepath.Join(t.TempDir(), "moved.sysml")
	if err := os.WriteFile(path, []byte(moved), 0o600); err != nil {
		t.Fatal(err)
	}
	verdicts := releaseVerdicts(t, "Moved::release", releaseProcedureModel, path)
	for _, name := range []string{"localGateOnHead", "rehearsalOnHead", "pullRequestOnHead"} {
		if verdicts[name] != "violated" {
			t.Errorf("%s is %q with the evidence read before the head moved, want violated", name, verdicts[name])
		}
	}
	for _, name := range []string{
		"localGate.raceSuite", "localGate.lint", "localGate.wasmGate",
		"rehearsal.everyJobRan", "rehearsal.everyJobGreen", "pullRequest.checksGreen",
	} {
		if verdicts[name] != "undecided" {
			t.Errorf("%s is %q on evidence read before the head moved, want undecided", name, verdicts[name])
		}
	}
}
