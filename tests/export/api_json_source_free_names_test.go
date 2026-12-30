package export_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/translate/convert"
)

// sourceFreeReadBack reads src back from its -interchange form, which records no spelling, as the
// corpus read-back gate does, and requires the notation to write the same document again.
func sourceFreeReadBack(t *testing.T, src string) string {
	t.Helper()
	options := convert.Options{Interchange: true}
	document, err := convert.ConvertWith("m.sysml", []byte(src), convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("to the interchange form: %v", err)
	}
	back, language, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
	if err != nil {
		t.Fatalf("read back: %v", err)
	}
	again, err := convert.ConvertWith("m."+language, back, convert.FormatSysML, convert.FormatAPIJSON, options)
	if err != nil {
		t.Fatalf("the notation read back does not convert: %v\n%s", err, back)
	}
	if !bytes.Equal(document, again) {
		t.Errorf("the notation read back states a different model\n%s", back)
	}
	return string(back)
}

// A member named only by its place keeps that place in a graph that records no spelling: an
// import, a view's `expose` and its `filter` each take a place of their own.
func TestUnnamedMembersKeepTheirPlaceFromInterchange(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct{ model, want string }{
		"an import after a library import": {`package P {
    private import SI::*;
    private import A::*;
    private import B::*;
    package A { part def X; }
    package B { part def Y; }
    part y : Y;
}
`, "private import B::*;"},
		"after an expose": {`package V {
    private import Views::*;
    part def P;
    part def Q;
    view def GV;
    view v : GV {
        expose P;
        expose Q;
        render asTreeDiagram;
    }
}
`, "render asTreeDiagram;"},
		"after a filter": {`package V {
    private import Views::*;
    part def P;
    view def GV;
    view v : GV {
        filter @SysML::PartUsage;
        render asTreeDiagram;
    }
}
`, "render asTreeDiagram;"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if back := sourceFreeReadBack(t, tc.model); !strings.Contains(back, tc.want) {
				t.Errorf("the notation read back lacks %q\n%s", tc.want, back)
			}
		})
	}
}

// A chain through a member that redefines without declaring a name reads back: the graph names
// that member by its place, the notation by the name it redefines, and both are the one element.
func TestChainThroughUnnamedRedefinitionReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	back := sourceFreeReadBack(t, `package T {
    part def Logical { part component; }
    part l : Logical { part :>> component; }
    allocation def A;
    allocation def LP :> A { end logical : Logical; end physical : Logical; }
    allocation a1 : LP allocate l to l;
    allocate l.component to l.component;
}
`)
	if want := "allocate l.component to l.component;"; !strings.Contains(back, want) {
		t.Errorf("the notation read back lacks %q\n%s", want, back)
	}
}

// An import of an alias reads back: the alias is named by the name it gives its member.
func TestAliasImportReadsBackFromInterchange(t *testing.T) {
	t.Parallel()
	back := sourceFreeReadBack(t, `package T {
    package Definitions {
        part def Vehicle;
        alias Car for Vehicle;
    }
    package Usages {
        private import Definitions::Car;
        part vehicle : Car;
    }
}
`)
	if want := "private import Definitions::Car;"; !strings.Contains(back, want) {
		t.Errorf("the notation read back lacks %q\n%s", want, back)
	}
}

// A decision's branches read back as branches: the unnamed `decide` they leave has no name a
// `first` could state, so each is written after it, the one without a guard as `else`.
func TestDecisionBranchesReadBackFromInterchange(t *testing.T) {
	t.Parallel()
	back := sourceFreeReadBack(t, `package T {
    action def Charge {
        action refill;
        action drain;
        action stop;
        attribute level : ScalarValues::Real;
        first start;
        then decide;
            if level < 1.0 then refill;
            if level > 9.0 then drain;
            else stop;
    }
}
`)
	for _, want := range []string{"if level < 1.0 then refill;", "if level > 9.0 then drain;", "else stop;"} {
		if !strings.Contains(back, want) {
			t.Errorf("the notation read back lacks %q\n%s", want, back)
		}
	}
}

// Known limits: each model writes a reference whose notation the reader cannot yet check, so the
// graph is refused by name and never spelled by guess. A fix moves its row out of this table.
func TestSourceFreeNameLimitsAreRefused(t *testing.T) {
	t.Parallel()
	const unread = "does not read back as a reference"
	for name, tc := range map[string]struct{ file, model, target string }{
		"a bound value reading a port's feature": {"m.sysml", `package T {
    part def FuelCmd;
    part def VehicleA {
        perform action 'provide power' { in fuelCmd : FuelCmd; }
    }
    part vehicle : VehicleA {
        port fuelCmdPort {
            in fuelCmd : FuelCmd;
        }
        perform 'provide power' :>> VehicleA::'provide power' {
            in fuelCmd = fuelCmdPort.fuelCmd;
        }
    }
}
`, "T::vehicle::fuelCmdPort"},
		"a variant that names a member": {"m.sysml", `package T {
    part def P { attribute a; }
    part def Q :> P;
    attribute def B;
    part q : Q;
    variation part v : P {
        variant q {
            attribute b : B :>> a;
        }
    }
}
`, "T::B"},
		"a unit imported by its short name": {"m.sysml", `package T {
    private import SI::km;
    requirement def BrakingRequirement { attribute speedLimit; }
    part vehicle1;
    satisfy requirement braking : BrakingRequirement by vehicle1 {
        :>> speedLimit = 100[km/h];
    }
}
`, "SI::kilometre"},
		"a satisfy requirement binding its subject": {"m.sysml", `package T {
    satisfy requirement sr : R subsets Requirements::requirementChecks,
        Constraints::assertedConstraintChecks {
        subject subj redefines R::subj = f;
        bind subj = subj::f_expr.result;
    }
}
`, "T::sr::subj"},
		"a KerML result typed by an imported library type": {"m.kerml", `package T {
    private import Base::Anything;
    function UnaryFunction {in x : Anything; return: Anything;}
    function apply {
        in expr fn : UnaryFunction;
        in value : Anything;
        return : Anything = fn(value);
    }
}
`, "Base::Anything"},
		"an import of a library function beside a wildcard import that also reaches it": {"m.kerml", `package T {
    private import ScalarFunctions::*;
    private import BaseFunctions::ToString;
    expr totalMass: TotalMass { in mass; in sub; }
}
`, "BaseFunctions::ToString"},
		"a KerML succession declaring its ends": {"m.kerml", `package T {
    class A {
        feature a : A;
        feature b : A;
        succession {
            end feature references a;
            end feature references b;
        }
    }
}
`, "T::A::a"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			document, err := convert.ConvertWith(tc.file, []byte(tc.model), convert.FormatSysML, convert.FormatAPIJSON,
				convert.Options{Interchange: true})
			if err != nil {
				t.Fatalf("to the interchange form: %v", err)
			}
			back, _, err := convert.ModelNotation("m.json", document, convert.FormatAPIJSON, nil)
			if err == nil {
				t.Fatalf("the limit no longer holds: move this row to a read-back test\n%s", back)
			}
			if message := err.Error(); !strings.Contains(message, unread) || !strings.Contains(message, "the reference to "+tc.target+" from") {
				t.Errorf("refused for another reason than the unread reference to %s: %v", tc.target, err)
			}
		})
	}
}

// A transition leaving a state that redefines without declaring a name names it by the name it
// inherits: `first on`, not the branch form, which would drop the transition's name and trigger.
func TestTransitionFromUnnamedRedefinitionReadsBackFromInterchange(t *testing.T) {
	for name, transition := range map[string]string{
		"plain":   "transition t first on then off;",
		"trigger": "transition t first on accept Sig then off;",
	} {
		t.Run(name, func(t *testing.T) {
			back := sourceFreeReadBack(t, `package T {
    attribute def Sig;
    state def Base { state on; state off; }
    state s : Base {
        state :>> on;
        `+transition+`
        state :>> off;
    }
}
`)
			if !strings.Contains(back, transition) {
				t.Errorf("the transition is not written as %q\n%s", transition, back)
			}
		})
	}
}

// An alias takes the place it is written at, after the `filter` before it, not the place of the
// element it names.
func TestAliasKeepsItsPlaceAfterFilterFromInterchange(t *testing.T) {
	for name, src := range map[string]string{
		"named members": `package T {
    part def A;
    filter true;
    alias B for A;
    part b : B;
}
`,
		"unnamed member between": `package T {
    part def A;
    filter true;
    part;
    alias B for A;
    part c;
}
`,
	} {
		t.Run(name, func(t *testing.T) {
			back := sourceFreeReadBack(t, src)
			filter, alias := strings.Index(back, "filter true;"), strings.Index(back, "alias B for A;")
			if filter < 0 || alias < filter {
				t.Errorf("the alias is not written after the filter\n%s", back)
			}
		})
	}
}
