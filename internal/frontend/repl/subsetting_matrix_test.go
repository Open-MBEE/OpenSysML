package repl

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/subsettingmatrix"
)

// evalElements reads the elements `%eval` prints for a path of the usage `test::b`.
func evalElements(t *testing.T, s *Session, path string) []string {
	t.Helper()
	got := evalOK(t, s, "test::b."+path)
	_, value, found := strings.Cut(got, "= ")
	if !found {
		t.Fatalf("%%eval test::b.%s printed no value: %q", path, got)
	}
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, "[") {
		return []string{value}
	}
	if value = strings.TrimSuffix(strings.TrimPrefix(value, "["), "]"); value == "" {
		return nil
	}
	return strings.Split(value, ", ")
}

// The subsetting matrix reads the same at the prompt in every read order. The prompt writes no feature, so
// the rows that write one are read by the runtime and the service only; it reads the model alone, so a
// feature the model gives no known value prints undetermined.
func TestEvalReadsTheSubsettingMatrix(t *testing.T) {
	for _, tc := range subsettingmatrix.Cases() {
		if tc.Write != nil {
			continue
		}
		t.Run(tc.Name, func(t *testing.T) {
			for _, order := range tc.Orders() {
				s := NewSession()
				submitModel(t, s, subsettingmatrix.Model(tc.Body))
				held := map[string][]string{}
				for _, path := range order {
					held[path] = evalElements(t, s, path)
				}
				for _, path := range tc.Unknown {
					if len(held[path]) != 1 || !strings.HasPrefix(held[path][0], "<undetermined>") {
						t.Errorf("read order %v: %s holds %v, want it undetermined", order, path, held[path])
					}
				}
				if diff := tc.Known().Mismatch(held); diff != "" {
					t.Errorf("read order %v: %s", order, diff)
				}
			}
		})
	}
}
