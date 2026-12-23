- **The .NET client runs the engine in process.** The new `OpenMBEE.OpenSysML.Wasm` package's
  `WasmEngine.OpenAsync` runs a wasip1 `sysml-wasm` build (`make build-wasm-wasip1`, or the module
  `OPENSYSML_WASM_WASIP1` names, capped at 256 MiB with a 4-entry LRU compiled-module cache) under
  Wasmtime and returns the client's own `Connection`, with `Protocol.Wasm`: parsing, evaluation,
  execution and rendering need no `sysml-grpc`, and a method only the service serves fails naming
  it. Up to 64 calls may queue behind the running call (`ResourceExhausted` beyond that; cancelled
  queued calls drop immediately); cancelling, timing out, or disposing during a running call stops
  the guest via Wasmtime epoch interruption and ends the connection (`Unavailable` on later calls and
  loaded model handles). It runs on Linux and macOS; Windows reports `UnsupportedPlatformException`.
