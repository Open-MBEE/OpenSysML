// An accept node states a full usage declaration before `accept` (SysML.xtext
// AcceptNodeDeclaration: `ActionNodeUsageDeclaration? 'accept'`): a typing, a
// multiplicity and specializations, with or without a name.
package AcceptNodeUsageDeclaration {
	attribute def Sig;
	metadata def M;
	port def Pt;
	action def T;
	action def Base {
		action base;
		action base2;
	}
	action def A :> Base {
		port pt : Pt;
		action n1 : T accept sig : Sig;
		action n2[1] accept sig : Sig;
		action n3 : T[1] accept sig : Sig;
		action n4[0..*] ordered accept sig : Sig;
		action n5 :> base accept sig : Sig;
		action n6 subsets base accept sig : Sig;
		action n7 :>> base2 accept sig : Sig;
		action : T accept sig : Sig;
		action n9 : T :> base accept sig : Sig via pt;
		action n10 : T accept sig : Sig { action inner; }
		#M action n11 : T accept sig : Sig;
		private action n12 : T accept sig : Sig;
		action n13 : T[1] :> base accept Sig;
		action n15 defined by T accept sig : Sig;
		action n16 [2] : T accept sig : Sig;
		then action n17 : T accept sig : Sig;
		action n19 references base accept sig : Sig;
		action <s20> accept sig : Sig;
		action <s21> : T accept sig : Sig;
		action <s22> [2] ordered accept sig : Sig;
	}
	state def S {
		state s1 {
			entry action e1 : T accept sig : Sig;
		}
	}
}
