// How OpenSysML is designed to work with Flexo MMS: the model is text that OpenSysML
// reads, runs and checks; its RDF graph is what a Flexo branch stores and versions.
// The landing page draws this model with `sysml -render #interconnection:FlexoIntegration::system`.
package FlexoIntegration {
    // A Flexo project branch, flexo://{project}/{branch}: where a model's whole RDF graph is read from or written to.
    port def BranchPort;
    // The model as notation: the .sysml and .kerml files a modeler edits.
    port def NotationPort;
    // The model as an RDF graph: Turtle, each element under its id.
    port def GraphPort;

    interface def BranchSync {
        doc /* Pull reads the branch's head commit as its RDF graph; push replaces the
               branch's model graph, conditional on the branch's etag. */
        end client : BranchPort;
        end branch : ~BranchPort;
    }

    part system {
        part opensysml {
            port files : NotationPort;
            port branch : BranchPort;

            part frontend {
                doc /* parse, resolve and validate the notation */
                port source : NotationPort;
            }
            part engine {
                doc /* instantiate, evaluate, run and check the model */
            }
            part converter {
                doc /* sysml -convert: notation to RDF and back */
                port graph : GraphPort;
            }
            part syncState {
                doc /* <model>.sync.json: the head commit last read or pushed */
            }

            connection read connect files to frontend.source;
            connection run connect frontend to engine;
            connection convert connect frontend to converter;
            connection pushOrPull connect converter.graph to branch;
            connection remember connect converter to syncState;
        }

        part flexoMMS {
            port branches : ~BranchPort;

            part sysmlv2Api {
                doc /* SysML v2 API service: projects, branches, commits */
            }
            part auth {
                doc /* bearer tokens (JSON Web Tokens) */
            }
            part layer1 {
                doc /* Layer 1 service: orgs, repos, branches, commits */
            }
            part quadstore {
                doc /* SPARQL 1.1 quadstore: every commit's graph */
            }

            connection serve connect branches to sysmlv2Api;
            connection authorize connect sysmlv2Api to auth;
            connection commit connect sysmlv2Api to layer1;
            connection store connect layer1 to quadstore;
        }

        interface sync : BranchSync connect
            client ::> opensysml.branch to branch ::> flexoMMS.branches;
    }
}
