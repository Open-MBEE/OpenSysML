// How OpenSysML works with Flexo MMS and any SysML v2 API server: it reads, runs and checks the text;
// a Flexo branch versions its RDF graph, a standard API server its elements. The page draws `system`.
package FlexoIntegration {
    // A Flexo project branch, flexo://{project}/{branch}: where a model's whole RDF graph is read from or written to.
    port def BranchPort;
    // The model as notation: the .sysml and .kerml files a modeler edits.
    port def NotationPort;
    // The model as an RDF graph: Turtle, each element under its id.
    port def GraphPort;
    // A SysML v2 API endpoint: the standard projects, branches, commits and elements resources.
    port def ApiPort;

    interface def BranchSync {
        doc /* Pull reads the branch's head commit as its RDF graph; push replaces the
               branch's model graph, conditional on the branch's etag. */
        end client : BranchPort;
        end branch : ~BranchPort;
    }

    interface def ApiSession {
        doc /* Load reads the elements at a branch's head into the session; publish writes
               elements back as a new project or as a commit on the branch. */
        end client : ApiPort;
        end server : ~ApiPort;
    }

    part system {
        part opensysml {
            port files : NotationPort;
            port branch : BranchPort;
            port api : ApiPort;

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
            part session {
                doc /* REPL and Jupyter kernel: %repo, %projects, %load, %publish */
                port elements : ApiPort;
            }

            connection read connect files to frontend.source;
            connection run connect frontend to engine;
            connection convert connect frontend to converter;
            connection pushOrPull connect converter.graph to branch;
            connection remember connect converter to syncState;
            connection submit connect session to frontend;
            connection loadOrPublish connect session.elements to api;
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

        part sysmlv2ApiServer {
            doc /* any server speaking the standard SysML v2 API, such as the OMG pilot's
                   SysML-v2-API-Services; Flexo's SysML v2 API service is one too */
            port api : ~ApiPort;
        }

        interface sync : BranchSync connect
            client ::> opensysml.branch to branch ::> flexoMMS.branches;
        interface repository : ApiSession connect
            client ::> opensysml.api to server ::> sysmlv2ApiServer.api;
    }
}
