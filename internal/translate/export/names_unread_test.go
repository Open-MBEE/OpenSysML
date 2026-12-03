package export

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
)

// The unread reference reported is the first by member and then target, whatever order the map yields.
func TestFirstUnreadReferenceIsStable(t *testing.T) {
	wanted := map[nameKey]wantedReference{
		{member: "Q::ctx::@5", target: "Q::Ctx::s1"}: {},
		{member: "Q::ctx::@2", target: "Q::Ctx::b1"}: {},
		{member: "Q::ctx::@2", target: "Q::Ctx::a1"}: {},
		{member: "Q::ctx::@8", target: "Q::Ctx::u1"}: {},
		{member: "Q::ctx::@1", target: "Q::Ctx::r1"}: {},
	}
	occurrences := map[nameKey][]resolve.Reference{
		{member: "Q::ctx::@1", target: "Q::Ctx::r1"}: {{}},
	}
	want := nameKey{member: "Q::ctx::@2", target: "Q::Ctx::a1"}
	for range 200 {
		got, unread := firstUnreadReference(wanted, occurrences)
		if !unread || got != want {
			t.Fatalf("firstUnreadReference = %v, %v; want %v", got, unread, want)
		}
	}
	for key := range wanted {
		occurrences[key] = []resolve.Reference{{}}
	}
	if got, unread := firstUnreadReference(wanted, occurrences); unread {
		t.Errorf("firstUnreadReference = %v with every reference read", got)
	}
}
