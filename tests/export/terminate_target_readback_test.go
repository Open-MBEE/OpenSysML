package export_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// A terminate action names the occurrence it terminates in an expression it owns, which the
// element form keeps as an element, so the target reads back in the statement and the usage alike.
func TestTerminateTargetReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	const src = `package T {
    action def Run {
        action process;
        terminate process;
        action stop terminate process;
        action halt terminate;
    }
}
`
	document, err := convert.ConvertWith(
		"t.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{Interchange: true},
	)
	if err != nil {
		t.Fatalf("to the element form: %v", err)
	}
	back, err := convert.Convert("t.json", document, convert.FormatAPIJSON, convert.FormatSysML)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	for _, want := range []string{"\n        terminate process;", "action stop terminate process;", "action halt terminate;"} {
		if !strings.Contains(string(back), want) {
			t.Errorf("the notation read back should state %q\n%s", want, back)
		}
	}
}
