// An untargeted assignment in an action a part definition owns writes a feature
// of the part performing it (SysML v2 §7.17.9). Run on behalf of no object, the
// write is refused asking for one, rather than kept as a value of each step.
package test {
	private import ScalarValues::Integer;

	part def Bucket {
		attribute water : Integer := 0;
		action fill {
			action pour1 { assign water := water + 3; }
			then action pour2 { assign water := water + 3; }
		}
	}
	part bucket : Bucket;
}
