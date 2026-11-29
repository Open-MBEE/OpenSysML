// A binding a part inherits names the calc usage the part has: where a
// specialization redefines the usage, under the same name or another, at any
// depth or in a usage body, the inherited binding reads the redefining usage,
// not a new usage declared under the name the redefinition gave up.
package test {
	private import ScalarValues::*;

	abstract calc def Label {
		return result : String;
	}
	calc def Ok :> Label {
		return :>> result = "ok";
	}
	calc def Other :> Label {
		return :>> result = "other";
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

	part def Base {
		calc computation : Label;
		attribute value : String = computation.result;
		attribute x : Integer = 4;
		calc scaled : Increment { in n = x; }
		attribute scaledValue : Integer = scaled.result;
	}
	part def Derived :> Base {
		calc :>> computation : Ok;
		calc :>> scaled : Tenfold;
	}
	part def Renamed :> Base {
		calc concrete :>> computation : Ok;
	}
	part def Deeper :> Derived;
	part def Twice :> Derived {
		calc :>> computation : Other;
	}

	part rig {
		part sample : Derived;
		part renamed : Renamed;
		part deeper : Deeper;
		part twice : Twice;
		part local : Derived {
			calc :>> computation : Other;
		}
		part reused : Renamed {
			calc computation : Other;
		}
		part unredefined : Base;
		attribute viaSample : String = sample.value;
	}
}
