// The same action performed by a bucket writes that bucket's water, each pour
// reading what the one before it left (SysML v2 §7.17.9: the referent is a
// feature of the target occurrence).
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
