package StateTransitionIdentification {
	attribute def Signalling;
	state def S {
		state a;
		state b;
		transition <t1> named first a then b;
		transition <t2> first b then a;
		transition 'quoted' first a then b;
		transition plain first b then a;
		transition behavior first a then b;
		transition first a then b;
		transition signal : Signalling;
	}
}
