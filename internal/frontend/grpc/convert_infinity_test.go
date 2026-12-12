package grpc

import (
	"context"
	"errors"
	"math"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/protoconv"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// infinityWireModel yields the unbounded value as a feature value, alone and
// nested in a sequence, beside the ordinary string that prints the same way.
const infinityWireModel = `
package U {
  private import ScalarValues::*;

  attribute unbounded = *;
  attribute star : String = "*";
  attribute bounds [*] = (1, *);

  action pass {
    in x;
    out y;
    first start;
    action inner { assign y := x; }
    then done;
    succession first start then inner;
  }
}
`

func infinityValue() *pb.Value {
	return &pb.Value{Kind: &pb.Value_Infinity{Infinity: true}}
}

// The unbounded value crosses as its own arm, distinct from the string "*" a
// client would otherwise read as text, and reads back as the same value.
func TestInfinityRoundTrip(t *testing.T) {
	t.Parallel()
	idx := symbols.NewIndex()
	unbounded := runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInfinity}}

	pv := protoconv.ValueToProto(unbounded, idx)
	if _, ok := pv.GetKind().(*pb.Value_Infinity); !ok {
		t.Fatalf("* crossed as %T, want the infinity arm", pv.GetKind())
	}

	back, err := protoconv.ProtoToValueIn(pv, idx, nil)
	if err != nil {
		t.Fatalf("ProtoToValueIn: %v", err)
	}
	if back.Kind != runtime.ValConst || !back.Const.IsUnbounded() {
		t.Errorf("round trip of * = %s (%v)", back.Kind, back)
	}

	// The string "*" stays a string in both directions.
	str := protoconv.ValueToProto(runtime.NewStringValue("*"), idx)
	if str.GetStringValue() != "*" {
		t.Errorf(`"*" crossed as %T, want a string`, str.GetKind())
	}
	strBack, err := protoconv.ProtoToValueIn(str, idx, nil)
	if err != nil {
		t.Fatalf(`protoconv.ProtoToValueIn("*"): %v`, err)
	}
	if strBack.Kind != runtime.ValString || strBack.Str() != "*" {
		t.Errorf(`round trip of "*" = %s (%v)`, strBack.Kind, strBack)
	}

	seq := runtime.NewSequence()
	seq.Append(runtime.Value{Kind: runtime.ValConst, Const: semantics.Value{Kind: semantics.ValInt, Int: 1}})
	seq.Append(unbounded)
	elements := protoconv.ValueToProto(runtime.NewSequenceValue(seq), idx).GetSequence().GetElements()
	if len(elements) != 2 {
		t.Fatalf("(1, *) crossed as %d elements", len(elements))
	}
	if _, ok := elements[1].GetKind().(*pb.Value_Infinity); !ok {
		t.Errorf("(1, *)#2 crossed as %T, want the infinity arm", elements[1].GetKind())
	}
}

// Evaluating the model reports the unbounded value on the arm and the ordinary
// string as text, so a client can tell them apart.
func TestInfinityEvaluate(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 4)
	modelHash := mustParse(t, srv, infinityWireModel)

	if pv := mustEvaluate(t, srv, modelHash, "U::unbounded"); !pv.GetInfinity() {
		t.Errorf("U::unbounded = %v, want the infinity arm", pv)
	}
	if pv := mustEvaluate(t, srv, modelHash, "U::star"); pv.GetStringValue() != "*" {
		t.Errorf(`U::star = %v, want the string "*"`, pv)
	}
	bounds := mustEvaluate(t, srv, modelHash, "U::bounds").GetSequence().GetElements()
	if len(bounds) != 2 || bounds[0].GetIntValue() != 1 || !bounds[1].GetInfinity() {
		t.Errorf("U::bounds = %v, want (1, *)", bounds)
	}
}

// The arm is advertised under its own capability, so a client can require it; a
// service withholding it reports the value as unsupported — nested in a
// structured value included — and refuses one sent to it rather than reading it
// as another value. The string "*" is unaffected.
func TestInfinityCapability(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	found := false
	for _, c := range Capabilities() {
		found = found || c == CapabilityInfinityValue
	}
	if !found {
		t.Errorf("capabilities %v do not include %q", Capabilities(), CapabilityInfinityValue)
	}

	withheld := mustNewServiceWithout(t, CapabilityInfinityValue)
	modelHash := mustParse(t, withheld, infinityWireModel)

	const want = "unsupported: unbounded value *"
	got := mustEvaluate(t, withheld, modelHash, "U::unbounded")
	if got.GetInfinity() || got.GetNull() != want {
		t.Errorf("U::unbounded without %s = %v, want null %q", CapabilityInfinityValue, got, want)
	}
	if pv := mustEvaluate(t, withheld, modelHash, "U::star"); pv.GetStringValue() != "*" {
		t.Errorf(`U::star without %s = %v, want the string "*"`, CapabilityInfinityValue, pv)
	}
	bounds := mustEvaluate(t, withheld, modelHash, "U::bounds").GetSequence().GetElements()
	if len(bounds) != 2 || bounds[1].GetNull() != want {
		t.Errorf("U::bounds without %s = %v, want the element withheld", CapabilityInfinityValue, bounds)
	}

	nested := &pb.Value{Kind: &pb.Value_Sequence{Sequence: &pb.ValueSequence{Elements: []*pb.Value{infinityValue()}}}}
	for name, input := range map[string]*pb.Value{"unbounded": infinityValue(), "nested": nested} {
		_, err := withheld.ExecuteAction(ctx, &pb.ExecuteActionRequest{
			ModelHash:      modelHash,
			ActionSymbolId: "U::pass",
			Inputs:         map[string]*pb.Value{"x": input},
		})
		if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), CapabilityInfinityValue) {
			t.Errorf("ExecuteAction with %s input without %s: err = %v, want UNIMPLEMENTED naming the capability", name, CapabilityInfinityValue, err)
		}
	}
}

// TestProtoToValueRefusesAFalseInfinityArm refuses the infinity arm sent as
// false, directly and nested: the arm is the unbounded value itself, so false
// states no value and must not be read as one.
func TestProtoToValueRefusesAFalseInfinityArm(t *testing.T) {
	t.Parallel()
	falseArm := &pb.Value{Kind: &pb.Value_Infinity{Infinity: false}}
	for _, tc := range []struct {
		name string
		sent *pb.Value
	}{
		{"directly", falseArm},
		{"in a sequence", &pb.Value{Kind: &pb.Value_Sequence{Sequence: &pb.ValueSequence{Elements: []*pb.Value{falseArm}}}}},
		{"in an array", &pb.Value{Kind: &pb.Value_Array{Array: &pb.Array{Dimensions: []int64{1}, Elements: []*pb.Value{falseArm}}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := protoconv.ProtoToValueIn(tc.sent, nil, nil); !errors.Is(err, protoconv.ErrInfinityNotAsserted) {
				t.Errorf("error %v, want the infinity arm refused", err)
			}
		})
	}
	if got, err := protoconv.ProtoToValueIn(infinityValue(), nil, nil); err != nil || !got.Const.IsUnbounded() {
		t.Errorf("infinity: true read as %v (%v), want the unbounded value", got.Kind, err)
	}
}

// TestNegativeInfinityRoundTrip: `-*`, the Real below every number, crosses as the double that holds it,
// leaving the infinity arm to `*` alone; either infinity sent as a double reads back as what it denotes.
func TestNegativeInfinityRoundTrip(t *testing.T) {
	t.Parallel()
	idx := symbols.NewIndex()
	negative := runtime.Value{Kind: runtime.ValConst, Const: semantics.NegativeInfinity()}

	pv := protoconv.ValueToProto(negative, idx)
	if realValue, ok := pv.GetKind().(*pb.Value_RealValue); !ok || !math.IsInf(realValue.RealValue, -1) {
		t.Fatalf("-* crossed as %v, want the real -Inf", pv)
	}
	back, err := protoconv.ProtoToValueIn(pv, idx, nil)
	if err != nil {
		t.Fatalf("ProtoToValueIn: %v", err)
	}
	if back.Kind != runtime.ValConst || !back.Const.IsNegativeInfinity() {
		t.Errorf("round trip of -* = %s (%v)", back.Kind, back)
	}

	positive, err := protoconv.ProtoToValueIn(&pb.Value{Kind: &pb.Value_RealValue{RealValue: math.Inf(1)}}, idx, nil)
	if err != nil {
		t.Fatalf("ProtoToValueIn(+Inf): %v", err)
	}
	if positive.Kind != runtime.ValConst || !positive.Const.IsUnbounded() {
		t.Errorf("the real +Inf read as %s (%v), want *", positive.Kind, positive)
	}

	srv := mustNewService(t, 4)
	modelHash := mustParse(t, srv, `
package N {
  private import ScalarValues::*;
  attribute lowest : Real = -*;
  attribute below = 1 - *;
  attribute restored = -(-*);
  attribute bounds [*] = (-*, 0, *);
}
`)
	for _, name := range []string{"N::lowest", "N::below"} {
		if got := mustEvaluate(t, srv, modelHash, name); !math.IsInf(got.GetRealValue(), -1) {
			t.Errorf("%s = %v, want the real -Inf", name, got)
		}
	}
	if got := mustEvaluate(t, srv, modelHash, "N::restored"); !got.GetInfinity() {
		t.Errorf("N::restored = %v, want the infinity arm", got)
	}
	bounds := mustEvaluate(t, srv, modelHash, "N::bounds").GetSequence().GetElements()
	if len(bounds) != 3 || !math.IsInf(bounds[0].GetRealValue(), -1) || bounds[1].GetIntValue() != 0 || !bounds[2].GetInfinity() {
		t.Errorf("N::bounds = %v, want (-*, 0, *)", bounds)
	}
}
