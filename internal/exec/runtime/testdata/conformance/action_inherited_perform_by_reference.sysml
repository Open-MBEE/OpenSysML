package P {
	action def Base {
		out result : ScalarValues::Integer;
		action bump { out n : ScalarValues::Integer = 7; }
		perform action c ::> bump;
	}
	// A step redefining a performing step without restating the reference still
	// performs the action that reference names where it was written (SysML 7.17.6).
	action def Derived :> Base {
		action c2 :>> c;
		action read { assign result := c2.n; }
		first c2 then read;
	}
}
