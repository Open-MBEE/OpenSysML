// A feature chain through a calc usage reads the usage's feature the chain ends at
// (KerML 7.3.4.6), whether or not the calculation computes a result: its attributes
// and nested usages hold values of their own (SysML 7.19.1). Only a read of the result
// or of an output the usage never binds has no value.
package test {
	private import ScalarValues::*;

	calc def Constant {
		attribute t : Integer = 2;
	}
	calc def Scaled {
		in n : Integer;
		attribute t : Integer = n * 4;
	}
	calc def Unbound {
		out o : Integer;
		attribute t : Integer = 2;
	}
	abstract calc def Template {
		attribute t : Integer default = 2;
	}
	calc def Derived {
		attribute t : Integer = 2;
		attribute s : Integer = t * 3;
		part q {
			attribute z : Integer = 5;
		}
	}
	calc def Nesting {
		calc inner : Constant;
		attribute u : Integer = inner.t + 1;
	}
	calc def Returning {
		calc inner : Constant;
		return : Integer = inner.t + 1;
	}
	calc def Label {
		return result : Integer;
	}
	calc def Unlabelled :> Label {
		attribute t : Integer = 2;
	}
	// An `inout` holds what the usage is given, or its default.
	calc def Exchanging {
		inout x : Integer;
	}
	calc def Defaulting {
		inout x : Integer = 7;
	}
	// A part named `result` is no result parameter, also beside one named otherwise.
	calc def Housing {
		part result {
			attribute z : Integer = 5;
		}
	}
	calc def Answering {
		return ans : Integer;
		part result {
			attribute z : Integer = 5;
		}
	}
	calc def Enclosing {
		calc inner : Constant;
		calc unbound : Unbound;
		return : Integer = 1;
	}
	part def Vehicle {
		attribute mass : Integer = 10;
	}
	analysis def Surveying {
		subject v : Vehicle;
		attribute t : Integer = 2;
	}

	calc shared : Constant;
	attribute viaPackage : Integer = shared.t;

	part def Host {
		calc c : Constant;
		calc d : Derived;
		attribute h : Integer = c.t + d.s;
	}

	part rig {
		calc c : Constant;
		calc scaled : Scaled { in n = 2; }
		calc unbound : Unbound;
		calc local { attribute t : Integer = 7; }
		calc unvalued { attribute t : Integer; }
		calc unvaluedReturning { attribute t : Integer; return : Integer = 1; }
		calc written { attribute t : Integer; assign t := 4; }
		calc optional { attribute t : Integer[0..1]; }
		calc templated : Template;
		calc redefined : Template { attribute :>> t = 9; }
		calc derived : Derived;
		calc nesting : Nesting;
		calc returning : Returning;
		calc unlabelled : Unlabelled;
		calc exchanging : Exchanging { inout x = 7; }
		calc defaulting : Defaulting;
		calc housing : Housing;
		calc answering : Answering;
		calc enclosing : Enclosing;
		analysis surveying : Surveying;
		part host : Host;

		attribute compared : Boolean = c.t == 2;
		attribute constant : Integer = c.t;
		attribute twice : Integer = c.t + c.t;
		attribute viaInput : Integer = scaled.t;
		attribute besideOutput : Integer = unbound.t;
		attribute viaLocalBody : Integer = local.t;
		attribute viaAbstract : Integer = templated.t;
		attribute viaRedefinition : Integer = redefined.t;
		attribute viaAttribute : Integer = derived.s;
		attribute viaPart : Integer = derived.q.z;
		attribute viaNested : Integer = nesting.inner.t;
		attribute fromNested : Integer = nesting.u;
		attribute nestedResult : Integer = returning.result;
		attribute viaHost : Integer = host.c.t;
		attribute hostTotal : Integer = host.h;
		attribute besideResult : Integer = unlabelled.t;
		attribute shared : Integer = viaPackage;
		attribute viaInout : Integer = exchanging.x;
		attribute viaInoutDefault : Integer = defaulting.x;
		attribute viaPartNamedResult : Integer = housing.result.z;
		attribute besideNamedResult : Integer = answering.result.z;
		// The subject a case binds nothing to holds no value, with or without a result.
		attribute unboundSubject : Integer = surveying.v.mass;

		// An attribute stated without a value holds none
		// until a step of the body writes one.
		attribute unvaluedLocal : Integer = unvalued.t;
		attribute unvaluedBesideResult : Integer = unvaluedReturning.t;
		attribute writtenLocal : Integer = written.t;
		attribute optionalLocal : Integer[0..1] = optional.t;

		attribute noResult : Integer = c.result;
		attribute noOutput : Integer = unbound.o;
		attribute noInheritedResult : Integer = unlabelled.result;
		attribute noNestedResult : Integer = nesting.inner.result;
		attribute noNamedResult : Integer = answering.ans;
		// A nested usage read for itself is read for its result.
		ref noNestedUsageResult = enclosing.inner;
		ref noNestedUsageOutput = enclosing.unbound;
	}
}
