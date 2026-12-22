- **The .NET client runs the engine in process.** The new `OpenMBEE.OpenSysML.Wasm` package's
  `WasmEngine.OpenAsync` runs a wasip1 `sysml-wasm` build (`make build-wasm-wasip1`, or the module
  `OPENSYSML_WASM_WASIP1` names) under Wasmtime and returns the client's own `Connection`, with
  `Protocol.Wasm`: parsing, evaluation, execution and rendering need no `sysml-grpc`, and a method
  only the service serves fails naming it. It runs on Linux and macOS; Windows reports
  `UnsupportedPlatformException`.
