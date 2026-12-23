import {
  fromJson,
  isMessage,
  toJson,
  type DescMessage,
  type DescMethodUnary,
  type JsonValue,
} from "@bufbuild/protobuf";
import {
  Code,
  ConnectError,
  createContextValues,
  type StreamResponse,
  type Transport,
  type UnaryResponse,
} from "@connectrpc/connect";
import { getAbortSignalReason, runUnaryCall } from "@connectrpc/connect/protocol";
import {
  DiagnosticsRequestSchema,
  ExecuteActionRequestSchema,
  ExecuteStateRequestSchema,
  ServerInfoResponseSchema,
} from "../generated/sysml_pb.js";
import { Connection } from "./connection.js";
import type { TransportOptions } from "./connection.js";
import { ClosedConnectionError, OpenSysMLError } from "./errors.js";
import { LocalRpcRefusal } from "./status.js";
import { encodingOf, interceptors, timeoutOf } from "./transport.js";

/** A host surface implemented by an inline Go runtime or a worker. */
export interface WasmHost {
  readonly version: string;
  call(method: string, params: string, signal?: AbortSignal): Promise<string>;
  close(): Promise<void>;
  /** The refusal a call made now would get, so that nothing is prepared for it. */
  refusal?(): ConnectError | undefined;
}

/** The Go runtime interface exposed by wasm_exec.js. */
export interface GoRuntime {
  readonly importObject: WebAssembly.Imports;
  run(instance: WebAssembly.Instance): Promise<unknown>;
}

/** A constructor exported globally by wasm_exec.js. */
export type GoConstructor = new () => GoRuntime;

const goConstructors = new Map<string, Promise<GoConstructor>>();
let goConstructorLoads = Promise.resolve();

export type WorkerWasmSource = string | ArrayBuffer | Uint8Array | WebAssembly.Module;

export type WasmWorkerRequest =
  | { type: "init"; wasm: WorkerWasmSource; wasmExec?: string }
  | { type: "call"; id: number; method: string; params: string }
  | { type: "cancel"; id: number }
  | { type: "close" };

export type WasmWorkerResponse =
  | { type: "ready"; version: string }
  | { type: "failed"; message: string }
  | { type: "answer"; id: number; envelope: string };

/** The platform-specific message and lifecycle surface of a WASM worker. */
export interface WasmWorkerEndpoint {
  post(message: WasmWorkerRequest, transfer: readonly Transferable[]): void;
  onMessage(listener: (message: WasmWorkerResponse) => void): void;
  onFailure(listener: (reason: Error) => void): void;
  terminate(): Promise<void> | void;
}

/** The message port surface shared by browser and Node workers. */
export interface WasmPortLike {
  postMessage(message: WasmWorkerResponse): void;
  addEventListener(
    type: "message",
    listener: (event: MessageEvent<WasmWorkerRequest>) => void,
  ): void;
  start?(): void;
}

/** Optional platform loaders for worker runtimes that need local file access. */
export interface WasmPortLoaders {
  loadWasm?(source: WorkerWasmSource): Promise<BufferSource | WebAssembly.Module>;
  loadGo?(wasmExec: string | undefined): Promise<GoConstructor>;
}

/** Connection settings shared by the Node and browser WASM clients. */
export interface WasmConnectionOptions extends TransportOptions {
  version?: string;
  requireCapabilities?: readonly string[];
}

interface GlobalWasmSurface {
  readonly version: string;
  call(method: string, params: string): string;
}

let inlineStartup = Promise.resolve();

/** How long one inline Go runtime may take to start before the start is given up. */
export const INLINE_START_TIMEOUT_MS = 60_000;

/** How many calls one worker holds unanswered before it refuses another. */
export const MAX_PENDING_WASM_CALLS = 1024;

/**
 * Adapts the Go host global to the asynchronous host interface.
 */
export function wasmHostFromGlobal(surface?: GlobalWasmSurface): WasmHost {
  const global = globalThis as typeof globalThis & { sysmlWasm?: GlobalWasmSurface };
  const hostSurface = surface ?? global.sysmlWasm;
  if (
    hostSurface === undefined ||
    typeof hostSurface.version !== "string" ||
    typeof hostSurface.call !== "function"
  ) {
    throw new OpenSysMLError("the Go runtime did not expose globalThis.sysmlWasm");
  }
  let closed = false;
  return {
    version: hostSurface.version,
    call(method, params) {
      if (closed) {
        return Promise.reject(new ClosedConnectionError());
      }
      try {
        return Promise.resolve(hostSurface.call(method, params));
      } catch (cause) {
        return Promise.resolve(errorEnvelope(cause));
      }
    },
    close() {
      closed = true;
      return Promise.resolve();
    },
  };
}

/**
 * Starts a Go WebAssembly module in this realm and captures its host global.
 */
export async function instantiateInline(
  module: BufferSource | WebAssembly.Module,
  Go: GoConstructor,
  timeoutMs: number = INLINE_START_TIMEOUT_MS,
): Promise<WasmHost> {
  // Starts take turns at the one host global; a start past its deadline gives up its turn.
  const deadline = { passed: false };
  const starting = inlineStartup.then(() =>
    withDeadline(instantiateInlineNow(module, Go, deadline), timeoutMs, deadline),
  );
  inlineStartup = starting.then(
    () => undefined,
    () => undefined,
  );
  return await starting;
}

function withDeadline<T>(
  work: Promise<T>,
  timeoutMs: number,
  deadline: { passed: boolean },
): Promise<T> {
  return new Promise<T>((resolve, reject) => {
    const timer = setTimeout(() => {
      deadline.passed = true;
      reject(new OpenSysMLError(`the Go runtime did not start within ${timeoutMs} ms`));
    }, timeoutMs);
    work.then(
      (value) => {
        clearTimeout(timer);
        resolve(value);
      },
      (error: unknown) => {
        clearTimeout(timer);
        reject(error instanceof Error ? error : new Error(String(error)));
      },
    );
  });
}

async function instantiateInlineNow(
  module: BufferSource | WebAssembly.Module,
  Go: GoConstructor,
  deadline: { readonly passed: boolean },
): Promise<WasmHost> {
  const runtime = globalThis as typeof globalThis & { sysmlWasm?: GlobalWasmSurface };
  delete runtime.sysmlWasm;

  const go = new Go();
  const instance =
    module instanceof WebAssembly.Module
      ? await WebAssembly.instantiate(module, go.importObject)
      : (await WebAssembly.instantiate(module, go.importObject)).instance;
  if (deadline.passed) {
    // A later start may own the host global by now, so this one must not run.
    throw new OpenSysMLError("the Go runtime start was given up at its deadline");
  }
  let startError: unknown;
  void go.run(instance).catch((error: unknown) => {
    startError = error;
  });
  await new Promise<void>((resolve) => setTimeout(resolve, 0));

  const surface = globalWasmSurface();
  delete runtime.sysmlWasm;
  if (surface === undefined) {
    throw new OpenSysMLError(
      "the Go runtime did not expose globalThis.sysmlWasm",
      startError === undefined ? undefined : { cause: startError },
    );
  }
  return wasmHostFromGlobal(surface);
}

/**
 * Creates a Connect transport for the JSON envelope served by sysml-wasm.
 */
export function createWasmTransport(host: WasmHost, options: TransportOptions): Transport {
  let supportsRunLintOptions = false;
  const callUnary = <I extends DescMessage, O extends DescMessage>(
    method: DescMethodUnary<I, O>,
    signal: AbortSignal | undefined,
    timeoutMs: number | undefined,
    header: HeadersInit | undefined,
    input: Parameters<Transport["unary"]>[4],
    contextValues: Parameters<Transport["unary"]>[5],
  ): Promise<UnaryResponse<I, O>> => {
    // Refused here, a call past the bound never joins the listeners of the caller's
    // signal. One already cancelled needs no place, and is left to report that.
    const refusal = signal?.aborted === true ? undefined : host.refusal?.();
    if (refusal !== undefined) {
      return Promise.reject(refusal);
    }
    return runUnaryCall({
      req: {
        stream: false,
        service: method.parent,
        method,
        requestMethod: "POST",
        url: `wasm://sysml-wasm/${method.parent.typeName}/${method.name}`,
        header: new Headers(header),
        contextValues: contextValues ?? createContextValues(),
        message: input as never,
      },
      ...(signal === undefined ? {} : { signal }),
      ...(timeoutMs === undefined ? {} : { timeoutMs }),
      interceptors: interceptors(options),
      next: async (request) => {
        if (request.signal.aborted) {
          throw abortError(request.signal);
        }
        if (!supportsRunLintOptions) {
          const option = runLintOption(request.message);
          if (option !== undefined) {
            const message =
              `${method.name}: sysml-wasm does not support ${option}; use a newer module or sysml-grpc`;
            throw new ConnectError(message, Code.Unimplemented, undefined, undefined,
              new LocalRpcRefusal(message));
          }
        }
        const params = JSON.stringify(toJson(method.input, request.message));
        const answer = host.call(method.name, params, request.signal);
        const envelope = await withAbort(answer, request.signal);
        const body = readEnvelope(envelope);
        const message = fromJson(method.output, body as JsonValue, {
          ignoreUnknownFields: true,
        });
        if (isMessage(message, ServerInfoResponseSchema)) {
          supportsRunLintOptions = message.capabilities.includes("run_lint_options");
        }
        return {
          stream: false,
          service: method.parent,
          method,
          header: new Headers(),
          message,
          trailer: new Headers(),
        };
      },
    });
  };

  return {
    unary: callUnary,
    stream<I extends DescMessage, O extends DescMessage>(): Promise<StreamResponse<I, O>> {
      return Promise.reject(
        new ConnectError("streaming methods are not supported by sysml-wasm", Code.Unimplemented),
      );
    },
  };
}

function runLintOption(request: unknown): string | undefined {
  if (isMessage(request, ExecuteActionRequestSchema) || isMessage(request, ExecuteStateRequestSchema)) {
    if (request.seed !== undefined) {
      return "seed";
    }
    if (request.draws !== "") {
      return "draws";
    }
    if (request.clockStep !== 0) {
      return "clockStep";
    }
  }
  if (isMessage(request, DiagnosticsRequestSchema)) {
    if (request.disableLint.length !== 0) {
      return "disableLint";
    }
    if (request.enableLint.length !== 0) {
      return "enableLint";
    }
  }
  return undefined;
}

/**
 * Opens a Connection over a WASM host, negotiating its version and capabilities.
 */
export async function connectWasmHost(
  host: WasmHost,
  options: WasmConnectionOptions = {},
): Promise<Connection> {
  let timeoutMs: number | undefined;
  try {
    if (options.encoding !== undefined && encodingOf(options) !== "json") {
      throw new OpenSysMLError("sysml-wasm supports JSON encoding only");
    }
    timeoutMs = timeoutOf(options);
  } catch (error) {
    await host.close().catch(() => undefined);
    throw error;
  }
  const required =
    options.version === undefined || options.version === "" || options.version === "latest"
      ? undefined
      : options.version;
  const origin = `sysml-wasm ${host.version}`;
  return Connection.open({
    transport: createWasmTransport(host, options),
    backend: {
      origin,
      release: () => host.close(),
      warn: (message) => {
        console.warn(message);
      },
    },
    encoding: "json",
    timeoutMs,
    ...(required === undefined ? {} : { requiredVersion: required }),
    ...(options.requireCapabilities === undefined
      ? {}
      : { requiredCapabilities: options.requireCapabilities }),
    stale: {
      address: origin,
      remedy: required === undefined
        ? "use a module reporting the expected version, or omit version"
        : `use a module reporting ${required}, or omit version`,
    },
  });
}

/** Adapts a platform worker endpoint to the shared WASM host protocol. */
export class WorkerWasmHost implements WasmHost {
  version = "";

  private readonly pending = new Map<number, PendingWorkerCall>();
  private readonly ready: Promise<void>;
  private resolveReady!: () => void;
  private rejectReady!: (error: unknown) => void;
  private nextId = 1;
  private active: number | undefined;
  // Calls not yet settled, those still waiting for the worker to start included.
  private held = 0;
  private failure: ConnectError | undefined;
  private closed: ConnectError | undefined;
  private termination: Promise<void> | undefined;

  constructor(private readonly endpoint: WasmWorkerEndpoint) {
    this.ready = new Promise<void>((resolve, reject) => {
      this.resolveReady = resolve;
      this.rejectReady = reject;
    });
    endpoint.onMessage((message) => {
      this.receive(message);
    });
    endpoint.onFailure((reason) => {
      this.fail(reason);
    });
  }

  async start(
    request: Extract<WasmWorkerRequest, { type: "init" }>,
    transfer: readonly Transferable[],
  ): Promise<this> {
    this.endpoint.post(request, transfer);
    await this.ready;
    return this;
  }

  async call(method: string, params: string, signal?: AbortSignal): Promise<string> {
    if (signal?.aborted) {
      throw abortError(signal);
    }
    const refusal = this.refusal();
    if (refusal !== undefined) {
      throw refusal;
    }
    this.held++;
    try {
      return await this.post(method, params, signal);
    } finally {
      this.held--;
    }
  }

  refusal(): ConnectError | undefined {
    const unavailable = this.failure ?? this.closed;
    if (unavailable !== undefined) {
      return unavailable;
    }
    return this.held < MAX_PENDING_WASM_CALLS
      ? undefined
      : new ConnectError(
          `the sysml-wasm worker already holds ${MAX_PENDING_WASM_CALLS} unanswered calls`,
          Code.ResourceExhausted,
        );
  }

  private async post(method: string, params: string, signal?: AbortSignal): Promise<string> {
    if (signal === undefined) {
      await this.ready;
    } else {
      await withAbort(this.ready, signal);
    }
    if (signal?.aborted) {
      throw abortError(signal);
    }
    const unavailable = this.failure ?? this.closed;
    if (unavailable !== undefined) {
      throw unavailable;
    }
    const id = this.nextId++;
    const request = { type: "call", id, method, params } as const;
    return new Promise<string>((resolve, reject) => {
      if (signal === undefined) {
        this.pending.set(id, { request, resolve, reject });
      } else {
        const onAbort = (): void => {
          const reason = abortError(signal);
          const pending = this.removePending(id);
          if (pending === undefined) {
            return;
          }
          pending.reject(reason);
          if (id === this.active) {
            const closed = new ConnectError(
              "the sysml-wasm worker was terminated after a call was cancelled or timed out; open a new connection",
              Code.Unavailable,
              undefined,
              undefined,
              reason,
            );
            void this.end(closed).catch(() => undefined);
          }
        };
        this.pending.set(id, { request, resolve, reject, signal, onAbort });
        signal.addEventListener("abort", onAbort, { once: true });
        if (signal.aborted) {
          onAbort();
          return;
        }
      }
      this.dispatch();
    });
  }

  // Only one call leaves the host, so a call still in the queue can be withdrawn safely.
  private dispatch(): void {
    while (this.active === undefined && this.closed === undefined && this.failure === undefined) {
      const next = this.pending.values().next().value;
      if (next === undefined) {
        return;
      }
      const { request } = next;
      this.active = request.id;
      try {
        this.endpoint.post(request, []);
      } catch (error) {
        this.removePending(request.id)?.reject(ConnectError.from(error, Code.Unavailable));
        if (this.active === request.id) {
          this.active = undefined;
        }
      }
    }
  }

  close(): Promise<void> {
    return this.end(new ConnectError("the sysml-wasm worker was closed", Code.Unavailable));
  }

  private end(closed: ConnectError): Promise<void> {
    if (this.termination !== undefined) {
      return this.termination;
    }
    this.closed = closed;
    for (const id of this.pending.keys()) {
      this.removePending(id)?.reject(closed);
    }
    this.termination = this.terminate();
    return this.termination;
  }

  private async terminate(): Promise<void> {
    try {
      this.endpoint.post({ type: "close" }, []);
    } catch {
      // A worker that has already failed has no message loop to close.
    }
    await this.endpoint.terminate();
  }

  private receive(message: WasmWorkerResponse): void {
    if (this.closed !== undefined || this.failure !== undefined) {
      return;
    }
    if (message.type === "ready") {
      this.version = message.version;
      this.resolveReady();
      return;
    }
    if (message.type === "failed") {
      this.fail(new Error(message.message));
      return;
    }
    if (message.id === this.active) {
      this.active = undefined;
      this.removePending(message.id)?.resolve(message.envelope);
      this.dispatch();
    }
  }

  private fail(reason: Error): void {
    if (this.failure !== undefined || this.closed !== undefined) {
      return;
    }
    this.failure = ConnectError.from(reason, Code.Unavailable);
    this.rejectReady(this.failure);
    for (const id of this.pending.keys()) {
      this.removePending(id)?.reject(this.failure);
    }
  }

  private removePending(id: number): PendingWorkerCall | undefined {
    const pending = this.pending.get(id);
    if (pending !== undefined) {
      this.pending.delete(id);
      if (pending.signal !== undefined && pending.onAbort !== undefined) {
        pending.signal.removeEventListener("abort", pending.onAbort);
      }
    }
    return pending;
  }
}

interface PendingWorkerCall {
  request: Extract<WasmWorkerRequest, { type: "call" }>;
  resolve: (envelope: string) => void;
  reject: (error: unknown) => void;
  signal?: AbortSignal;
  onAbort?: () => void;
}

/**
 * Serves the shared init/call protocol on a Node or browser worker port.
 */
export function serveWasmPort(port: WasmPortLike, loaders: WasmPortLoaders = {}): void {
  let host: WasmHost | undefined;
  let initializing = false;
  let closed = false;
  let draining = false;
  const queued = new Map<number, Extract<WasmWorkerRequest, { type: "call" }>>();

  const onMessage = (event: MessageEvent<WasmWorkerRequest>): void => {
    const request = event.data;
    if (request.type === "init") {
      if (initializing || host !== undefined || closed) {
        port.postMessage({ type: "failed", message: "the WASM worker is already initialized" });
        return;
      }
      initializing = true;
      void initialize(request.wasm, request.wasmExec);
      return;
    }
    if (request.type === "close") {
      closed = true;
      void host?.close();
      return;
    }
    if (request.type === "cancel") {
      queued.delete(request.id);
      return;
    }
    if (queued.size >= MAX_PENDING_WASM_CALLS) {
      port.postMessage({
        type: "answer",
        id: request.id,
        envelope: errorEnvelope(
          new ConnectError(
            `the WASM worker already holds ${MAX_PENDING_WASM_CALLS} waiting calls`,
            Code.ResourceExhausted,
          ),
        ),
      });
      return;
    }
    queued.set(request.id, request);
    if (!draining) {
      draining = true;
      void drain();
    }
  };

  const answer = async (request: Extract<WasmWorkerRequest, { type: "call" }>): Promise<string> => {
    if (closed || host === undefined) {
      return errorEnvelope(new ConnectError("the WASM worker is unavailable", Code.Unavailable));
    }
    try {
      return await host.call(request.method, request.params);
    } catch (cause) {
      return errorEnvelope(cause);
    }
  };

  // Serves the waiting calls one at a time, so a cancelled call leaves nothing behind.
  const drain = async (): Promise<void> => {
    // The Go call blocks this thread, so cancellations sent meanwhile are read first.
    await nextTask();
    const request = queued.values().next().value;
    if (request === undefined) {
      draining = false;
      return;
    }
    queued.delete(request.id);
    const envelope = await answer(request);
    try {
      port.postMessage({ type: "answer", id: request.id, envelope });
    } catch (cause) {
      reportUnposted(request.id, cause);
    }
    if (queued.size > 0) {
      void drain();
    } else {
      draining = false;
    }
  };

  // An answer the port refuses costs that call alone: the calls behind it are still served.
  const reportUnposted = (id: number, cause: unknown): void => {
    try {
      port.postMessage({ type: "answer", id, envelope: errorEnvelope(cause) });
    } catch {
      // The port takes no answer for this call at all, so its caller is left to its own deadline.
    }
  };

  const initialize = async (
    source: WorkerWasmSource,
    wasmExec: string | undefined,
  ): Promise<void> => {
    try {
      const module = loaders.loadWasm
        ? await loaders.loadWasm(source)
        : await loadWasmSource(source);
      const Go = loaders.loadGo
        ? await loaders.loadGo(wasmExec)
        : await loadGoConstructor(wasmExec);
      host = await instantiateInline(module, Go);
      port.postMessage({ type: "ready", version: host.version });
    } catch (cause) {
      port.postMessage({ type: "failed", message: errorMessage(cause) });
    }
  };

  port.addEventListener("message", onMessage);
  port.start?.();
}

// Resolves once the messages already delivered to this thread have been handled.
function nextTask(): Promise<void> {
  return new Promise((resolve) => {
    const channel = new MessageChannel();
    channel.port1.onmessage = (): void => {
      channel.port1.close();
      resolve();
    };
    channel.port2.postMessage(undefined);
  });
}

/** Loads and caches the Go constructor installed by wasm_exec.js. */
export function loadGoConstructor(wasmExec?: string): Promise<GoConstructor> {
  if (wasmExec === undefined) {
    return goConstructorLoads.then(() => {
      const Go = globalGoConstructor();
      if (Go === undefined) {
        throw new OpenSysMLError("Go is unavailable; supply the matching wasm_exec.js");
      }
      return Go;
    });
  }
  const cached = goConstructors.get(wasmExec);
  if (cached !== undefined) {
    return cached;
  }
  const loading = goConstructorLoads.then(() => loadGoConstructorFromScript(wasmExec));
  goConstructors.set(wasmExec, loading);
  goConstructorLoads = loading.then(
    () => undefined,
    () => undefined,
  );
  void loading.catch(() => {
    if (goConstructors.get(wasmExec) === loading) {
      goConstructors.delete(wasmExec);
    }
  });
  return loading;
}

async function loadGoConstructorFromScript(wasmExec: string): Promise<GoConstructor> {
  const runtime = globalThis as typeof globalThis & { Go?: GoConstructor };
  const previous = runtime.Go;
  let loaded: GoConstructor | undefined;
  try {
    try {
      await import(wasmExec);
    } catch (cause) {
      const importScripts = (
        globalThis as typeof globalThis & { importScripts?: (...urls: string[]) => void }
      ).importScripts;
      if (importScripts === undefined) {
        throw new OpenSysMLError(`could not load wasm_exec.js from ${wasmExec}`, { cause });
      }
      importScripts(wasmExec);
    }
    // Accept only a fresh constructor installed by this evaluation.
    const current = runtime.Go;
    if (current === undefined) {
      if (previous !== undefined) {
        throw new OpenSysMLError(
          `wasm_exec.js at ${wasmExec} did not install Go here; it may already have run in this realm. Omit wasmExec to use the installed Go, or load the runtime in a worker`,
        );
      }
      throw new OpenSysMLError("Go is unavailable; supply the matching wasm_exec.js");
    }
    if (current === previous) {
      throw new OpenSysMLError(
        `wasm_exec.js at ${wasmExec} did not install Go here; it may already have run in this realm. Omit wasmExec to use the installed Go, or load the runtime in a worker`,
      );
    }
    loaded = current;
    return current;
  } finally {
    if (previous !== undefined) {
      runtime.Go = previous;
    } else if (loaded === undefined) {
      delete runtime.Go;
    }
  }
}

function globalGoConstructor(): GoConstructor | undefined {
  return (globalThis as typeof globalThis & { Go?: GoConstructor }).Go;
}

const codes = new Set<number>(Object.values(Code).filter((value) => typeof value === "number"));

function isCode(value: unknown): value is Code {
  return typeof value === "number" && codes.has(value);
}

function readEnvelope(envelope: string): unknown {
  let parsed: unknown;
  try {
    parsed = JSON.parse(envelope) as unknown;
  } catch (cause) {
    throw ConnectError.from(cause, Code.Internal);
  }
  if (parsed === null || typeof parsed !== "object") {
    throw new ConnectError("sysml-wasm returned an invalid JSON envelope", Code.Internal);
  }
  const response = parsed as {
    result?: unknown;
    error?: { code?: unknown; message?: unknown } | null;
  };
  if (response.error !== undefined && response.error !== null) {
    const status = isCode(response.error.code) ? response.error.code : Code.Unknown;
    throw new ConnectError(
      typeof response.error.message === "string"
        ? response.error.message
        : "sysml-wasm returned an error",
      status,
    );
  }
  if (!Object.hasOwn(response, "result")) {
    throw new ConnectError("sysml-wasm returned an envelope without a result", Code.Internal);
  }
  return response.result;
}

function withAbort<T>(answer: Promise<T>, signal: AbortSignal): Promise<T> {
  if (signal.aborted) {
    return Promise.reject(abortError(signal));
  }
  return new Promise<T>((resolve, reject) => {
    let settled = false;
    const cleanup = (): void => {
      signal.removeEventListener("abort", onAbort);
    };
    const finish = (callback: (value: T) => void, value: T): void => {
      if (!settled) {
        settled = true;
        cleanup();
        callback(value);
      }
    };
    const fail = (error: unknown): void => {
      if (!settled) {
        settled = true;
        cleanup();
        reject(ConnectError.from(error, Code.Internal));
      }
    };
    const onAbort = (): void => {
      fail(abortError(signal));
    };
    signal.addEventListener("abort", onAbort, { once: true });
    answer.then(
      (value) => {
        finish(resolve, value);
      },
      fail,
    );
  });
}

function abortError(signal: AbortSignal): ConnectError {
  return ConnectError.from(getAbortSignalReason(signal), Code.Canceled);
}

function errorEnvelope(error: unknown): string {
  const connectError = ConnectError.from(error, Code.Internal);
  return JSON.stringify({
    jsonrpc: "2.0",
    id: null,
    error: { code: connectError.code, message: connectError.rawMessage },
  });
}

export async function loadWasmSource(
  source: WorkerWasmSource | URL | Response,
): Promise<BufferSource | WebAssembly.Module> {
  if (
    source instanceof WebAssembly.Module ||
    source instanceof ArrayBuffer ||
    ArrayBuffer.isView(source)
  ) {
    return source;
  }
  const response = source instanceof Response ? source : await fetch(source);
  if (!response.ok) {
    throw new OpenSysMLError(`could not fetch the WebAssembly module: ${response.status}`);
  }
  if (typeof WebAssembly.compileStreaming === "function") {
    try {
      return await WebAssembly.compileStreaming(response.clone());
    } catch {
      // Some servers omit the application/wasm content type required by streaming.
    }
  }
  return response.arrayBuffer();
}

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

function globalWasmSurface(): GlobalWasmSurface | undefined {
  return (globalThis as typeof globalThis & { sysmlWasm?: GlobalWasmSurface }).sysmlWasm;
}
