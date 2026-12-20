// An expression body is a calculation body, so it declares referential and directed
// features and a feature typed with `defined by`, as well as its `in` parameters.
package BodyDirectedMembers {
	attribute def T;
	calc def F { in g; return : ScalarValues::Integer; }
	action def A {
		attribute x : ScalarValues::Integer;
		attribute y : ScalarValues::Integer;
		assign x := F({ ref a = y; a });
		assign x := F({ ref attribute a = y; a });
		assign x := F({ out a; 1 });
		assign x := F({ inout attribute a; 1 });
		assign x := F({ in attribute a = y; out attribute b; a });
		assign x := F({ in ref part p; 1 });
		assign x := F({ a defined by T; a });
		assign x := F({ in k = y { attribute a; attribute b = a; } k });
	}
}
