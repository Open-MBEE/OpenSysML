package SatisfyMultiplicity {
	requirement def VehicleSpecification;
	requirement vehicleSpecification : VehicleSpecification;
	part vehicle;

	part context {
		assert satisfy requirement conformance : VehicleSpecification [0..*] by vehicle;
		satisfy requirement early [2] ordered : VehicleSpecification;
		satisfy requirement [1];
		satisfy vehicleSpecification [0..1] by vehicle;
		satisfy vehicleSpecification :> vehicleSpecification [2] nonunique;
	}

	verification def Check {
		objective {
			verify requirement measured : VehicleSpecification [0..*];
		}
	}
}
