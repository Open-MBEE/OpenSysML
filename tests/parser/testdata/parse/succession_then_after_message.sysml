package ThenAfterMessage {
	port def Plug;
	item def Signal;

	// A message connects no ends, so it is an occurrence a positional `then`
	// sequences from (SysML v2 7.17.4), not a connector read past.
	part def FirstInBody {
		port p : Plug;
		port q : Plug;
		occurrence def Exchange {
			message m1 of Signal from p to q;
			then message m2 of Signal from q to p;
		}
	}

	part def AfterAnotherMember {
		port p : Plug;
		port q : Plug;
		message m1 of Signal from p to q;
		then message m2 of Signal from q to p;
	}

	occurrence def ThenAnOccurrence {
		message m1 of Signal;
		then occurrence b;
	}

	use case def Chain {
		message m1 of Signal;
		then message m2 of Signal;
		then message m3 of Signal;
	}

	occurrence def Unnamed {
		message of Signal;
		then message of Signal;
	}

	// A flow stating no ends connects none either.
	occurrence def AfterFlowWithNoEnds {
		occurrence a;
		flow f of Signal;
		then occurrence b;
	}

	// A flow stating its ends is a connector, read past like the others.
	part def AfterFlowWithEnds {
		port p : Plug;
		port q : Plug;
		occurrence a;
		flow f of Signal from p to q;
		then occurrence b;
	}

	// So is one declaring its ends in its body.
	part def AfterFlowWithEndsInItsBody {
		port p : Plug;
		port q : Plug;
		occurrence a;
		flow f of Signal {
			end ::> p;
			end ::> q;
		}
		then occurrence b;
	}
}
