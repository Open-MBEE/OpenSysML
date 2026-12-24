package opensysml

import (
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// The status a service states decides whether a result is experimental; the
// older mark is read only where no known status is stated.
func TestTheStatedStabilityDecidesOverTheMark(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		stability pb.StabilityStatus
		marked    bool
		want      bool
	}{
		{"stable stated", pb.StabilityStatus_STABILITY_STATUS_STABLE, false, false},
		{"stable stated over a mark", pb.StabilityStatus_STABILITY_STATUS_STABLE, true, false},
		{"experimental stated", pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL, true, true},
		{"experimental stated without the mark", pb.StabilityStatus_STABILITY_STATUS_EXPERIMENTAL, false, true},
		{"older service, marked", pb.StabilityStatus_STABILITY_STATUS_UNSPECIFIED, true, true},
		{"older service, unmarked", pb.StabilityStatus_STABILITY_STATUS_UNSPECIFIED, false, false},
		{"a status this client does not know", pb.StabilityStatus(99), true, true},
	} {
		if got := experimentalOf(tc.stability, tc.marked); got != tc.want {
			t.Errorf("%s: experimental = %t, want %t", tc.name, got, tc.want)
		}
	}
}
