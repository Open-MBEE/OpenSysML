// The combined js host: globalThis.sysmlWasm.call(method, paramsJSON) returns
// the JSON-RPC envelope synchronously.
import fs from 'node:fs';
import { pathToFileURL } from 'node:url';

const [wasmExec, binary, optionsModel, optionsBatch] = process.argv.slice(2);
await import(pathToFileURL(wasmExec).href);
const go = new Go();
const { instance } = await WebAssembly.instantiate(fs.readFileSync(binary), go.importObject);
go.run(instance);
await new Promise(r => setImmediate(r));

const content = 'package Demo { part def Item; }';
const call = (method, params) => globalThis.sysmlWasm.call(method, JSON.stringify(params));
const parseFile = globalThis.sysmlWasm.call('ParseFile', JSON.stringify({ content }));
const hash = JSON.parse(parseFile).result?.modelHash;
console.log('version', globalThis.sysmlWasm.version);
console.log('ParseFile', parseFile);
console.log('Evaluate', call('Evaluate', { modelHash: hash, expression: '1 + 1' }));
console.log('GetSymbol', call('GetSymbol', { modelHash: hash, symbolId: 'Demo::Item' }));
const unnamed = JSON.parse(call('ParseFile', { content: 'package Demo { part def Item; part : Item; }' })).result?.modelHash;
console.log('GetSymbolPositional', call('GetSymbol', { modelHash: unnamed, symbolId: 'Demo' }));
console.log('GetDiagnostics', call('GetDiagnostics', { modelHash: hash }));
console.log('RenderView', call('RenderView', { modelHash: hash, view: '#interconnection:Demo::Item' }));
console.log('malformed', globalThis.sysmlWasm.call('ParseFile', '{'));
console.log('afterMalformed', call('GetDiagnostics', { modelHash: hash }));
if (optionsBatch) {
  const { result } = JSON.parse(call('ParseFile', { content: optionsModel }));
  for (const { Name, Method, Fields } of JSON.parse(optionsBatch)) {
    const params = `{"modelHash":${JSON.stringify(result.modelHash)}${Fields ? `,${Fields}` : ''}}`;
    console.log(Name, globalThis.sysmlWasm.call(Method, params));
  }
}
process.exit(0);
