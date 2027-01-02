// An action a part declares without `perform` is one of its ownedActions (Parts.sysml): a run of
// it on the part is a value of the feature, which a requirement the part satisfies reads.
package test {
	private import ScalarValues::*;

	requirement def Bounded {
		subject c : Counter;
		require constraint { c.run.x <= c.cap }
	}

	part def Counter {
		attribute cap : Integer default = 2;
		satisfy requirement bounded : Bounded;

		action run {
			attribute x : Integer := 0;
			first start;
			then action a { assign x := 1; }
			then action b { assign x := 5; }
			then action c { assign x := 0; }
			then done;
		}
	}

	part tight : Counter;
	part roomy : Counter {
		attribute :>> cap = 9;
	}
}
