package export_test

import (
	"fmt"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// Both ends have the same type as an unused third part. Preserve the
// selected usage and the presence or absence of a connection name.
func TestDirectConnectorReadback(t *testing.T) {
	const model = `package Wiring {
    part def Canvas {
        part left : Dot;
        part right : Dot;
        part spare : Dot;
        %s
    }
    part def Dot;
}
`
	for _, wire := range []string{
		"connect left to right;",
		"connect left to spare;",
		"connection wire connect left to right;",
		"connection wire connect left to spare;",
	} {
		t.Run(wire, func(t *testing.T) {
			text := fmt.Sprintf(model, wire)
			graph, err := convert.ConvertWith("wiring.sysml", []byte(text), convert.FormatSysML, convert.FormatAPIJSON, convert.Options{ID: export.IDUUID})
			if err != nil {
				t.Fatal(err)
			}
			back, err := convert.Convert("wiring.json", graph, convert.FormatAPIJSON, convert.FormatSysML)
			if err != nil {
				t.Fatal(err)
			}
			if string(back) != text {
				t.Fatalf("expected exact readback of %s, got:\n%s", wire, back)
			}
		})
	}
}
