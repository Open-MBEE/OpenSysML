package test {
	metadata def Safety {
		attribute level;
	}
	metadata def CrashSafety :> Safety;
	metadata def Comfort;

	#Safety part belt;
	part seatBelt { @Safety{level = 3;} }
	part airBag { metadata crash : CrashSafety { level = 5; } }
	part radio;
	metadata comfort : Comfort about radio;
	part keyless;

	// `@` holds for metadata the subject owns, in each form the notation allows, and for an
	// annotation whose type specializes Safety; metadata stated `about` it is owned elsewhere.
	constraint annotationForms {
		belt @ Safety and seatBelt @ Safety and airBag @ Safety
			and not (radio @ Comfort) and not (keyless @ Safety) and not (radio @ Safety)
	}
}
