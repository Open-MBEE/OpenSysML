// A usage that redefines an inherited feature under another name does not inherit
// it (KerML 7.3.4.5, 8.3.3.1.10), so a feature it declares under the freed name is
// the one that name denotes in it: read through a calc, analysis or verification
// usage, the name answers the new feature's value and the redefining feature keeps
// its own, as on a part. A redefinition that keeps the name answers its own value.
package test {
	private import ScalarValues::*;
	private import VerificationCases::*;

	part def Operator { attribute id : Integer default = 7; }

	verification def Check {
		subject n : Integer;
		attribute tol : Integer default = 1;
		part gear : Operator;
		return verdict : VerdictKind = PassIf(n > 0);
	}
	calc def Compute {
		attribute tol : Integer default = 1;
		return r : Integer = 10;
	}
	analysis def Study {
		subject n : Integer;
		attribute tol : Integer default = 1;
		return r : Integer = n;
	}

	part def Base {
		verification check : Check { subject n = 3; }
		calc compute : Compute;
		analysis study : Study { subject n = 3; }
		calc kept : Compute;
	}
	part def Changed :> Base {
		verification :>> check : Check {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
			part cog redefines Check::gear { attribute :>> id = 9; }
			part gear : Operator { attribute :>> id = 11; }
		}
		calc :>> compute : Compute {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
		}
		analysis :>> study : Study {
			attribute tight :>> tol = 2;
			attribute tol : Integer = 5;
		}
		calc :>> kept : Compute { attribute :>> tol = 2; }

		attribute checkTol : Integer = check.tol;
		attribute checkTight : Integer = check.tight;
		attribute checkGear : Integer = check.gear.id;
		attribute checkCog : Integer = check.cog.id;
		attribute computeTol : Integer = compute.tol;
		attribute computeTight : Integer = compute.tight;
		attribute studyTol : Integer = study.tol;
		attribute studyTight : Integer = study.tight;
		attribute keptTol : Integer = kept.tol;
	}
	part def Plain :> Base {
		attribute checkTol : Integer = check.tol;
		attribute computeTol : Integer = compute.tol;
	}

	part changed : Changed;
	part plain : Plain;
}
