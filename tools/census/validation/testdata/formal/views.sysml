package V {
    metadata def Safety;
    part def Stakeholder;
    package Model {
        part def Brake { @Safety; }
        part def Seat;
    }
    concern def Clarity { stakeholder who : Stakeholder; }
    concern clear : Clarity { stakeholder reader : Stakeholder; }
    viewpoint def VPD { frame concern c1 : Clarity; }
    viewpoint vpu : VPD { frame clear; }
    rendering def RD;
    rendering shared : RD;
    view def VD {
        viewpoint sat : VPD;
        filter @Safety;
        view sub;
        render shared;
    }
    view vw : VD {
        expose Model::*;
        viewpoint also : VPD;
        filter @Safety;
        render rendering own : RD;
    }
}
