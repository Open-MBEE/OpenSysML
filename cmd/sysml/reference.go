//go:build !sysml_re && !sysml_noreference

package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/workspace/reference"
)

// referenceAsk is the reference question the command line asked, if any.
var referenceAsk referenceRun

func init() {
	referenceFeature.link(func(fs *flag.FlagSet) {
		fs.BoolVar(&referenceAsk.releases, "reference-releases", false, "Name the SysML v2 / KerML release this build carries and whether another can be fetched, and exit; reads no model")
		fs.StringVar(&referenceAsk.lookup, referenceLookupFlag, "", "Look up a metaclass, an enumeration, a metamodel property as Class::property or a standard library declaration by qualified name in a release, with its source, and exit; reads no model")
		fs.StringVar(&referenceAsk.search, referenceSearchFlag, "", "Search a release's metamodel and standard library names for this text and exit; reads no model")
		fs.StringVar(&referenceAsk.release, referenceReleaseFlag, "", "Release -reference-lookup or -reference-search answers about, by its tag (2025-12); default the bundled one. Another is fetched and cached only with OPENSYSML_REFERENCE_REMOTE=1")
		fs.IntVar(&referenceAsk.limit, referenceLimitFlag, 0, "Most hits -reference-search writes; default 50, at most 500")
		fs.StringVar(&referenceAsk.form, "reference-form", "", "Form a reference answer is written in: text (default) or json")
	})
}

// refuseBesideReference refuses a reference question asked beside other work, before
// any of that work is done.
func refuseBesideReference() (int, bool) {
	if !referenceAsk.requested() && !referenceAsk.modified() {
		return 0, false
	}
	other := referenceAsk.unrelated()
	if other == "" {
		return 0, false
	}
	fmt.Fprintln(os.Stderr, errPrefix, referenceAsk.aloneError(other))
	return 2, true
}

// answerReference answers the reference question of the command line, if it asked
// one, and reports the run's exit status.
func answerReference(args []string) (int, bool) {
	if !referenceAsk.requested() && !referenceAsk.modified() {
		return 0, false
	}
	return referenceCLI(context.Background(), os.Stdout, os.Stderr, reference.CatalogFromEnvironment(), referenceAsk, args), true
}

// referenceRun is what a run asked of the SysML v2 / KerML reference, which is
// read from the build (or a fetched release) and never from a model.
type referenceRun struct {
	releases bool
	lookup   string
	search   string
	release  string
	limit    int
	form     string
}

// requested reports whether the run asked a reference question.
func (r referenceRun) requested() bool {
	return r.releases || flagGiven(referenceLookupFlag) || flagGiven(referenceSearchFlag)
}

// modified reports whether a flag that only shapes a reference question was given.
func (r referenceRun) modified() bool {
	return flagGiven(referenceReleaseFlag) || flagGiven(referenceLimitFlag) || flagGiven("reference-form")
}

// validate rejects a combination of reference flags that asks nothing answerable.
func (r referenceRun) validate(args []string) error {
	asked := 0
	for _, given := range []bool{r.releases, flagGiven(referenceLookupFlag), flagGiven(referenceSearchFlag)} {
		if given {
			asked++
		}
	}
	if other := r.unrelated(); other != "" {
		return r.aloneError(other)
	}
	switch {
	case asked == 0:
		return errors.New("-reference-release, -reference-limit and -reference-form shape a reference question: give -reference-releases, -reference-lookup or -reference-search")
	case asked > 1:
		return errors.New("-reference-releases, -reference-lookup and -reference-search are mutually exclusive")
	case len(args) > 0:
		return fmt.Errorf("a reference question reads no model: unexpected argument %q", args[0])
	case r.form != "" && r.form != "text" && r.form != "json":
		return fmt.Errorf("unknown -reference-form %q: text or json", r.form)
	case r.releases && flagGiven(referenceReleaseFlag):
		return errors.New("-reference-release names the release of a -reference-lookup or -reference-search, not of -reference-releases")
	case flagGiven(referenceLimitFlag) && !flagGiven(referenceSearchFlag):
		return errors.New("-reference-limit bounds the hits of -reference-search")
	case r.limit < 0:
		return fmt.Errorf("-reference-limit %d is negative", r.limit)
	}
	return nil
}

// aloneError is the refusal of a reference question asked beside the flag named.
func (referenceRun) aloneError(other string) error {
	return fmt.Errorf("a reference question is asked alone: -%s is not part of one", other)
}

// measuresRun holds the flags that measure a run rather than ask it for work.
var measuresRun = map[string]bool{"cpuprofile": true, "memprofile": true, "memstats": true}

// unrelated names the first flag of the run that is no part of a reference question,
// so that work asked for beside one is refused rather than left undone.
func (r referenceRun) unrelated() string {
	other := ""
	flag.Visit(func(f *flag.Flag) {
		if other == "" && !strings.HasPrefix(f.Name, "reference-") && !measuresRun[f.Name] {
			other = f.Name
		}
	})
	return other
}

// referenceCLI answers the reference question of the run from refs on out; a question
// that cannot be asked or answered is said on errw and exits 2.
func referenceCLI(ctx context.Context, out, errw io.Writer, refs *reference.Catalog, r referenceRun, args []string) int {
	if err := r.validate(args); err != nil {
		fmt.Fprintf(errw, "sysml: %v\n", err)
		return 2
	}
	answer, err := r.answer(ctx, refs)
	if err != nil {
		fmt.Fprintf(errw, "sysml: %v\n", err)
		return 2
	}
	if r.form != "json" {
		if _, err := io.WriteString(out, answer.Text()); err != nil {
			return fail(fmt.Errorf("write reference answer: %w", err))
		}
		return 0
	}
	data, err := json.MarshalIndent(answer, "", "  ")
	if err != nil {
		return fail(fmt.Errorf("write reference answer: %w", err))
	}
	if _, err := out.Write(append(data, '\n')); err != nil {
		return fail(fmt.Errorf("write reference answer: %w", err))
	}
	return 0
}

// answer reads what the run asked for: the releases, a lookup or a search.
func (r referenceRun) answer(ctx context.Context, refs *reference.Catalog) (interface{ Text() string }, error) {
	if r.releases {
		return refs.Releases(), nil
	}
	set, err := refs.Set(ctx, r.release)
	if err != nil {
		return nil, err
	}
	if flagGiven(referenceLookupFlag) {
		return set.Lookup(r.lookup)
	}
	return set.Search(r.search, r.limit)
}
