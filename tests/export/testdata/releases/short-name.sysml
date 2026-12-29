package Reviews {
	private import NPR7123::*;
	private import NPR7120::LifeCycleReviews::ProjectAndSingleProjectProgram::*;
	occurrence kdpA;
	action mcr : ProjectMCR {
		ref occurrence :>> keyDecisionPoint = kdpA;
	}
}
