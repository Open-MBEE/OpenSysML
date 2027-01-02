package V {
	private import ScalarValues::*;
	part def Vehicle {
		attribute mass : Real = 1.0;
		part engine;
	}
	part car : Vehicle;
}
