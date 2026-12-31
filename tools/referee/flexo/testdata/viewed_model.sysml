// Two owner projects and one that holds only views of them. The project ids are
// placeholders: each run applies the model to three projects of its own.
package Requirements {
    private import IdentityMetadata::*;
    @ProjectRef { projectId = "requirements"; branch = "main"; }
    @ElementId { id = "requirements-root"; }

    metadata def systemRequirement { @ElementId { id = "system-requirement"; } }

    #systemRequirement requirement def Range {
        @ElementId { id = "range"; }
        doc /* The vehicle travels 400 km on one charge. */
    }
    #systemRequirement requirement def Mass {
        @ElementId { id = "mass"; }
        doc /* The vehicle weighs at most 2000 kg. */
    }
}

package Vehicles {
    private import IdentityMetadata::*;
    @ProjectRef { projectId = "vehicles"; branch = "main"; }
    @ElementId { id = "vehicles-root"; }

    part def Vehicle {
        @ElementId { id = "vehicle"; }
        variation part engine {
            @ElementId { id = "engine"; }
            variant part electric { @ElementId { id = "engine-electric"; } }
            variant part gas { @ElementId { id = "engine-gas"; } }
        }
    }
    part cityCar : Vehicle {
        @ElementId { id = "city-car"; }
        part redefines engine = engine::electric { @ElementId { id = "city-car-engine"; } }
    }
}

package Overview {
    private import IdentityMetadata::*;
    @ProjectRef { projectId = "overview"; branch = "main"; }
    @ElementId { id = "overview-root"; }

    view systemRequirements {
        @ElementId { id = "system-requirements"; }
        expose Requirements::**;
        filter @Requirements::systemRequirement;
    }
    view vehicles {
        @ElementId { id = "vehicles-view"; }
        expose Vehicles::**;
    }
}
