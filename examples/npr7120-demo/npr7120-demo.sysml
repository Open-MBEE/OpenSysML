/*
 * Dust Lidar Pathfinder: the fictional science project of the npr7123-demo, managed under
 * NPR 7120.5F with the NPR7120 library. It is a Category 3 project of an uncoupled program, in
 * Phase B: KDP A and KDP B are behind it, KDP C is planned, and its compliance matrix generates
 * Table C-1 from the model for the Project Plan.
 */
package 'Dust Lidar Pathfinder Management' {
	private import NPR7120::*;
	private import NPR7120::PMRequirements::*;
	private import NPR7123::*;
	private import ScalarValues::*;
	private import DocumentQueries::*;

	package 'Program and Project' {
		doc /* Section 2.1: the program, the project's category and who decides at its KDPs. */

		#decisionAuthority part scienceMDAA {
			doc /* A Category 3 project: the Decision Authority is the MDAA (section 2.3). */
			:>> kind = DecisionAuthorityKind::missionDirectorateAssociateAdministrator;
			:>> holder = "Associate Administrator, Science Mission Directorate";
		}

		#managementCouncil part directoratePMC {
			:>> kind = ManagementCouncilKind::missionDirectoratePMC;
		}

		#standingReviewBoard part pathfinderSRB {
			:>> chair = "Standing Review Board chair";
		}

		#spaceFlightProject part dustLidarPathfinder {
			doc /* LCC under $365M at medium priority, no radioactive material, robotic (Table 2-1). */
			:>> category = ProjectCategory::category3;
			:>> phase = ProjectPhase::phaseB;
			part :>> decisionAuthority = scienceMDAA;
			part :>> governingPMC = directoratePMC;
		}

		#spaceFlightProgram part lunarSurfacePayloads {
			doc /* An uncoupled program of independently selected payload projects. */
			:>> kind = ProgramKind::uncoupled;
			:>> lifeCycle = LifeCycleKind::uncoupledOrLooselyCoupledProgram;
			ref part :>> projects = dustLidarPathfinder;
		}
	}

	package 'Authority Documents' {
		doc /* Section 2.2.3: the documents that govern Formulation, and the plan in preparation. */

		#authorityDocument part pathfinderFAD : FormulationAuthorizationDocument {
			:>> title = "Dust Lidar Pathfinder Formulation Authorization Document";
			:>> maturity = WorkProductMaturity::baseline;
		}

		#authorityDocument part pathfinderFormulationAgreement : FormulationAgreement {
			:>> title = "Dust Lidar Pathfinder Formulation Agreement";
			:>> maturity = WorkProductMaturity::baseline;
		}

		#authorityDocument part pathfinderProjectPlan : ProjectPlan {
			:>> title = "Dust Lidar Pathfinder Project Plan";
			:>> maturity = WorkProductMaturity::preliminary;
		}

		#authorityDocument part kdpBMemorandum : DecisionMemorandum {
			:>> title = "Dust Lidar Pathfinder KDP B Decision Memorandum";
			:>> managementAgreement = "Phase B within the cost and schedule range approved at KDP B.";
		}
	}

	package 'Life Cycle' {
		doc /* Figure 2-5: the reviews held so far with the KDPs they informed, and KDP C ahead. */
		private import 'Program and Project'::*;
		private import 'Authority Documents'::*;
		private import NPR7123::ReviewCriteria::*;
		private import NPR7120::KeyDecisionPoints::ProjectAndSingleProjectProgram::*;
		private import NPR7120::LifeCycleReviews::ProjectAndSingleProjectProgram::*;

		#spaceFlightKeyDecisionPoint occurrence kdpA : KDPA {
			:>> lifeCycle = LifeCycleKind::project;
			ref part :>> decisionAuthority = scienceMDAA;
		}

		#spaceFlightKeyDecisionPoint occurrence kdpB : KDPB {
			:>> lifeCycle = LifeCycleKind::project;
			ref part :>> decisionAuthority = scienceMDAA;
			ref part :>> governingPMC = directoratePMC;
			ref part :>> decisionMemorandum = kdpBMemorandum;
		}

		#spaceFlightKeyDecisionPoint occurrence kdpC : KDPC {
			doc /* Planned: the Approval for Implementation, which sets the ABC. */
			:>> lifeCycle = LifeCycleKind::project;
			ref part :>> decisionAuthority = scienceMDAA;
		}

		#spaceFlightLifeCycleReview action mcr : ProjectMCR {
			:>> lifeCycle = LifeCycleKind::project;
			:>> LifeCycleReview::status = StatusKind::done;
			ref occurrence :>> keyDecisionPoint = kdpA;
			requirement entrance1 : MCR::Entrance1 :> entranceCriteria;
			requirement success1 : MCR::Success1 :> successCriteria;
			#stakeholderIdentificationAndExpectationsDefinition item expectationsAtMCR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#conceptDefinition item conceptAtMCR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#measureOfEffectivenessDefinition item moesAtMCR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::approve;
			}
		}

		#spaceFlightLifeCycleReview action srr : ProjectSRR {
			:>> lifeCycle = LifeCycleKind::project;
			:>> LifeCycleReview::status = StatusKind::done;
			ref occurrence :>> keyDecisionPoint = kdpB;
			ref part :>> standingReviewBoard = pathfinderSRB;
			requirement entrance1 : SRR::Entrance1 :> entranceCriteria;
			requirement success1 : SRR::Success1 :> successCriteria;
			#semp part sempAtSRR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#requirementSet item requirementsAtSRR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#humanSystemsIntegrationApproach item hsiAtSRR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
		}

		#spaceFlightLifeCycleReview action mdr : ProjectMDROrSDR {
			doc /* A robotic mission holds the Mission Definition Review; with the SRR it informs KDP B. */
			:>> kind = ReviewKind::MDR;
			:>> lifeCycle = LifeCycleKind::project;
			:>> LifeCycleReview::status = StatusKind::done;
			ref occurrence :>> keyDecisionPoint = kdpB;
			ref part :>> standingReviewBoard = pathfinderSRB;
			requirement entrance1 : MDR_SDR::Entrance1 :> entranceCriteria;
			requirement success1 : MDR_SDR::Success1 :> successCriteria;
			#technicalPerformanceMeasureDefinition item tpmsAtMDR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::approve;
			}
			#architectureDefinition item architectureAtMDR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#allocationOfRequirementsToNextLowerLevel item allocationAtMDR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
			#requiredLeadingIndicatorTrends item trendsAtMDR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::initial;
			}
			#semp part sempAtMDR :> reviewedProducts {
				:>> maturity = WorkProductMaturity::baseline;
			}
		}
	}

	package 'Compliance Entries' {
		doc /* The project's approach to the requirements of Table C-1 it has dispositioned so far:
		 * the life-cycle and oversight requirements of chapter 2 and the Table I-4 technical
		 * products. A full matrix carries one entry per row applicable to the project manager. */

		part complianceEntries {
			requirement followLifeCycle : Req2_2_1 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement workBreakdown : Req2_2_2 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement lifeCycleReviews : Req2_2_4 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement independentReviews : Req2_2_5 {
				@PMCompliance {
					comply = ComplyKind::tailored;
					justification = "SIR and ORR are combined into one review with the SRB; the hosted payload has no separate integration campaign. Risk: low, the host mission's SIR covers payload integration.";
					approval = "NASA Associate Administrator";
				}
			}
			requirement earnedValue : Req2_2_8 {
				@PMCompliance {
					comply = ComplyKind::notApplicable;
					justification = "The project's life-cycle cost is below the $250M threshold for EVM.";
				}
			}
			requirement complianceMatrix : Req2_2_10 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement protectionPlan : Req2_2_11 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement decisionAuthority : Req2_3_1 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement governingPMC : Req2_3_2 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement decisionMemorandum : Req2_4_1 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement basisOfEstimate : Req2_4_2 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement conceptDocumentation : TableI4::Technical1 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
			requirement projectRequirements : TableI4::Technical3 {
				@PMCompliance { comply = ComplyKind::fullyCompliant; }
			}
		}
	}

	package 'Compliance Matrix' {
		private import 'Compliance Entries'::complianceEntries;

		part def 'Pathfinder PM Compliance Matrix' :> PMComplianceMatrix {
			:>> title = "Dust Lidar Pathfinder NPR 7120.5 Compliance Matrix";

			part scope : Paragraph {
				:>> text = "Table C-1 of NPR 7120.5F for the Dust Lidar Pathfinder, generated from the compliance entries of the project model and attached to the Project Plan.";
			}

			part entries : Section {
				:>> title = "Compliance matrix";
				part matrix : Table {
					:>> caption = "Compliance with the NPR 7120.5 requirements";
					calc rows : PMComplianceRegister { in :>> root = complianceEntries; }
				}
			}
		}

		part complianceMatrix : 'Pathfinder PM Compliance Matrix';
	}
}
