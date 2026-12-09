package main

import (
	"bytes"
	"flag"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// The help states the RDF mapping's status in the same wording a conversion
// reports, wrapped rather than reworded.
func TestPrintUsageStatesTheExperimentalNotice(t *testing.T) {
	var help bytes.Buffer
	printUsage(&help, docFlags())

	unwrapped := strings.Join(strings.Fields(help.String()), " ")
	if !strings.Contains(unwrapped, convert.ExperimentalNotice) {
		t.Errorf("the help does not state the notice:\n%s", help.String())
	}
	for _, line := range strings.Split(help.String(), "\n") {
		if len(line) > 96 {
			t.Errorf("help line is %d characters wide:\n%s", len(line), line)
		}
	}
}

// Every flag is listed under exactly one heading, so a flag added without a
// place in the help is caught here rather than by a reader who cannot find it.
func TestEveryFlagIsInOneOptionGroup(t *testing.T) {
	// A left-out feature's flags are hidden stand-ins, which no group documents.
	declared := flag.NewFlagSet("sysml", flag.ContinueOnError)
	docFlags().VisitAll(func(f *flag.Flag) {
		if _, standIn := f.Value.(*omittedFlag); !standIn {
			declared.Var(f.Value, f.Name, f.Usage)
		}
	})
	if err := doc().CheckOptions(declared); err != nil {
		t.Error(err)
	}
}

// Every block of the help is under a topic, so -help=<topic> reaches all of it.
func TestEveryHelpBlockIsUnderATopic(t *testing.T) {
	if err := doc().CheckTopics(); err != nil {
		t.Error(err)
	}
}

// The short help fits one screen, and each of its lines one row.
func TestShortHelpFitsAScreen(t *testing.T) {
	var help bytes.Buffer
	if status := printHelp(&help, docFlags(), helpFlag{given: true}); status != exitHolds {
		t.Fatalf("status %d", status)
	}
	lines := strings.Split(strings.TrimRight(help.String(), "\n"), "\n")
	if len(lines) > 50 {
		t.Errorf("the short help is %d lines:\n%s", len(lines), help.String())
	}
	for _, line := range lines {
		if len(line) > 80 {
			t.Errorf("short help line is %d characters wide:\n%s", len(line), line)
		}
	}
	for _, topic := range doc().Topics {
		if !strings.Contains(help.String(), "\n  "+topic.Name+" ") {
			t.Errorf("the short help does not list the topic %s", topic.Name)
		}
	}
}

// The topics together print every option group and section of the whole help.
func TestHelpTopicsCoverTheWholeHelp(t *testing.T) {
	var whole, topics bytes.Buffer
	printUsage(&whole, docFlags())
	for _, topic := range doc().Topics {
		if status := printHelp(&topics, docFlags(), helpFlag{given: true, named: true, topic: topic.Name}); status != exitHolds {
			t.Fatalf("-help=%s: status %d", topic.Name, status)
		}
	}
	have := map[string]bool{}
	for _, line := range strings.Split(topics.String(), "\n") {
		have[line] = true
	}
	d := doc()
	for _, g := range d.Options {
		if !have[g.Title+":"] {
			t.Errorf("no topic prints the option group %q", g.Title)
		}
	}
	for _, sec := range d.Sections {
		if !sec.ManOnly && !sec.BeforeOptions && !have[sec.Title+":"] {
			t.Errorf("no topic prints the section %q", sec.Title)
		}
	}
	var all bytes.Buffer
	if printHelp(&all, docFlags(), helpFlag{given: true, named: true, topic: "all"}); all.String() != whole.String() {
		t.Error("-help=all is not the whole help")
	}
}

func TestHelpFlagTakesAnOptionalTopic(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		given bool
		named bool
		topic string
	}{
		{[]string{"-help"}, true, false, ""},
		{[]string{"-h"}, true, false, ""},
		{[]string{"-help=render"}, true, true, "render"},
		{[]string{"-h=all"}, true, true, "all"},
		{[]string{"-help="}, true, true, ""},
		{[]string{"-help=false"}, false, false, ""},
		{[]string{"-help=0"}, false, false, ""},
		{[]string{"-h=1"}, true, false, ""},
		{[]string{"-help=T"}, true, false, ""},
		{[]string{"-help=render", "-help=F"}, false, false, ""},
		{nil, false, false, ""},
	} {
		var h helpFlag
		fs := flag.NewFlagSet("sysml", flag.ContinueOnError)
		fs.Var(&h, "help", "")
		fs.Var(&h, "h", "")
		if err := fs.Parse(tc.args); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if h.given != tc.given || h.named != tc.named || h.topic != tc.topic {
			t.Errorf("%v: given %v named %v topic %q, want %v %v %q", tc.args, h.given, h.named, h.topic, tc.given, tc.named, tc.topic)
		}
	}
}

// TestTopicSummariesNameOnlyWhatTheBuildPrints checks a topic's summary names a
// feature only while the build documents the flag that summary part stands on.
func TestTopicSummariesNameOnlyWhatTheBuildPrints(t *testing.T) {
	stoodOn := map[string]string{"SysML v1 migration": "migrate", "HTML styling": "html-theme"}
	fs := docFlags()
	var short bytes.Buffer
	doc().WriteSummary(&short, fs)
	for _, topic := range helpTopics() {
		for _, part := range topic.Also {
			if fs.Lookup(part.Flag) == nil {
				t.Errorf("topic %s: %q stands on -%s, which is no flag", topic.Name, part.Text, part.Flag)
			}
			delete(stoodOn, part.Text)
			documented := doc().Documents(part.Flag)
			var long bytes.Buffer
			if err := doc().WriteTopic(&long, fs, topic.Name); err != nil {
				t.Fatal(err)
			}
			for where, text := range map[string]string{"-help": short.String(), "-help=" + topic.Name: long.String()} {
				if strings.Contains(strings.Join(strings.Fields(text), " "), part.Text) != documented {
					t.Errorf("%s names %q: %v, but -%s is documented: %v", where, part.Text, !documented, part.Flag, documented)
				}
			}
		}
	}
	for text, name := range stoodOn {
		t.Errorf("no topic summary holds %q on -%s", text, name)
	}
}
