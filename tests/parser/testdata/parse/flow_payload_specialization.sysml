package PayloadSpecialization {
	item def Fuel;
	item def Cargo;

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
		flow typedTwice of s : Fuel, Cargo :>> payload from a.o to b.i;
		flow definedBy of t defined by Fuel :>> payload from a.o to b.i;
		flow orderedShort of <os> ordered : Fuel from a.o to b.i;
		flow valueOnly of u = new Fuel() from a.o to b.i;
	}
}
