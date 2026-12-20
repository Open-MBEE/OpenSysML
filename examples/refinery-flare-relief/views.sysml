package FlareViews {
    private import StandardViewDefinitions::*;
    view def Structure :> InterconnectionView;
    view def Definitions :> GeneralView {
        filter @SysML::PartDefinition or @SysML::PartUsage;
    }
    view def Requirements :> GeneralView {
        filter @SysML::RequirementUsage;
    }
    view def Actions :> ActionFlowView;
    view def UseCases :> GeneralView;
    view def Sequence :> SequenceView;
    view def States :> StateTransitionView;
    view context : Structure { expose FlareSystem::Refinery; }
    view flareSystem : Structure { expose FlareSystem::FlareAndReliefSystem; }
    view reliefSource : Structure { expose FlareComponents::ReliefSource; }
    view definitions : Definitions { expose FlareComponents::**; }
    view requirements : Requirements { expose FlareRequirements::**; }
    view reliefEvent : Actions { expose FlareBehavior::HandleReliefEvent; }
    view pilotRelight : Actions { expose FlareBehavior::RelightPilot; }
    view operatingModes : States { expose FlareBehavior::FlareOperatingMode; }
    view useCases : UseCases {
        expose FlareUseCases::operateFlare;
        render OpenSysMLRenderings::asCaseDiagram;
    }
    view powerFailureSequence : Sequence { expose FlareSequence::PowerFailureRelief; }
    view pilotFlameOutSequence : Sequence { expose FlareSequence::PilotFlameOut; }
}
