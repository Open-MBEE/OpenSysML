package UseCasePkg {
    package DataPkg {
    part def Definition {
    }
    part def Actor1 {
    }
    part def Actor2 {
    }
    part def Actor3 {
    }
    part def Actor4 {
    }
    requirement def Requirement1 {
    }
    requirement def Requirement2 {
    }
    requirement def Requirement3 {
        subject myMachine : Definition;
        actor actor1 : Actor1;

        attribute productMass :> ISQBase::mass;
        attribute target :> ISQBase::mass;
        require constraint {
            productMass <= target
        }
    }
    use case def UseCase1 {
        subject myMachine : Definition;
        actor actor1 : Actor1;
        actor actor4 : Actor4;

         verification def Req1 {
            objective {
                verify requirement : Requirement1;
            }
        }
    }
    use case def UseCase2 {
        subject myMachine : Definition;
        actor actor3 : Actor3;

        verification def Req2 {
            objective {
                verify requirement : Requirement2;
            }
        }
    }
    use case def UseCase3 {
        subject myMachine : Definition;
        actor actor4 : Actor4;

        verification def Req3 {
            objective {
                verify requirement : Requirement3;
            }
        }
    }
}
    private import StandardViewDefinitions::*;

    view def CaseView :> GeneralView {
    }
    view caseView : CaseView {

        expose DataPkg::**;

        filter not @SysML::Package;
        filter not @SysML::AttributeUsage;
        filter not @SysML::AttributeDefinition;
        filter not @SysML::PartDefinition;
        filter not @SysML::VerificationCaseDefinition;
        filter not @SysML::RequirementDefinition;

    }
}
