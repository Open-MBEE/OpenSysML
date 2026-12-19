package main

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/usage"
)

// The shipped page is generated, so a flag or a section added to the
// description without regenerating it is a failure here rather than a page that
// documents a command that no longer exists.
func TestTheShippedManualPageIsWhatTheCommandRenders(t *testing.T) {
	needs(t, features...) // the shipped page is the full build's
	t.Setenv("SOURCE_DATE_EPOCH", "")
	if err := usage.CheckShippedPage("../..", doc(), docFlags()); err != nil {
		t.Error(err)
	}
}

func TestTheManualPageDocumentsEveryFlag(t *testing.T) {
	flags := docFlags()
	for _, name := range usage.UndocumentedFlags(doc(), flags) {
		if _, standIn := flags.Lookup(name).Value.(*omittedFlag); standIn {
			continue // refused by this build, so documented by none of its pages
		}
		t.Errorf("the manual page does not document -%s", name)
	}
}
