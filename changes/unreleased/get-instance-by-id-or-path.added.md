- **An object an `Instantiate` graph leaves out can be fetched by id or by path.** The service
  serializes at most 1000 objects of a graph, so a feature value of a larger one names an
  `instance_id` the response does not hold (an `InstanceRef` in the Python client). The new
  `GetInstance` RPC (capability `instance_fetch`) answers that object and the graph below it
  from what the service already holds, named by its id or by a path such as
  `graphRoot.leaves[1000]`, without instantiating anything; a fetched graph that is cut in its turn carries the same
  `graph-*` warnings as `Instantiate`. It is `Model.get_instance()` in the
  Python client, `Client.GetInstance` in the Go package and the `get_instance` MCP tool;
  `Model.instance_paths()` now takes an `InstanceRef` or an `Instance` as well as an id or a path.
  Both raise `SymbolNotFoundError` for an id or name no object has (`instance_paths()` raised
  `ModelNotFoundError`), and refuse an `Instance` the model's population does not hold.
