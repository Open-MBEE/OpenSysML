package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/tests/testutil/subsettingmatrix"
	"google.golang.org/protobuf/encoding/prototext"
)

// matrixObject reads and writes paths of one Box a session made from a matrix case.
type matrixObject struct {
	t   *testing.T
	ss  *Session
	box int64
}

// holder returns the object holding the last name of path, and that name.
func (o matrixObject) holder(path string) (int64, string) {
	o.t.Helper()
	holder := o.box
	names := strings.Split(path, ".")
	for _, name := range names[:len(names)-1] {
		fv, err := o.ss.FeatureValue(holder, name)
		if err != nil || fv.GetValue().GetInstanceId() == 0 {
			o.t.Fatalf("read %s of %s: %v, %v", name, path, fv, err)
		}
		holder = fv.GetValue().GetInstanceId()
	}
	return holder, names[len(names)-1]
}

func (o matrixObject) value(path string) *pb.FeatureValue {
	o.t.Helper()
	holder, name := o.holder(path)
	fv, err := o.ss.FeatureValue(holder, name)
	if err != nil {
		o.t.Fatalf("read %s: %v", path, err)
	}
	return fv
}

func (o matrixObject) read(path string) []string {
	o.t.Helper()
	fv := o.value(path)
	values := fv.Values
	if fv.Value != nil {
		values = []*pb.Value{fv.Value}
	}
	held := make([]string, 0, len(values))
	for _, v := range values {
		// A feature holding nothing, or a value made for one the model gives no known value, is sent unset.
		if v.GetUnset() {
			continue
		}
		if _, isInt := v.Kind.(*pb.Value_IntValue); isInt {
			held = append(held, prototext.MarshalOptions{}.Format(v)[len("int_value:"):])
			continue
		}
		held = append(held, prototext.MarshalOptions{}.Format(v))
	}
	return held
}

// The subsetting matrix reads the same through a service session in every read order, with a write before
// any read or after any first one.
func TestGRPCRobustnessSubsettingMatrix(t *testing.T) {
	srv := mustNewService(t, 100)
	for _, tc := range subsettingmatrix.Cases() {
		// One test over the whole table: the suite counters read only tables declared in the test.
		func() {
			parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{Source: &pb.ParseFileRequest_Content{Content: subsettingmatrix.Model(tc.Body)}})
			if err != nil {
				t.Fatalf("%s: ParseFile: %v", tc.Name, err)
			}
			for _, order := range tc.Orders() {
				for _, readsBeforeWrite := range tc.ReadsBeforeWrite() {
					ss, err := srv.OpenSession(parsed.ModelHash)
					if err != nil {
						t.Fatalf("%s: OpenSession: %v", tc.Name, err)
					}
					box, err := ss.Instantiate("test::Box")
					if err != nil {
						t.Fatalf("%s: Instantiate: %v", tc.Name, err)
					}
					o := matrixObject{t, ss, box}
					held := map[string][]string{}
					for _, path := range order[:readsBeforeWrite] {
						held[path] = o.read(path)
					}
					if tc.Write != nil {
						to, name := o.holder(tc.Write.To)
						if err := ss.SetFeatureValue(to, name, o.value(tc.Write.From).Value); err != nil {
							t.Fatalf("%s: write %s: %v", tc.Name, tc.Write.To, err)
						}
					}
					for _, path := range order {
						held[path] = o.read(path)
					}
					ss.Close()
					if diff := tc.Known().Mismatch(held); diff != "" {
						t.Errorf("%s: read order %v, write after %d reads: %s", tc.Name, order, readsBeforeWrite, diff)
					}
				}
			}
		}()
	}
}
