package passes

import (
	"fmt"
	"strings"
	"testing"
)

// A feature's type is read from its value once, however many readers name the feature: a
// chain whose every value names the next feature twice is typed in time linear in its length.
func TestExprTypesAValueReadByManyOnce(t *testing.T) {
	const links = 60
	var features strings.Builder
	for i := range links {
		fmt.Fprintf(&features, "attribute f%d = f%d + f%d; ", i, i+1, i+1)
	}
	fmt.Fprintf(&features, "attribute f%d = 1; ", links)
	wantOneDiag(t,
		"package P { "+features.String()+"attribute z : ScalarValues::String = f0; }",
		"cannot bind Natural value to a feature typed by String")
}

// A type read while a value that names itself is being typed is provisional and is not kept:
// `a` is untyped while `b` is being typed, and typed by `b` to a reader that asks afterwards.
func TestExprTypesAValueCycleTheSameForEveryReader(t *testing.T) {
	const cycle = "attribute a = b; attribute b = (a == true); "
	for _, readers := range []string{
		"attribute y : ScalarValues::String = a; attribute z : ScalarValues::String = b;",
		"attribute z : ScalarValues::String = b; attribute y : ScalarValues::String = a;",
	} {
		wantDiags(t, "package P { "+cycle+readers+" }",
			"cannot bind Boolean value to a feature typed by String",
			"cannot bind Boolean value to a feature typed by String")
	}
}
