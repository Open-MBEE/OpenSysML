package PayloadSpecialization {
	item def Fuel;

	part def Vehicle {
		action a { out o : Fuel; }
		action b { in i : Fuel; }

		flow redefined of :>> payload : Fuel from a.o to b.i;
		flow subsetted of :> payload : Fuel from a.o to b.i;
		flow referenced of ::> payload from a.o to b.i;
		flow named of p redefines payload : Fuel from a.o to b.i;
		flow typedFirst of q : Fuel :>> payload from a.o to b.i;
		flow shortNamed of <pl> r :>> payload : Fuel from a.o to b.i;
		flow multiplicityFirst of [1] :>> payload from a.o to b.i;
		flow multiplicityBetween of :>> payload [1] : Fuel from a.o to b.i;
		flow defaulted of :>> payload default new Fuel() from a.o to b.i;
	}
}
