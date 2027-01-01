package test {
	private import ScalarValues::*;

	item def M;
	action def T;

	state def Clutch {
		attribute key : Boolean;
		state off;
		state engaged;

		// 8.2.2.17.4 PayloadParameter: `Identification TriggerValuePart`.
		transition engage first off accept Engage when key then engaged;
		transition first engaged accept <r> Release when not key then off;
		transition first engaged accept <s> when not key then off;

		// 8.2.2.18.3 TransitionUsage: `UsageDeclaration 'first'`.
		transition t1 : T first off then engaged;
		transition <t> t2 : T [1] :> t1 first engaged if key then off;
		transition t3 ordered first off then engaged;
		transition t4 nonunique first off then engaged;
        transition <t5> ordered first off then engaged;
	}

	action def Receive {
		// 8.2.2.16 PayloadFeatureSpecializationPart: the multiplicity part.
		accept msg : M[1];
		accept batch : M[0..*] ordered;
		accept sorted : M ordered;
		accept repeated : M nonunique;
        accept keyed : M ordered subsets msg;
        accept spelled subsets msg [1] redefines keyed;
	}

	action def Stop {
		// 8.2.2.17.6 TerminateNode ends in an ActionBody.
		action process;
		terminate { action cleanup; }
		terminate process { }
	}
}
