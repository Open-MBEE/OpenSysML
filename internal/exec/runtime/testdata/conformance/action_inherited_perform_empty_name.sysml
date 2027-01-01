package P {
	action def '' { out n : ScalarValues::Integer = 7; }
	action def Base {
		out result : ScalarValues::Integer;
		action c : '';
	}
	// The empty name is a name: a step redefining one typed by it still performs it (SysML 7.17.6).
	action def Derived :> Base {
		action c2 :>> c;
		action read { assign result := c2.n; }
		first c2 then read;
	}
}
