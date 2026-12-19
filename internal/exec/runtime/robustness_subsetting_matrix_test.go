package runtime

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/tests/testutil/subsettingmatrix"
)

// boxReader reads paths of one object made from a matrix case.
type boxReader struct {
	t   *testing.T
	ctx *Context
	box *Instance
}

// holder returns the object holding the last name of path, and that name.
func (r boxReader) holder(path string) (*Instance, string) {
	r.t.Helper()
	holder := r.box
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		fv, err := holder.GetFeatureValue(r.ctx, name)
		if err != nil {
			r.t.Fatalf("read %s of %s: %v", name, path, err)
		}
		id, _ := fv.HeldValue().Object()
		if holder, _ = r.ctx.Instance(id); holder == nil {
			r.t.Fatalf("read %s of %s: no object", name, path)
		}
	}
	return holder, names[len(names)-1]
}

func (r boxReader) read(path string) []string {
	r.t.Helper()
	holder, name := r.holder(path)
	fv, err := holder.GetFeatureValue(r.ctx, name)
	if err != nil {
		r.t.Fatalf("read %s: %v", path, err)
	}
	elements, err := r.ctx.HeldElements(fv.HeldValue())
	if err != nil {
		r.t.Fatalf("elements of %s: %v", path, err)
	}
	held := make([]string, 0, len(elements))
	for _, element := range elements {
		held = append(held, FormatValue(element))
	}
	return held
}

// Every `default` kind of a collection against every kind of feature subsetting it, and the rings of
// subsetters, hold the same values in every read order, with a write before any read or after any first one.
func TestRuntimeRobustnessSubsettingMatrix(t *testing.T) {
	t.Parallel()
	for _, tc := range subsettingmatrix.Cases() {
		// One test over the whole table: the suite counters read only tables declared in the test.
		func() {
			for _, order := range tc.Orders() {
				for _, readsBeforeWrite := range tc.ReadsBeforeWrite() {
					ctx, box, err := instantiateWithLibraries(t, subsettingmatrix.Model(tc.Body), "test::Box")
					if err != nil {
						t.Fatalf("%s: instantiate: %v", tc.Name, err)
					}
					r := boxReader{t, ctx, box}
					held := map[string][]string{}
					for _, path := range order[:readsBeforeWrite] {
						held[path] = r.read(path)
					}
					if tc.Write != nil {
						from, name := r.holder(tc.Write.From)
						value, err := from.GetFeatureValue(ctx, name)
						if err != nil {
							t.Fatalf("%s: read %s: %v", tc.Name, tc.Write.From, err)
						}
						to, name := r.holder(tc.Write.To)
						if err := to.SetFeatureValue(ctx, name, value.HeldValue()); err != nil {
							t.Fatalf("%s: write %s: %v", tc.Name, tc.Write.To, err)
						}
					}
					for _, path := range order {
						held[path] = r.read(path)
					}
					if diff := tc.Mismatch(held); diff != "" {
						t.Errorf("%s: read order %v, write after %d reads: %s", tc.Name, order, readsBeforeWrite, diff)
					}
				}
			}
		}()
	}
}
