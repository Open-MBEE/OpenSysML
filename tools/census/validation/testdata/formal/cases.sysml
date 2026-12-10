package C {
    private import ScalarValues::*;
    part def Vehicle { attribute mass : Real; part engine; }
    part vehicle : Vehicle;
    requirement def MassLimit { subject v : Vehicle; require constraint { v.mass < 2000.0 } }
    requirement massLimit : MassLimit;
    part design : Vehicle {
        satisfy massLimit by vehicle;
        satisfy requirement local : MassLimit by engine;
        satisfy requirement chained : MassLimit by vehicle.engine;
    }
    satisfy massLimit;
    concern def Safety { subject v : Vehicle; stakeholder driver : Vehicle; }
    concern safety : Safety { subject v; stakeholder owner : Vehicle; }
    viewpoint def SafetyViewpoint { frame safety; }
    viewpoint safetyViewpoint : SafetyViewpoint { frame concern own : Safety { subject v; stakeholder operator : Vehicle; } }
    viewpoint inheritedViewpoint : SafetyViewpoint;
    analysis def MassAnalysis { subject v : Vehicle; return r : Real; v.mass * 2.0 }
    analysis massAnalysis : MassAnalysis { subject v = vehicle; }
    analysis inheritedAnalysis : MassAnalysis;
    analysis def NoResult { subject v : Vehicle; }
    verification def MassTest { subject v : Vehicle; objective { verify massLimit; verify requirement declared : MassLimit; } }
    verification massTest : MassTest { objective { verify requirement own : MassLimit; } }
    verification inheritedTest : MassTest;
    verification def NoObjective { subject v : Vehicle; }
    use case def Base;
    use case base : Base;
    use case def Drive { include base; include use case inner : Base; }
    use case drive : Base { include base; include use case inner2 : Base; use case plain : Base; }
    use case inheritedDrive : Drive;
}
