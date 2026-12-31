// A binding a part inherits names the calc usage the part has: where a
// specialization redefines the usage, under the same name or another, at any
// depth or in a usage body, the inherited binding reads the redefining usage,
// not a new usage declared under the name the redefinition gave up, and a
// member the inherited path names is read under the name the redefining usage gives it,
// not a new member declared under the name it gave up, or under its own name where the
// redefining member is unnamed, the rest of the path still naming the features it was
// written for.
package test {
	private import ScalarValues::*;
	private import VerificationCases::*;

	abstract calc def Label {
		return result : String;
	}
	calc def Ok :> Label {
		return :>> result = "ok";
	}
	calc def Other :> Label {
		return :>> result = "other";
	}
	calc def Unnamed :> Label {
		return : String = "unnamed";
	}
	abstract calc def Scale {
		in n : Integer;
		return result : Integer;
	}
	calc def Increment :> Scale {
		return :>> result = n + 1;
	}
	calc def Tenfold :> Scale {
		return :>> result = n * 10;
	}

	part def Reading {
		attribute level : Integer default = 1;
	}
	part def Relabelled :> Reading {
		attribute corrected :>> level = 2;
		attribute level : Integer = 3;
	}
	part relabelled : Relabelled;
	calc def Probe {
		return result : Reading;
	}
	calc def RenamedProbe :> Probe {
		return reading :>> result = relabelled;
	}
	calc def ShadowedProbe :> Probe {
		return reading :>> result = relabelled;
		part result : Reading;
	}

	part def Operator {
		attribute id : Integer default = 7;
	}
	verification def Check {
		subject n : Integer;
		part gear : Operator;
		return verdict : VerdictKind = PassIf(n > 0);
	}

	part def Base {
		verification check : Check { subject n = 3; }
		calc probe : Probe;
		attribute probed : Integer = probe.result.level;
		attribute gearId : Integer = check.gear.id;
		calc computation : Label;
		attribute value : String = computation.result;
		attribute x : Integer = 4;
		calc scaled : Increment { in n = x; }
		attribute scaledValue : Integer = scaled.result;
	}
	part def Derived :> Base {
		calc :>> computation : Ok;
		calc :>> scaled : Tenfold { return :>> result; }
	}
	part def Renamed :> Base {
		verification :>> check : Check {
			part cog :>> gear { attribute :>> id = 9; }
		}
		calc :>> probe : RenamedProbe;
		calc concrete :>> computation : Ok;
	}
	part def Shadowed :> Base {
		verification :>> check : Check {
			part cog redefines Check::gear { attribute :>> id = 9; }
			part gear : Operator { attribute :>> id = 11; }
		}
		calc :>> probe : ShadowedProbe;
		calc concrete :>> computation : Ok;
		calc computation : Other;
		attribute cogId : Integer = check.cog.id;
		attribute newGearId : Integer = check.gear.id;
		attribute newValue : String = computation.result;
	}
	part def Anonymous :> Base {
		calc :>> computation : Unnamed;
	}
	part def Deeper :> Derived;
	part def Twice :> Derived {
		calc :>> computation : Other { return :>> result; }
	}

	part rig {
		part sample : Derived;
		part renamed : Renamed;
		part shadowed : Shadowed;
		part anonymous : Anonymous;
		part inline : Base {
			calc :>> computation : Label { return : String = "inline"; }
		}
		part deeper : Deeper;
		part twice : Twice;
		part local : Derived {
			calc :>> computation : Other { return :>> result; }
		}
		part reused : Renamed {
			calc computation : Other;
		}
		part unredefined : Base;
		attribute viaSample : String = sample.value;
	}
}
