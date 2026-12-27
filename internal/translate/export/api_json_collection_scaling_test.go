package export

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/translate/rdf"
)

// A member is checked against a set of the ones read before it, so the cost of
// reading an array stays linear in its length.
func TestAPIJSONCollectionReadsInLinearTime(t *testing.T) {
	const members = 200_000
	var doc strings.Builder
	doc.WriteString(`[{"@type":"Package","@id":"P","declaredName":"P","ownedRelationship":[`)
	for i := range members {
		if i > 0 {
			doc.WriteByte(',')
		}
		fmt.Fprintf(&doc, `{"@id":"m%d"}`, i)
	}
	doc.WriteString(`]}]`)
	done := make(chan error, 1)
	go func() {
		_, err := ReadAPIJSON([]byte(doc.String()))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(30 * time.Second):
		t.Fatalf("an array of %d members was not read in 30s", members)
	}
}

// A repeated member is refused unless the metamodel declares the property
// {nonunique}, and the refusal names the first member that repeats.
func TestAPIJSONCollectionRepeatedMember(t *testing.T) {
	unique := `[{"@type":"Package","@id":"P","ownedRelationship":[{"@id":"a"},{"@id":"b"},{"@id":"b"},{"@id":"a"}]}]`
	_, err := ReadAPIJSON([]byte(unique))
	if err == nil || !strings.Contains(err.Error(), "the array on ownedRelationship of <"+rdf.Element+"P> repeats the member <"+rdf.Element+"b>") {
		t.Errorf("a repeat in a unique array: err = %v, want the repeat of b refused", err)
	}
	nonunique := `[{"@type":"Feature","@id":"F","chainingFeature":[{"@id":"a"},{"@id":"b"},{"@id":"a"}]}]`
	if _, err := ReadAPIJSON([]byte(nonunique)); err != nil {
		t.Errorf("a repeat in a {nonunique} array: %v", err)
	}
}
