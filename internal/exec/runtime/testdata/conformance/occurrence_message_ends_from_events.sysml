// A request and its reply whose messages state no ends: each lifeline holds the
// events that are the messages' source and target events, and its successions
// order them — the reply is declared first and realized second.
package Sequences {
	item def Request;
	item def Reply;

	occurrence def RequestReply {
		message reply of Reply;
		message request of Request;

		part client {
			event request.sourceEvent;
			then event occurrence answered references reply.targetEvent;
		}
		part server {
			event occurrence asked references request.targetEvent;
			then event reply.sourceEvent;
		}
	}
}
