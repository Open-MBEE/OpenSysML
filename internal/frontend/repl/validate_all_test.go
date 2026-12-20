//go:build !sysml_re && !sysml_novalidateall

package repl

import (
	"strings"
	"testing"
)

// validateAllFixture declares usages whose inherited assertions hold, fail (one in a
// nested part) and cannot be decided, and one nothing is asserted about.
const validateAllFixture = `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        attribute pressureDrop : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
        assert constraint maxPressureDrop { pressureDrop <= 0.005 }
    }
    part feedwaterPipe : Pipe { :>> velocity = 2.1; :>> pressureDrop = 0.0139; }
    part steamPipe : Pipe { :>> velocity = 1.0; :>> pressureDrop = 0.001; }
    part def Tank;
    part tank : Tank;
    part def Circuit {
        part inner : Pipe { :>> velocity = 5.0; :>> pressureDrop = 0.0; }
    }
    part circuit : Circuit;
    package Spares {
        part openPipe : Pipe;
    }
}
`

// TestValidateAllValidatesEveryDeclaredUsage checks that the sweep reports each declared
// usage as %validate does, nested parts included, and passes over an unasserted one.
func TestValidateAllValidatesEveryDeclaredUsage(t *testing.T) {
	s := loadSource(t, validateAllFixture)
	out := run(t, s, "%validate-all")
	wantsInOrder(t, out,
		"✓ assert constraint maxVelocity holds (on Plant::feedwaterPipe ID: 1)",
		"✗ assert constraint maxPressureDrop fails (on Plant::feedwaterPipe ID: 1)",
		"  Assertion evaluated to false: pressureDrop <= 0.005",
		"✗ Plant::feedwaterPipe is not valid: 1 of 2 assertions fails",
		"✓ Plant::steamPipe is valid: all 2 assertions hold",
		"✗ assert constraint maxVelocity fails (on Plant::circuit.inner",
		"✗ Plant::circuit is not valid: 1 of 2 assertions fails",
		"? Plant::Spares::openPipe is not shown valid: 2 of 2 assertions undecided",
	)
	for _, unswept := range []string{"tank", "Plant::Circuit::inner", "Plant::Pipe "} {
		if strings.Contains(out, unswept) {
			t.Errorf("%%validate-all reported %q:\n%s", unswept, out)
		}
	}
	if got := WorstStatus(s.ValidateModel("")); got != VerdictUnresolved {
		t.Errorf("status = %v, want unresolved", got)
	}
}

// TestValidateAllValidatesTheObjectAlreadyHeld checks that a usage an object is held
// under is validated as that object, and that one the sweep made is kept.
func TestValidateAllValidatesTheObjectAlreadyHeld(t *testing.T) {
	s := loadSource(t, validateAllFixture)
	wants(t, run(t, s, "%instantiate Plant::steamPipe"), "ID: 1")
	out := run(t, s, "%validate-all")
	wants(t, out, "(on Plant::steamPipe ID: 1)", "(on Plant::feedwaterPipe ID: 2)")
	wants(t, run(t, s, "%validate-all"), "(on Plant::steamPipe ID: 1)", "(on Plant::feedwaterPipe ID: 2)")
	wants(t, run(t, s, "%validate feedwaterPipe"), "(on Plant::feedwaterPipe ID: 2)")
}

// TestValidateAllNamed checks that a name narrows the sweep to one usage or one
// package's, and that a name with nothing to validate is reported, not read as valid.
func TestValidateAllNamed(t *testing.T) {
	s := loadSource(t, validateAllFixture+"package Other { alias steam for Plant::steamPipe; }\n")
	for _, name := range []string{"Plant::steamPipe", "steamPipe", "Other::steam"} {
		out := run(t, s, "%validate-all "+name)
		wants(t, out, "✓ Plant::steamPipe is valid: all 2 assertions hold")
		if strings.Contains(out, "feedwaterPipe") {
			t.Errorf("%%validate-all %s swept another usage:\n%s", name, out)
		}
		if got := WorstStatus(s.ValidateModel(name)); got != VerdictHolds {
			t.Errorf("%s: status = %v, want holds", name, got)
		}
	}
	spares := run(t, s, "%validate-all Plant::Spares")
	wants(t, spares, "? Plant::Spares::openPipe is not shown valid")
	if strings.Contains(spares, "steamPipe") {
		t.Errorf("%%validate-all Plant::Spares swept the enclosing package:\n%s", spares)
	}
	for _, name := range []string{"Plant::tank", "Plant::Pipe", "Plant::Circuit"} {
		wants(t, run(t, s, "%validate-all "+name), "error: "+name+" states no assertion about a declared usage")
		if got := WorstStatus(s.ValidateModel(name)); got != VerdictUnresolved {
			t.Errorf("%s: status = %v, want unresolved", name, got)
		}
	}
	wants(t, run(t, s, "%validate-all Plant::Nope"), "error:", "Nope")
	wants(t, run(t, s, "%validate-all a b"), "usage: %validate-all [name]")
}

// TestValidateAllOfAModelAssertingNothing checks that a model whose usages state no
// assertion is reported as such and holds, and that an empty session is refused.
func TestValidateAllOfAModelAssertingNothing(t *testing.T) {
	s := loadSource(t, "package E { part def Tank; part tank : Tank; part def Yard { part t : Tank; } part yard : Yard; }\n")
	wants(t, run(t, s, "%validate-all"), "✓ The model states no assertion about a declared usage")
	if got := WorstStatus(s.ValidateModel("")); got != VerdictHolds {
		t.Errorf("status = %v, want holds", got)
	}
	wants(t, run(t, NewSession(), "%validate-all"), "error: no declarations loaded")
}

// TestValidateAllValidatesEachUnnamedUsage checks that usages declared without a name
// are each validated as an object of their own, none standing in for another.
func TestValidateAllValidatesEachUnnamedUsage(t *testing.T) {
	s := loadSource(t, `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
    part : Pipe { :>> velocity = 1.0; }
    part : Pipe { :>> velocity = 9.0; }
}
`)
	wantsInOrder(t, run(t, s, "%validate-all"),
		"✓ assert constraint maxVelocity holds (on Plant::'' ID: 1)",
		"✗ assert constraint maxVelocity fails (on Plant::'' ID: 2)")
	if got := WorstStatus(s.ValidateModel("")); got != VerdictFails {
		t.Errorf("status = %v, want fails", got)
	}
}

// TestValidateAllReportsAnUnnamedNestedPartUnvalidated checks that a usage holding a
// part no name reaches is reported as not wholly validated, not passed over or valid.
func TestValidateAllReportsAnUnnamedNestedPartUnvalidated(t *testing.T) {
	s := loadSource(t, `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
    part def Box { part : Pipe { :>> velocity = 9.0; } }
    part box : Box;
    part crate : Box { part lid : Pipe { :>> velocity = 1.0; } }
}
`)
	wantsInOrder(t, run(t, s, "%validate-all"),
		"? Plant::box states no assertion to validate",
		"  Not validated: an unnamed part: no feature of the object holds it",
		"? Plant::crate is not shown valid: 1 assertion holds, but not every object it holds was reached",
		"  Not validated: an unnamed part: no feature of the object holds it")
	if got := WorstStatus(s.ValidateModel("")); got != VerdictUnresolved {
		t.Errorf("status = %v, want unresolved", got)
	}
}

// TestValidateAllValidatesTheObjectsAUsageDenotes checks that a usage binding objects,
// or holding several, is validated as those objects, not as one made in their place.
func TestValidateAllValidatesTheObjectsAUsageDenotes(t *testing.T) {
	s := loadSource(t, `package Plant {
    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
    part bad : Pipe { :>> velocity = 9.0; }
    part good : Pipe { :>> velocity = 1.0; }
    part same : Pipe = bad;
    part made : Pipe = new Pipe(9.0);
    part both : Pipe[2] = (good, bad);
    part three : Pipe[3] { :>> velocity = 9.0; }
    part open : Pipe[1..*];
}
`)
	out := run(t, s, "%validate-all")
	wantsInOrder(t, out,
		"✗ assert constraint maxVelocity fails (on Plant::bad ID: 1)",
		"✓ assert constraint maxVelocity holds (on Plant::good ID: 2)",
		"✗ assert constraint maxVelocity fails (on Plant::same ID: 1)",
		"✗ assert constraint maxVelocity fails (on Plant::made ID: 3)",
		"✓ assert constraint maxVelocity holds (on Plant::both ID: 2)",
		"✗ assert constraint maxVelocity fails (on Plant::both ID: 1)",
		"✗ assert constraint maxVelocity fails (on Plant::three ID: 4)",
		"✗ assert constraint maxVelocity fails (on Plant::three ID: 5)",
		"✗ assert constraint maxVelocity fails (on Plant::three ID: 6)",
		"Plant::open denotes <undetermined>: what the model leaves open was not validated",
	)
	if got := WorstStatus(s.ValidateModel("")); got != VerdictUnresolved {
		t.Errorf("status = %v, want unresolved", got)
	}
}

// TestValidateAllReachesEveryObjectOfACollection checks that the sweep validates the
// members a large collection makes only when reached, and the objects an open
// collection certainly holds beside reporting what it leaves open.
func TestValidateAllReachesEveryObjectOfACollection(t *testing.T) {
	const pipe = `    private import ScalarValues::*;
    part def Pipe {
        attribute velocity : Real;
        assert constraint maxVelocity { velocity <= 3.0 }
    }
`
	s := loadSource(t, "package Plant {\n"+pipe+"    part pipes : Pipe[1001] { :>> velocity = 9.0; }\n}\n")
	out := run(t, s, "%validate-all")
	wants(t, out, "✗ assert constraint maxVelocity fails (on Plant::pipes ID: 1001)")
	if got := strings.Count(out, "✗ Plant::pipes is not valid"); got != 1001 {
		t.Errorf("validated %d of 1001 pipes", got)
	}
	if got := WorstStatus(s.ValidateModel("")); got != VerdictFails {
		t.Errorf("status = %v, want fails", got)
	}

	s = loadSource(t, "package Plant {\n"+pipe+`    part pipes : Pipe[2..*];
    part bad : Pipe :> pipes { :>> velocity = 9.0; }
}
`)
	wants(t, run(t, s, "%validate-all Plant::pipes"),
		"✗ assert constraint maxVelocity fails (on Plant::pipes ID: 1)",
		"Plant::pipes denotes <undetermined>: what the model leaves open was not validated")
}

// TestValidateIsNotBlockedByAnUnnamedConnector checks that a connector declared without
// a name, which no feature holds and none need hold, leaves its owner fully validated.
func TestValidateIsNotBlockedByAnUnnamedConnector(t *testing.T) {
	s := loadSource(t, `package Plant {
    private import ScalarValues::*;
    part def End { port p; }
    part def Sys {
        attribute v : Real = 1.0;
        assert constraint limit { v <= 3.0 }
        part a : End;
        part b : End;
        connect a.p to b.p;
        interface connect a.p to b.p;
    }
    part sys : Sys;
}
`)
	for _, command := range []string{"%validate-all", "%validate Plant::sys"} {
		out := run(t, s, command)
		wants(t, out, "✓ Plant::sys is valid: its 1 assertion holds")
		if strings.Contains(out, "Not validated") {
			t.Errorf("%s reported an unnamed connector unvalidated:\n%s", command, out)
		}
	}
}

// TestValidateReachesAnUnnamedConnector checks that what the type of a connector
// declared without a name asserts is validated with the object owning it.
func TestValidateReachesAnUnnamedConnector(t *testing.T) {
	s := loadSource(t, `package Plant {
    private import ScalarValues::*;
    part def End;
    connection def Link {
        end x : End;
        end y : End;
        attribute load : Real = 9.0;
        assert constraint maxLoad { load <= 3.0 }
    }
    part def Sys {
        part a : End;
        part b : End;
        connection : Link connect a to b;
    }
    part sys : Sys;
}
`)
	for _, command := range []string{"%validate-all", "%validate Plant::sys"} {
		wants(t, run(t, s, command),
			"✗ assert constraint maxLoad fails (on Plant::sys.(unnamed connection) ID: ",
			"✗ Plant::sys is not valid: 1 of 1 assertion fails")
	}
	if got := WorstStatus(s.ValidateModel("")); got != VerdictFails {
		t.Errorf("status = %v, want fails", got)
	}
}

// TestValidateBoundsTheUnnamedConnectorsItReaches checks which unnamed connections of
// an object are validated: none a [0] multiplicity rules out or a redefined feature
// already holds, and none past a count or a nesting the validation cannot reach.
func TestValidateBoundsTheUnnamedConnectorsItReaches(t *testing.T) {
	model := func(load, nested, general, connection string) string {
		return `package Plant {
    private import ScalarValues::*;
    part def End;
    connection def Link {
        end x : End;
        end y : End;
        attribute load : Real` + load + `;
        assert constraint maxLoad { load <= 3.0 }` + nested + `
    }
    part def Base {
        part a : End;
        part b : End;
        connection installation : Link connect a to b { :>> load default 9.0; }
    }
    part def Sys` + general + ` {
        part c : End;
        part d : End;
        ` + connection + `
    }
    part sys : Sys;
}
`
	}
	for _, tc := range []struct {
		name, source string
		want         []string
		status       VerdictStatus
	}{
		{"none", model(" default 9.0", "", "", "connection : Link [0] connect c to d;"),
			[]string{"The model states no assertion about a declared usage"}, VerdictHolds},
		{"several", model(" default 9.0", "", "", "connection : Link [2] connect c to d;"),
			[]string{"Not validated: (unnamed connection): its multiplicity fixes no one object, and no feature of the object holds it"}, VerdictUnresolved},
		{"redefining", model("", "", " :> Base", "connection :>> installation { :>> load = 1.0; }"),
			[]string{"✓ assert constraint maxLoad holds (on Plant::sys.installation ID: ", "✓ Plant::sys is valid: its 1 assertion holds"}, VerdictHolds},
		{"nested in its own type", model(" default 1.0", "\n        part p : End;\n        part q : End;\n        connection : Link connect p to q;", "", "connection : Link connect c to d;"),
			[]string{"✓ assert constraint maxLoad holds (on Plant::sys.(unnamed connection).(unnamed connection) ID: ",
				"Objects nested beyond the depth the validation descends were not validated"}, VerdictUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSource(t, tc.source)
			out := run(t, s, "%validate-all")
			wants(t, out, tc.want...)
			if strings.Contains(out, "(unnamed connection).(unnamed connection).(unnamed connection)") {
				t.Errorf("validated a connection nested in its own type again:\n%s", out)
			}
			if got := WorstStatus(s.ValidateModel("")); got != tc.status {
				t.Errorf("status = %v, want %v", got, tc.status)
			}
		})
	}
}
