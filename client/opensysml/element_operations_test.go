package opensysml_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/client/opensysml"
)

func TestInvokeOperationEvaluatesSpecOperationsOverBothTransports(t *testing.T) {
	for name, client := range elementPropertiesClients(t) {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			model, err := client.ParseSource(ctx, elementPropertiesSource)
			if err != nil {
				t.Fatal(err)
			}
			specializes, err := client.InvokeOperation(ctx, model, "EP::Pair", "specializes",
				opensysml.ElementArgument("supertype", "EP::Unit"))
			if err != nil {
				t.Fatal(err)
			}
			if value, ok := specializes.Bool(); !ok || !value || specializes.DefiningClass != "Type" || specializes.Many {
				t.Errorf("Pair.specializes(Unit) = %+v", specializes)
			}
			supertypes, err := client.InvokeOperation(ctx, model, "EP::Pair", "supertypes", opensysml.BoolArgument("excludeImplied", true))
			if err != nil {
				t.Fatal(err)
			}
			var names []string
			for _, element := range supertypes.Elements() {
				names = append(names, element.QualifiedName)
			}
			if !slices.Equal(names, []string{"EP::Unit"}) || !supertypes.Many {
				t.Errorf("Pair.supertypes(true) = %v", names)
			}
			inherited, err := client.InvokeOperation(ctx, model, "EP::Pair", "inheritedMemberships",
				opensysml.BoolArgument("excludeImplied", true))
			if err != nil {
				t.Fatal(err)
			}
			if len(inherited.Elements()) != 1 || inherited.Elements()[0].Metaclass != "FeatureMembership" {
				t.Errorf("Pair.inheritedMemberships(excludeImplied) = %+v", inherited.Values)
			}
			resolved, err := client.InvokeOperation(ctx, model, "EP::Pair", "resolve", opensysml.StringArgument("qualifiedName", "Unit::p"))
			if err != nil {
				t.Fatal(err)
			}
			if len(resolved.Elements()) != 1 {
				t.Errorf("Pair.resolve(Unit::p) = %+v", resolved.Values)
			}

			undeclared, err := client.InvokeOperation(ctx, model, "EP::Pair", "isSubactionUsage")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(undeclared.Unsupported, "declares no operation isSubactionUsage") || len(undeclared.Values) != 0 {
				t.Errorf("an undeclared operation answered %+v", undeclared)
			}
			var failure *opensysml.FailureError
			if _, err := client.InvokeOperation(ctx, model, "EP::Nope", "allSupertypes"); !errors.As(err, &failure) {
				t.Errorf("an unknown element: error %v, want a FailureError", err)
			}
		})
	}
}
