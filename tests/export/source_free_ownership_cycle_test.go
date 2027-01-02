package export_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
	"github.com/Open-MBEE/OpenSysML/internal/translate/export"
)

// A graph whose owners form a cycle is refused before a member with no stated name is placed:
// placing it walks up to its root, which a cycle does not have.
func TestOwnershipCycleAboveAnUnnamedMemberIsRefused(t *testing.T) {
	t.Parallel()
	document, err := convert.ConvertWith("m.sysml", []byte(`package T { action s { action n { action a; first a; } } }`),
		convert.FormatSysML, convert.FormatTurtle, convert.Options{Interchange: true, ID: export.IDUUID})
	if err != nil {
		t.Fatal(err)
	}
	blocks := strings.Split(string(document), "\n\n")
	subject := func(name string) string {
		for _, block := range blocks {
			if strings.Contains(block, `sysml:declaredName "`+name+`"`) {
				return strings.TrimSpace(strings.SplitN(block, "\n", 2)[0])
			}
		}
		t.Fatalf("no element named %s", name)
		return ""
	}
	pkg, outer, inner := subject("T"), subject("s"), subject("n")
	moved := 0
	for i, block := range blocks {
		if !strings.HasPrefix(block, outer+"\n") && !strings.Contains(block, "sysml:ownedRelatedElement "+outer+" ") {
			continue
		}
		// `s` and the membership that owns it now state `n`, a member of `s`, as the owner.
		var lines []string
		for line := range strings.SplitSeq(block, "\n") {
			if strings.Contains(line, "json:relatedElement") {
				continue
			}
			for _, property := range []string{"owningRelatedElement", "membershipOwningNamespace", "source", "owningNamespace", "owner"} {
				line = strings.Replace(line, "sysml:"+property+" "+pkg+" ;", "sysml:"+property+" "+inner+" ;", 1)
			}
			lines = append(lines, strings.Replace(line, "sysml:relatedElement "+pkg+", ", "sysml:relatedElement "+inner+", ", 1))
		}
		blocks[i] = strings.TrimSuffix(strings.TrimSuffix(strings.Join(lines, "\n"), " ;"), " .") + " ."
		moved++
	}
	if moved != 2 {
		t.Fatalf("expected to re-own the element and its membership, changed %d blocks", moved)
	}
	var cyclic []string
	for line := range strings.SplitSeq(strings.Join(blocks, "\n\n"), "\n") {
		// Without the positional name, the member's place is read from its element id.
		if !strings.Contains(line, "sysx:positionalName") {
			cyclic = append(cyclic, line)
		}
	}
	refused := make(chan error, 1)
	go func() {
		_, err := convert.Convert("m.ttl", []byte(strings.Join(cyclic, "\n")), convert.FormatTurtle, convert.FormatSysML)
		refused <- err
	}()
	select {
	case err := <-refused:
		if err == nil || !strings.Contains(err.Error(), "forms a cycle") {
			t.Fatalf("expected the cycle to be refused, got %v", err)
		}
	case <-time.After(time.Minute):
		t.Fatal("the conversion did not answer within a minute")
	}
}
