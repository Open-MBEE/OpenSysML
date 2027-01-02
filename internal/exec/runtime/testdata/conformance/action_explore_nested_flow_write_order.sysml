// The one step of Derived's flow performs a flow of its own whose two writes no
// succession orders: the order among them is open though no other step of Derived is.
package test {
	private import ScalarValues::*;

	action def T {
		out n : Integer default = 0;
		action x { assign n := 1; }
		action y { assign n := 2; }
	}

	action def Derived {
		out result : Integer;
		action a : T;
		action r { assign result := a.n; }
		first a then r;
	}
}
