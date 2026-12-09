package usage

import (
	"bytes"
	"flag"
	"strings"
	"testing"
)

func TestWrapKeepsWordsWholeWithinTheWidth(t *testing.T) {
	text := "one two three four five six seven"
	got := Wrap(text, 10)
	for _, line := range strings.Split(got, "\n") {
		if len(line) > 10 {
			t.Errorf("line %q is wider than 10", line)
		}
	}
	if strings.Join(strings.Fields(got), " ") != text {
		t.Errorf("wrapping changed the words: %q", got)
	}
}

func groupedDoc() (Doc, *flag.FlagSet) {
	fs := flag.NewFlagSet("t", flag.ContinueOnError)
	var b bool
	var s string
	fs.BoolVar(&b, "help", false, "Show this help")
	fs.BoolVar(&b, "h", false, "Show this help")
	fs.StringVar(&s, "target", "c", "Compile to `language` "+strings.Repeat("and more ", 12))
	d := Doc{
		Command:  "t",
		Synopsis: []string{"[options]"},
		Options: []OptionGroup{{Title: "General", Options: []Option{
			Opt("help", "", "h"),
			Opt("target", "<language>"),
		}}},
	}
	return d, fs
}

func TestGroupedOptionsFoldAliasesAndWrap(t *testing.T) {
	d, fs := groupedDoc()
	var out bytes.Buffer
	d.WriteText(&out, fs)
	text := out.String()
	for _, want := range []string{"\nGeneral:\n", "  -h, -help   ", "  -target <language>   ", "(default c)"} {
		if !strings.Contains(text, want) {
			t.Errorf("help lacks %q:\n%s", want, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if len(line) > textWidth {
			t.Errorf("line is %d wide: %q", len(line), line)
		}
	}

	out.Reset()
	d.WriteRoff(&out, fs, ManMeta{})
	roff := out.String()
	for _, want := range []string{".SS General\n", `.BR \-h ", " \-help` + "\n", `.BR \-target " \fIlanguage\fP"` + "\n", "The default is c."} {
		if !strings.Contains(roff, want) {
			t.Errorf("man page lacks %q:\n%s", want, roff)
		}
	}
}

func TestCheckOptionsFindsStrayFlags(t *testing.T) {
	d, fs := groupedDoc()
	if err := d.CheckOptions(fs); err != nil {
		t.Fatalf("complete groups: %v", err)
	}
	var extra bool
	fs.BoolVar(&extra, "extra", false, "not grouped")
	if err := d.CheckOptions(fs); err == nil || !strings.Contains(err.Error(), "-extra") {
		t.Errorf("ungrouped flag not reported: %v", err)
	}
	d.Options[0].Options = append(d.Options[0].Options, Opt("extra", ""), Opt("missing", ""))
	if err := d.CheckOptions(fs); err == nil || !strings.Contains(err.Error(), "-missing") {
		t.Errorf("undeclared option not reported: %v", err)
	}
}

func topicDoc() (Doc, *flag.FlagSet) {
	d, fs := groupedDoc()
	d.Summary = "do things"
	d.Options[0].Topic = "general"
	d.Topics = []Topic{{Name: "general", Summary: "Help and targets"}, {Name: "notes", Summary: "Notes"}}
	d.Common = []Brief{{Name: "target", Text: "Pick the language"}}
	d.Sections = []Section{{Title: "Notes", Topic: "notes", Lead: []string{"A long note."}}}
	return d, fs
}

func TestSummaryListsCommonOptionsAndTopicsOnly(t *testing.T) {
	d, fs := topicDoc()
	var out bytes.Buffer
	d.WriteSummary(&out, fs)
	text := out.String()
	for _, want := range []string{"Usage: t [options]\n", "  -target <language>  Pick the language\n", "  general  Help and targets\n", "  t -help=<topic>", "  t -help=all"} {
		if !strings.Contains(text, want) {
			t.Errorf("short help lacks %q:\n%s", want, text)
		}
	}
	for _, reject := range []string{"A long note.", "and more", "-h, -help"} {
		if strings.Contains(text, reject) {
			t.Errorf("short help carries %q:\n%s", reject, text)
		}
	}
}

// A part of a topic's summary is said only while its flag is documented.
func TestTopicSummaryFollowsTheDocumentedFlags(t *testing.T) {
	d, fs := topicDoc()
	d.Topics[0].Also = []Aspect{{Flag: "target", Text: "languages"}, {Flag: "gone", Text: "ghosts"}}
	var short, topic bytes.Buffer
	d.WriteSummary(&short, fs)
	if err := d.WriteTopic(&topic, fs, "general"); err != nil {
		t.Fatal(err)
	}
	if text := short.String(); !strings.Contains(text, "  general  Help and targets, languages\n") {
		t.Errorf("short help:\n%s", text)
	}
	if text := topic.String(); !strings.HasPrefix(text, "t -help=general: Help and targets, languages\n") {
		t.Errorf("general topic:\n%s", text)
	}
}

func TestSummaryWithoutTopicsIsTheWholeHelp(t *testing.T) {
	d, fs := groupedDoc()
	var short, whole bytes.Buffer
	d.WriteSummary(&short, fs)
	d.WriteText(&whole, fs)
	if short.String() != whole.String() {
		t.Errorf("short help differs from the whole help:\n%s", short.String())
	}
}

func TestTopicWritesItsGroupsAndSections(t *testing.T) {
	d, fs := topicDoc()
	var general, notes, all, whole bytes.Buffer
	if err := d.WriteTopic(&general, fs, "general"); err != nil {
		t.Fatal(err)
	}
	if text := general.String(); !strings.Contains(text, "\nGeneral:\n  -h, -help") || strings.Contains(text, "A long note.") {
		t.Errorf("general topic:\n%s", text)
	}
	if err := d.WriteTopic(&notes, fs, "notes"); err != nil {
		t.Fatal(err)
	}
	if text := notes.String(); !strings.Contains(text, "A long note.") || strings.Contains(text, "-target") {
		t.Errorf("notes topic:\n%s", text)
	}
	if err := d.WriteTopic(&all, fs, AllTopics); err != nil {
		t.Fatal(err)
	}
	d.WriteText(&whole, fs)
	if all.String() != whole.String() {
		t.Errorf("-help=all differs from the whole help:\n%s", all.String())
	}
	var none bytes.Buffer
	err := d.WriteTopic(&none, fs, "nope")
	if err == nil || none.Len() != 0 || !strings.Contains(err.Error(), `no help topic "nope": the topics are general, notes and all`) {
		t.Errorf("unknown topic: wrote %q, error %v", none.String(), err)
	}
}

func TestCheckTopicsFindsWhatNoTopicPrints(t *testing.T) {
	d, _ := topicDoc()
	if err := d.CheckTopics(); err != nil {
		t.Fatalf("complete topics: %v", err)
	}
	for name, tc := range map[string]struct {
		change func(*Doc)
		want   string
	}{
		"group":    {func(d *Doc) { d.Options = append(d.Options, OptionGroup{Title: "Loose"}) }, `option group "Loose"`},
		"section":  {func(d *Doc) { d.Sections[0].Topic = "other" }, `topic "notes" has no`},
		"stray":    {func(d *Doc) { d.Sections = append(d.Sections, Section{Title: "Stray"}) }, `section "Stray"`},
		"twice":    {func(d *Doc) { d.Topics = append(d.Topics, d.Topics[0]) }, "declared twice"},
		"reserved": {func(d *Doc) { d.Topics = append(d.Topics, Topic{Name: AllTopics}) }, "reserved"},
		"common":   {func(d *Doc) { d.Common = append(d.Common, Brief{Name: "missing"}) }, "-missing"},
	} {
		d, _ := topicDoc()
		tc.change(&d)
		if err := d.CheckTopics(); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: error %v, want one naming %q", name, err, tc.want)
		}
	}
}
