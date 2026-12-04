package Probe {
	part def P2;
	port def Pt;
	part def P1 { port pt : Pt; }
	connection def Cn1 { end e1 : P2; end e2 : P2; }
	connection def Cn3 :> Cn1;
	connection def Cn4 :> Cn1 { end f1 : P2 :>> e1; end f2 : P2 :>> e2; }
	interface def If1 { end p1 : Pt; end p2 : Pt; }
	part p1 : P1;
	part p2 : P2;
	part p3 : P2;
	connection cn0 connect p2 to p3;
	connection cn1 : Cn1 connect p2 to p3;
	connection cn8 :> Connections::binaryConnections connect p2 to p3;
	connection cn9 : Connections::BinaryConnection connect p2 to p3;
	connection cnA : Cn1 :> Connections::connections connect p2 to p3;
	connection cnB : Cn3 connect p2 to p3;
	connection cnC : Cn4 connect p2 to p3;
	connection cnD :> cn1 connect p2 to p3;
	connection cnE : Cn1 :> Connections::binaryConnections connect p2 to p3;
	interface if0 connect p1.pt to p1.pt;
	interface if1 : If1 connect p1.pt to p1.pt;
	allocation al0 allocate p2 to p3;
	ref b01 = cn0.source;
	ref b02 = cn1.source;
	ref b03 = cn8.source;
	ref b04 = cn9.source;
	ref b05 = cnA.source;
	ref b06 = cnB.source;
	ref b07 = cnC.source;
	ref b08 = cnD.source;
	ref b09 = cnE.source;
	ref b10 = if0.source;
	ref b11 = if1.source;
	ref b12 = al0.source;
	ref b13 = cnB.e1;
	ref b14 = cnC.e1;
	ref b15 = cnC.f1;
	ref b16 = cnD.e1;
	ref b17 = if1.p1;
	ref b18 = cn1.target;
	ref b19 = cn0.target;
}
