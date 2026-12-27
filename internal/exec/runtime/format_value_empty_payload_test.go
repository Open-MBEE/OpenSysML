package runtime

import "testing"

// A value of a payload-carrying kind built with no payload formats as unknown
// in every rendering instead of dereferencing the absent payload.
func TestRuntimeRobustnessFormatValueWithoutPayload(t *testing.T) {
	kinds := []ValueKind{
		ValArray, ValVector, ValVectorQuantity, ValMeasurementRef, ValTensorQuantity,
		ValCoordinateFrame, ValCoordinateTransformation,
		ValSequence, ValSet, ValVariant, ValQuantity, ValInstance, ValEnumLiteral, ValString,
	}
	_, _, ctx := buildRuntime(t, "<test>", parseAndBuild(t, "package test {}"))
	speller := &objectSpeller{ctx: ctx, names: func(name string) string { return name }, numbers: make(map[int64]int)}
	for _, kind := range kinds {
		t.Run(kind.String(), func(t *testing.T) {
			v := Value{Kind: kind}
			_ = FormatValue(v)
			_ = FormatTraceValue(v)
			_ = speller.value(v, 0)
		})
	}
	for _, kind := range kinds[:7] {
		if got := FormatValue(Value{Kind: kind}); got != unknownText {
			t.Errorf("FormatValue of an empty %s = %q, want %q", kind, got, unknownText)
		}
	}
}
