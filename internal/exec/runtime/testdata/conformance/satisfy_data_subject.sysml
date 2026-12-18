// A `by` operand denoting data values binds the requirement's subject to those
// values (SysML v2 §8.3.21.10, the satisfying feature is any Feature): a chained
// attribute, a plain attribute, a data-typed `ref`, an enumeration value and a multi-valued attribute.
package test {
    private import ScalarValues::*;
    enum def Readiness { ready; held; }
    requirement def MassLimit {
        subject mass : Real;
        attribute limit : Real;
        require constraint { mass <= limit }
    }
    requirement light : MassLimit { :>> limit = 12.0; }
    requirement tight : MassLimit { :>> limit = 10.0; }
    requirement isReady { subject readiness : Readiness; require constraint { readiness == Readiness::ready } }
    requirement allSmall { subject loads : Real[*]; require constraint { SequenceFunctions::size(loads) == 2 } }
    requirement stated { doc /* States no subject and no condition. */ }

    part site {
        part lidar {
            attribute massKg : Real = 11.4;
            attribute doubled : Real = massKg * 2;
            attribute readiness : Readiness = Readiness::ready;
            attribute loads : Real[2] = (1.0, 2.0);
        }
    }
    attribute budgetKg : Real = 9.5;
    ref reserveKg : Real = 9.0;

    satisfy light by site.lidar.massKg;
    satisfy tight by site.lidar.massKg;
    not satisfy tight by site.lidar.massKg;
    satisfy light by site.lidar.doubled;
    satisfy isReady by site.lidar.readiness;
    satisfy allSmall by site.lidar.loads;
    satisfy stated by site.lidar.massKg;
    satisfy tight by budgetKg;
    satisfy tight by reserveKg;
}
