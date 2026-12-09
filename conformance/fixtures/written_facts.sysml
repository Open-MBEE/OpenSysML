package Demo {
	part def Base;
	part def <V> Vehicle :> Base {
		doc locale "en_US" /* A vehicle. */
		comment note locale "en_GB" /* Reviewed. */
		rep source language "ocl" /* self.mass > 0 */
		attribute mass default = 1500;
		ref part driver;
		attribute odometer := 0;
	}
	individual part def Car :> Vehicle;
	comment remark about Vehicle /* Elsewhere. */
	connection def Link {
		end part a;
		end part b;
	}
}
