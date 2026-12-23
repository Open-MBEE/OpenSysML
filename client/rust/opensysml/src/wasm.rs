use std::collections::{HashMap, VecDeque};
use std::fmt;
use std::fs::File;
use std::io::{self, BufRead, BufReader, Read, Write};
use std::path::Path;
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Condvar, Mutex, OnceLock, PoisonError, Weak};
use std::thread::{self, JoinHandle};
use std::time::{Duration, Instant};

use prost::Message;
use prost_reflect::{DescriptorPool, DeserializeOptions, DynamicMessage, SerializeOptions};
use serde_json::Value as JsonValue;
use sha2::{Digest, Sha256};
use wasmi::{Config, Engine, Linker, Module, Store, TypedFunc, TypedResumableCall};
use wasmi_wasi::wasi_common::pipe::{ReadPipe, WritePipe};
use wasmi_wasi::{ambient_authority, Dir, WasiCtx, WasiCtxBuilder};

use crate::error::{Error, Status};

/// Environment variable naming the `wasip1` `sysml-wasm.wasm` module path.
pub const WASM_ENV: &str = "OPENSYSML_WASM_WASIP1";

/// Default per-call timeout for in-process `sysml-wasm` connections (60 seconds).
pub const DEFAULT_WASM_CALL_TIMEOUT: Duration = Duration::from_secs(60);

/// Options for opening an in-process `sysml-wasm` connection.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct WasmOptions {
    /// Per-call timeout (startup included); `None` disables it. Timeout closes the session.
    pub call_timeout: Option<Duration>,
}

impl Default for WasmOptions {
    fn default() -> Self {
        Self {
            call_timeout: Some(DEFAULT_WASM_CALL_TIMEOUT),
        }
    }
}

impl WasmOptions {
    /// Set the per-call timeout; pass `None` to wait without a deadline.
    pub fn with_call_timeout(mut self, timeout: Option<Duration>) -> Self {
        self.call_timeout = timeout;
        self
    }

    /// Disable the per-call timeout so calls wait until the engine answers.
    pub fn without_timeout(mut self) -> Self {
        self.call_timeout = None;
        self
    }
}

const MAX_BODY_BYTES: usize = 128 << 20;
const MAX_HEADER_BYTES: usize = 64 << 10;
const MAX_MODULE_BYTES: u64 = 256 << 20;
const PIPE_CAPACITY: usize = 4 << 20;
const STDERR_LINES_KEPT: usize = 20;
const STDERR_LINE_MAX_BYTES: usize = 4096;
const FUEL_SLICE: u64 = 1_000_000;
const DESCRIPTOR_BYTES: &[u8] = include_bytes!("proto/sysml.descriptor.binpb");

static DESCRIPTOR_POOL: OnceLock<DescriptorPool> = OnceLock::new();
static COMPILED_MODULES: OnceLock<Mutex<HashMap<[u8; 32], Weak<CompiledModule>>>> = OnceLock::new();

fn descriptor_pool() -> &'static DescriptorPool {
    DESCRIPTOR_POOL.get_or_init(|| {
        DescriptorPool::decode(DESCRIPTOR_BYTES)
            .expect("committed sysml.descriptor.binpb is a valid FileDescriptorSet")
    })
}

fn compiled_modules() -> &'static Mutex<HashMap<[u8; 32], Weak<CompiledModule>>> {
    COMPILED_MODULES.get_or_init(|| Mutex::new(HashMap::new()))
}

struct CompiledModule {
    engine: Engine,
    module: Module,
}

fn compile_wasip1(bytes: &[u8]) -> Result<Arc<CompiledModule>, Error> {
    let digest: [u8; 32] = Sha256::digest(bytes).into();
    if let Some(cached) = compiled_modules()
        .lock()
        .unwrap_or_else(PoisonError::into_inner)
        .get(&digest)
        .and_then(Weak::upgrade)
    {
        return Ok(cached);
    }

    let mut config = Config::default();
    config.consume_fuel(true);
    let engine = Engine::new(&config);
    let module = Module::new(&engine, bytes)
        .map_err(|error| Error::ServiceStart(format!("invalid sysml-wasm module: {error}")))?;

    for import in module.imports() {
        let module_name = import.module();
        if module_name == "gojs" {
            return Err(Error::ServiceStart(
                "module imports 'gojs' (a GOOS=js build); Connection::wasm requires the wasip1 build (make build-wasm-wasip1)"
                    .to_owned(),
            ));
        }
        if module_name != "wasi_snapshot_preview1" {
            return Err(Error::ServiceStart(format!(
                "sysml-wasm module imports unsupported module {module_name:?}; only 'wasi_snapshot_preview1' is supported"
            )));
        }
    }

    let compiled = Arc::new(CompiledModule { engine, module });
    let mut cache = compiled_modules()
        .lock()
        .unwrap_or_else(PoisonError::into_inner);
    cache.retain(|_, weak| weak.strong_count() > 0);
    cache.insert(digest, Arc::downgrade(&compiled));
    Ok(compiled)
}

#[derive(Default)]
struct PipeState {
    buf: VecDeque<u8>,
    closed: bool,
}

struct PipeShared {
    state: Mutex<PipeState>,
    condvar: Condvar,
}

struct PipeWriter {
    shared: Arc<PipeShared>,
    deadline: Option<Instant>,
}

struct PipeReader {
    shared: Arc<PipeShared>,
    deadline: Option<Instant>,
}

fn pipe() -> (PipeWriter, PipeReader) {
    let shared = Arc::new(PipeShared {
        state: Mutex::new(PipeState::default()),
        condvar: Condvar::new(),
    });
    (
        PipeWriter {
            shared: Arc::clone(&shared),
            deadline: None,
        },
        PipeReader {
            shared,
            deadline: None,
        },
    )
}

impl PipeWriter {
    fn set_deadline(&mut self, deadline: Option<Instant>) {
        self.deadline = deadline;
    }

    fn close(&self) {
        let mut state = self
            .shared
            .state
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        state.closed = true;
        self.shared.condvar.notify_all();
    }
}

impl Drop for PipeWriter {
    fn drop(&mut self) {
        self.close();
    }
}

impl PipeReader {
    fn set_deadline(&mut self, deadline: Option<Instant>) {
        self.deadline = deadline;
    }

    fn close(&self) {
        let mut state = self
            .shared
            .state
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        state.closed = true;
        state.buf.clear();
        self.shared.condvar.notify_all();
    }
}

impl Drop for PipeReader {
    fn drop(&mut self) {
        self.close();
    }
}

impl Write for PipeWriter {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        let mut state = self
            .shared
            .state
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        while state.buf.len() >= PIPE_CAPACITY && !state.closed {
            if let Some(deadline) = self.deadline {
                let Some(remaining) = deadline.checked_duration_since(Instant::now()) else {
                    return Err(io::Error::new(
                        io::ErrorKind::TimedOut,
                        "sysml-wasm request timed out",
                    ));
                };
                let (next, wait) = self
                    .shared
                    .condvar
                    .wait_timeout(state, remaining)
                    .unwrap_or_else(PoisonError::into_inner);
                state = next;
                if wait.timed_out() && state.buf.len() >= PIPE_CAPACITY && !state.closed {
                    return Err(io::Error::new(
                        io::ErrorKind::TimedOut,
                        "sysml-wasm request timed out",
                    ));
                }
            } else {
                state = self
                    .shared
                    .condvar
                    .wait(state)
                    .unwrap_or_else(PoisonError::into_inner);
            }
        }
        if state.closed {
            return Err(io::Error::new(io::ErrorKind::BrokenPipe, "pipe closed"));
        }
        let space = PIPE_CAPACITY - state.buf.len();
        let count = buf.len().min(space);
        state.buf.extend(&buf[..count]);
        self.shared.condvar.notify_all();
        Ok(count)
    }

    fn flush(&mut self) -> io::Result<()> {
        Ok(())
    }
}

impl Read for PipeReader {
    fn read(&mut self, out: &mut [u8]) -> io::Result<usize> {
        if out.is_empty() {
            return Ok(0);
        }
        let mut state = self
            .shared
            .state
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        while state.buf.is_empty() && !state.closed {
            if let Some(deadline) = self.deadline {
                let Some(remaining) = deadline.checked_duration_since(Instant::now()) else {
                    return Err(io::Error::new(
                        io::ErrorKind::TimedOut,
                        "sysml-wasm response timed out",
                    ));
                };
                let (next, wait) = self
                    .shared
                    .condvar
                    .wait_timeout(state, remaining)
                    .unwrap_or_else(PoisonError::into_inner);
                state = next;
                if wait.timed_out() && state.buf.is_empty() && !state.closed {
                    return Err(io::Error::new(
                        io::ErrorKind::TimedOut,
                        "sysml-wasm response timed out",
                    ));
                }
            } else {
                state = self
                    .shared
                    .condvar
                    .wait(state)
                    .unwrap_or_else(PoisonError::into_inner);
            }
        }
        if state.buf.is_empty() {
            return Ok(0);
        }
        let count = out.len().min(state.buf.len());
        for slot in out.iter_mut().take(count) {
            *slot = state.buf.pop_front().unwrap_or(0);
        }
        self.shared.condvar.notify_all();
        Ok(count)
    }
}

struct StderrTail {
    lines: Arc<Mutex<VecDeque<String>>>,
    partial: Vec<u8>,
    discarding: bool,
}

impl StderrTail {
    fn new(lines: Arc<Mutex<VecDeque<String>>>) -> Self {
        Self {
            lines,
            partial: Vec::new(),
            discarding: false,
        }
    }

    fn push_line(&self, line: String) {
        let mut guard = self.lines.lock().unwrap_or_else(PoisonError::into_inner);
        if guard.len() == STDERR_LINES_KEPT {
            guard.pop_front();
        }
        guard.push_back(line);
    }

    fn finish_partial(&mut self) {
        if !self.partial.is_empty() {
            let bytes = std::mem::take(&mut self.partial);
            let line = String::from_utf8_lossy(&bytes)
                .trim_end_matches('\r')
                .to_owned();
            if !line.is_empty() {
                self.push_line(line);
            }
        }
        self.discarding = false;
    }
}

impl Write for StderrTail {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        for &byte in buf {
            if byte == b'\n' {
                self.finish_partial();
            } else if !self.discarding {
                if self.partial.len() < STDERR_LINE_MAX_BYTES {
                    self.partial.push(byte);
                } else {
                    self.discarding = true;
                }
            }
        }
        Ok(buf.len())
    }

    fn flush(&mut self) -> io::Result<()> {
        self.finish_partial();
        Ok(())
    }
}

struct SessionIo {
    writer: PipeWriter,
    reader: BufReader<PipeReader>,
    next_id: u64,
}

/// Error from a WASM RPC call, distinguishing local client-side option refusals
/// from wire/runtime errors so `Connection::gated_rpc` preserves local refusals
/// as `Error::Service { status: Status::Unimplemented, .. }`.
pub(crate) enum WasmCallError {
    LocalRefusal(Error),
    Other(Error),
}

impl WasmCallError {
    pub(crate) fn into_error(self) -> Error {
        match self {
            Self::LocalRefusal(err) | Self::Other(err) => err,
        }
    }
}

pub(crate) struct WasmSession {
    io: Mutex<SessionIo>,
    call_timeout: Option<Duration>,
    stderr: Arc<Mutex<VecDeque<String>>>,
    exit_error: Arc<Mutex<Option<String>>>,
    cancelled: Arc<AtomicBool>,
    supports_run_lint_options: AtomicBool,
    mount_cwd: Option<String>,
    worker: Mutex<Option<JoinHandle<()>>>,
    _compiled: Arc<CompiledModule>,
}

impl fmt::Debug for WasmSession {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.debug_struct("WasmSession").finish_non_exhaustive()
    }
}

impl WasmSession {
    pub(crate) fn from_file(path: &Path, options: WasmOptions) -> Result<Self, Error> {
        let file = File::open(path).map_err(|error| {
            Error::ServiceStart(format!(
                "could not open sysml-wasm module at {}: {error}",
                path.display()
            ))
        })?;
        if let Ok(meta) = file.metadata() {
            if meta.len() > MAX_MODULE_BYTES {
                return Err(Error::ServiceStart(format!(
                    "sysml-wasm module at {} is {} bytes, exceeding the {MAX_MODULE_BYTES}-byte limit",
                    path.display(),
                    meta.len()
                )));
            }
        }
        let mut bytes = Vec::new();
        file.take(MAX_MODULE_BYTES + 1)
            .read_to_end(&mut bytes)
            .map_err(|error| {
                Error::ServiceStart(format!(
                    "could not read sysml-wasm module at {}: {error}",
                    path.display()
                ))
            })?;
        if (bytes.len() as u64) > MAX_MODULE_BYTES {
            return Err(Error::ServiceStart(format!(
                "sysml-wasm module at {} exceeds the {MAX_MODULE_BYTES}-byte limit",
                path.display()
            )));
        }
        Self::from_bytes(&bytes, options)
    }

    pub(crate) fn from_bytes(bytes: &[u8], options: WasmOptions) -> Result<Self, Error> {
        let compiled = compile_wasip1(bytes)?;
        let (host_writer, guest_stdin) = pipe();
        let (guest_stdout, host_reader) = pipe();
        let stderr_lines = Arc::new(Mutex::new(VecDeque::with_capacity(STDERR_LINES_KEPT)));
        let stderr_tail = StderrTail::new(Arc::clone(&stderr_lines));

        let mut wasi_builder = WasiCtxBuilder::new();
        wasi_builder
            .arg("sysml-wasm")
            .map_err(|error| Error::ServiceStart(format!("configure WASI argv: {error}")))?;
        wasi_builder
            .stdin(Box::new(ReadPipe::new(guest_stdin)))
            .stdout(Box::new(WritePipe::new(guest_stdout)))
            .stderr(Box::new(WritePipe::new(stderr_tail)));

        let mount_cwd = std::env::current_dir()
            .ok()
            .and_then(|path| path.to_str().map(str::to_owned));
        if let Ok(cwd) = Dir::open_ambient_dir(".", ambient_authority()) {
            let _ = wasi_builder.preopened_dir(cwd, ".");
        }
        #[cfg(unix)]
        if let Ok(root) = Dir::open_ambient_dir("/", ambient_authority()) {
            let _ = wasi_builder.preopened_dir(root, "/");
        }
        #[cfg(not(unix))]
        if let Ok(cwd_root) = Dir::open_ambient_dir(".", ambient_authority()) {
            let _ = wasi_builder.preopened_dir(cwd_root, "/");
        }

        let wasi_ctx = wasi_builder.build();
        let mut store: Store<WasiCtx> = Store::new(&compiled.engine, wasi_ctx);
        store
            .set_fuel(FUEL_SLICE)
            .map_err(|error| Error::ServiceStart(format!("configure sysml-wasm fuel: {error}")))?;
        let mut linker: Linker<WasiCtx> = Linker::new(&compiled.engine);
        wasmi_wasi::add_to_linker(&mut linker, |ctx: &mut WasiCtx| ctx)
            .map_err(|error| Error::ServiceStart(format!("link WASI preview1: {error}")))?;

        let instance = linker
            .instantiate(&mut store, &compiled.module)
            .map_err(|error| Error::ServiceStart(format!("instantiate sysml-wasm: {error}")))?
            .start(&mut store)
            .map_err(|error| Error::ServiceStart(format!("initialize sysml-wasm: {error}")))?;

        let start = instance
            .get_typed_func::<(), ()>(&store, "_start")
            .map_err(|error| {
                Error::ServiceStart(format!("sysml-wasm module exports no _start: {error}"))
            })?;

        let exit_error = Arc::new(Mutex::new(None));
        let exit_error_worker = Arc::clone(&exit_error);
        let cancelled = Arc::new(AtomicBool::new(false));
        let cancelled_worker = Arc::clone(&cancelled);

        let worker = thread::Builder::new()
            .name("opensysml-wasm".to_owned())
            .spawn(move || {
                if let Err(error) = run_resumable(&mut store, start, &cancelled_worker) {
                    // Normal WASI proc_exit(0) surfaces as an i32 exit code of 0.
                    let is_clean_exit = error.as_trap_code().is_none()
                        && error.to_string().contains("exit status 0");
                    if !is_clean_exit && !cancelled_worker.load(Ordering::Acquire) {
                        let mut guard = exit_error_worker
                            .lock()
                            .unwrap_or_else(PoisonError::into_inner);
                        *guard = Some(error.to_string());
                    }
                }
                // Drop `store` (and therefore WasiCtx + WritePipe(guest_stdout)) so
                // any host reader waiting for a frame immediately observes EOF.
                drop(store);
            })
            .map_err(|error| {
                Error::ServiceStart(format!("spawn opensysml-wasm worker thread: {error}"))
            })?;

        Ok(Self {
            io: Mutex::new(SessionIo {
                writer: host_writer,
                reader: BufReader::new(host_reader),
                next_id: 1,
            }),
            call_timeout: options.call_timeout,
            stderr: stderr_lines,
            exit_error,
            cancelled,
            supports_run_lint_options: AtomicBool::new(false),
            mount_cwd,
            worker: Mutex::new(Some(worker)),
            _compiled: compiled,
        })
    }

    pub(crate) fn set_supports_run_lint_options(&self, supported: bool) {
        self.supports_run_lint_options
            .store(supported, Ordering::Release);
    }

    #[cfg(test)]
    pub(crate) fn for_test<F>(mut responder: F) -> Self
    where
        F: FnMut(&str, &JsonValue) -> JsonValue + Send + 'static,
    {
        let compiled = compile_wasip1(b"\0asm\x01\0\0\0").expect("compile empty test wasm module");
        let (host_writer, guest_stdin) = pipe();
        let (mut guest_stdout, host_reader) = pipe();
        let cancelled = Arc::new(AtomicBool::new(false));
        let worker_cancelled = Arc::clone(&cancelled);
        let worker = thread::spawn(move || {
            let mut reader = BufReader::new(guest_stdin);
            while !worker_cancelled.load(Ordering::Acquire) {
                let Ok(frame) = read_frame(&mut reader) else {
                    break;
                };
                let req: JsonValue = serde_json::from_slice(&frame).expect("valid JSON-RPC frame");
                let id = req.get("id").cloned().unwrap_or(JsonValue::Null);
                let method = req.get("method").and_then(JsonValue::as_str).unwrap_or("");
                let params = req.get("params").unwrap_or(&JsonValue::Null);
                let mut reply = responder(method, params);
                if let Some(obj) = reply.as_object_mut() {
                    obj.insert("jsonrpc".to_owned(), JsonValue::String("2.0".to_owned()));
                    obj.insert("id".to_owned(), id);
                }
                let body = serde_json::to_vec(&reply).expect("encode JSON-RPC reply");
                if write_frame(&mut guest_stdout, &body).is_err() {
                    break;
                }
            }
            guest_stdout.close();
        });
        Self {
            io: Mutex::new(SessionIo {
                writer: host_writer,
                reader: BufReader::new(host_reader),
                next_id: 1,
            }),
            call_timeout: Some(DEFAULT_WASM_CALL_TIMEOUT),
            stderr: Arc::new(Mutex::new(VecDeque::new())),
            exit_error: Arc::new(Mutex::new(None)),
            cancelled,
            supports_run_lint_options: AtomicBool::new(false),
            mount_cwd: None,
            worker: Mutex::new(Some(worker)),
            _compiled: compiled,
        }
    }

    pub(crate) fn call<T, R>(&self, method: &str, request: T) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        self.call_with_timeout(method, request, self.call_timeout)
    }

    pub(crate) fn call_checked<T, R>(&self, method: &str, request: T) -> Result<R, WasmCallError>
    where
        T: Message,
        R: Message + Default,
    {
        self.call_with_timeout_checked(method, request, self.call_timeout)
    }

    pub(crate) fn call_with_timeout<T, R>(
        &self,
        method: &str,
        request: T,
        timeout: Option<Duration>,
    ) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        self.call_with_timeout_checked(method, request, timeout)
            .map_err(WasmCallError::into_error)
    }

    fn call_with_timeout_checked<T, R>(
        &self,
        method: &str,
        request: T,
        timeout: Option<Duration>,
    ) -> Result<R, WasmCallError>
    where
        T: Message,
        R: Message + Default,
    {
        if self.cancelled.load(Ordering::Acquire) {
            return Err(WasmCallError::Other(Error::Transport(
                "sysml-wasm session is closed; reconnect to call again".to_owned(),
            )));
        }
        if timeout.is_some_and(|limit| limit.is_zero()) {
            return Err(WasmCallError::Other(Error::Service {
                status: Status::DeadlineExceeded,
                message: format!("sysml-wasm {method} deadline exceeded"),
            }));
        }

        let service = descriptor_pool()
            .get_service_by_name("sysml.SysMLService")
            .ok_or_else(|| {
                WasmCallError::Other(Error::Decode(
                    "descriptor pool missing sysml.SysMLService".to_owned(),
                ))
            })?;
        let method_desc = service
            .methods()
            .find(|candidate| candidate.name() == method)
            .ok_or_else(|| {
                WasmCallError::Other(Error::Service {
                    status: Status::Unimplemented,
                    message: format!("unknown method {method}"),
                })
            })?;

        let req_bytes = request.encode_to_vec();
        let req_dynamic = DynamicMessage::decode(method_desc.input(), req_bytes.as_slice())
            .map_err(|error| {
                WasmCallError::Other(Error::Decode(format!("encode {method} request: {error}")))
            })?;
        let mut params_json = req_dynamic
            .serialize_with_options(serde_json::value::Serializer, &SerializeOptions::new())
            .map_err(|error| {
                WasmCallError::Other(Error::Decode(format!("serialize {method} params: {error}")))
            })?;
        reject_unsupported_wasm_fields(
            method,
            &params_json,
            self.supports_run_lint_options.load(Ordering::Acquire),
        )
        .map_err(WasmCallError::LocalRefusal)?;
        normalize_wasm_paths(method, &mut params_json, self.mount_cwd.as_deref())
            .map_err(WasmCallError::Other)?;

        self.send_jsonrpc(method, &method_desc, params_json, timeout)
            .map_err(WasmCallError::Other)
    }

    fn send_jsonrpc<R>(
        &self,
        method: &str,
        method_desc: &prost_reflect::MethodDescriptor,
        params_json: JsonValue,
        timeout: Option<Duration>,
    ) -> Result<R, Error>
    where
        R: Message + Default,
    {
        let deadline = timeout
            .map(|limit| {
                Instant::now().checked_add(limit).ok_or_else(|| {
                    Error::InvalidRequest(format!("timeout {limit:?} exceeds clock range"))
                })
            })
            .transpose()?;
        let mut io = self.io.lock().unwrap_or_else(PoisonError::into_inner);
        if self.cancelled.load(Ordering::Acquire) {
            return Err(Error::Transport(
                "sysml-wasm session is closed; reconnect to call again".to_owned(),
            ));
        }
        if deadline.is_some_and(|limit| Instant::now() >= limit) {
            return Err(Error::Service {
                status: Status::DeadlineExceeded,
                message: format!("sysml-wasm {method} deadline exceeded"),
            });
        }

        let id = io.next_id;
        io.next_id = io.next_id.saturating_add(1);

        let envelope = serde_json::json!({
            "jsonrpc": "2.0",
            "id": id,
            "method": method,
            "params": params_json,
        });
        let body = serde_json::to_vec(&envelope)
            .map_err(|error| Error::Decode(format!("encode JSON-RPC request: {error}")))?;
        check_request_frame_size(method, body.len())?;

        io.writer.set_deadline(deadline);
        io.reader.get_mut().set_deadline(deadline);

        let write_result = write_frame(&mut io.writer, &body);
        if let Err(error) = write_result {
            io.writer.set_deadline(None);
            io.reader.get_mut().set_deadline(None);
            if error.kind() == io::ErrorKind::TimedOut {
                self.retire_locked(&mut io);
                return Err(Error::Service {
                    status: Status::DeadlineExceeded,
                    message: format!(
                        "sysml-wasm {method} timed out after {:?}; session closed",
                        timeout.unwrap_or(Duration::ZERO)
                    ),
                });
            }
            return Err(self.transport_failure(&format!("send {method} request: {error}")));
        }

        let read_result = read_frame(&mut io.reader);
        io.writer.set_deadline(None);
        io.reader.get_mut().set_deadline(None);
        let response_bytes = match read_result {
            Ok(bytes) => bytes,
            Err(error) if error.kind() == io::ErrorKind::TimedOut => {
                self.retire_locked(&mut io);
                return Err(Error::Service {
                    status: Status::DeadlineExceeded,
                    message: format!(
                        "sysml-wasm {method} timed out after {:?}; session closed",
                        timeout.unwrap_or(Duration::ZERO)
                    ),
                });
            }
            Err(error) => {
                return Err(self.transport_failure(&format!("read {method} response: {error}")));
            }
        };

        let response: JsonRpcResponse = serde_json::from_slice(&response_bytes)
            .map_err(|error| Error::Decode(format!("parse {method} JSON-RPC response: {error}")))?;

        if response.id != Some(JsonValue::from(id)) {
            return Err(Error::Transport(format!(
                "JSON-RPC response id mismatch for {method}: expected {id}, got {:?}",
                response.id
            )));
        }

        if let Some(error) = response.error {
            return Err(Error::Service {
                status: Status::from_jsonrpc_code(error.code),
                message: error.message,
            });
        }

        let result_json = response.result.unwrap_or_else(|| serde_json::json!({}));
        let res_dynamic = DynamicMessage::deserialize_with_options(
            method_desc.output(),
            result_json,
            &DeserializeOptions::new().deny_unknown_fields(false),
        )
        .map_err(|error| Error::Decode(format!("decode {method} result: {error}")))?;
        let res_bytes = res_dynamic.encode_to_vec();
        R::decode(res_bytes.as_slice())
            .map_err(|error| Error::Decode(format!("decode {method} wire response: {error}")))
    }

    fn retire_locked(&self, io: &mut SessionIo) {
        self.cancelled.store(true, Ordering::Release);
        io.writer.close();
        io.reader.get_ref().close();
    }

    fn transport_failure(&self, context: &str) -> Error {
        let mut detail = context.to_owned();
        if let Some(exit) = self
            .exit_error
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .as_deref()
        {
            detail.push_str(&format!(" (module exited: {exit})"));
        }
        let stderr = self.stderr.lock().unwrap_or_else(PoisonError::into_inner);
        if !stderr.is_empty() {
            let joined = stderr.iter().cloned().collect::<Vec<_>>().join(" | ");
            detail.push_str(&format!(" [stderr: {joined}]"));
        }
        Error::Transport(detail)
    }
}

impl Drop for WasmSession {
    fn drop(&mut self) {
        self.cancelled.store(true, Ordering::Release);
        let io = self.io.get_mut().unwrap_or_else(PoisonError::into_inner);
        io.writer.close();
        io.reader.get_ref().close();
        if let Some(handle) = self
            .worker
            .get_mut()
            .unwrap_or_else(PoisonError::into_inner)
            .take()
        {
            let _ = handle.join();
        }
    }
}

fn run_resumable(
    store: &mut Store<WasiCtx>,
    start: TypedFunc<(), ()>,
    cancelled: &AtomicBool,
) -> Result<(), wasmi::Error> {
    store.set_fuel(FUEL_SLICE)?;
    let mut call = start.call_resumable(&mut *store, ())?;
    loop {
        match call {
            TypedResumableCall::Finished(()) => return Ok(()),
            TypedResumableCall::HostTrap(trap) => {
                return Err(wasmi::Error::new(trap.host_error().to_string()));
            }
            TypedResumableCall::OutOfFuel(handle) => {
                if cancelled.load(Ordering::Acquire) {
                    return Ok(());
                }
                let next_fuel = FUEL_SLICE.max(handle.required_fuel());
                store.set_fuel(next_fuel)?;
                call = handle.resume(&mut *store)?;
            }
        }
    }
}

#[derive(serde::Deserialize)]
struct JsonRpcResponse {
    #[serde(default)]
    id: Option<JsonValue>,
    #[serde(default)]
    result: Option<JsonValue>,
    #[serde(default)]
    error: Option<JsonRpcError>,
}

#[derive(serde::Deserialize)]
struct JsonRpcError {
    code: i32,
    message: String,
}

fn reject_unsupported_wasm_fields(
    method: &str,
    params: &JsonValue,
    supports_run_lint_options: bool,
) -> Result<(), Error> {
    let allowed: &[&str] = match method {
        "ParseSources" => &["documents", "strictConformance", "keep"],
        "GetSymbol" => &[
            "modelHash",
            "symbolId",
            "includeLibraryMembers",
            "resolveName",
            "lookup",
            "memberOf",
        ],
        "Evaluate" => &[
            "modelHash",
            "expression",
            "contextSymbolId",
            "subjectSymbolId",
        ],
        "GetDiagnostics" if supports_run_lint_options => {
            &["modelHash", "disableLint", "enableLint"]
        }
        "GetDiagnostics" => &["modelHash"],
        "ExecuteAction" if supports_run_lint_options => &[
            "modelHash",
            "actionSymbolId",
            "inputs",
            "schedule",
            "performerSymbolId",
            "trace",
            "events",
            "advance",
            "seed",
            "draws",
            "clockStep",
        ],
        "ExecuteAction" => &[
            "modelHash",
            "actionSymbolId",
            "inputs",
            "schedule",
            "performerSymbolId",
            "trace",
            "events",
            "advance",
        ],
        "ExecuteState" if supports_run_lint_options => &[
            "modelHash",
            "stateMachineSymbolId",
            "events",
            "schedule",
            "performerSymbolId",
            "trace",
            "advance",
            "seed",
            "draws",
            "clockStep",
        ],
        "ExecuteState" => &[
            "modelHash",
            "stateMachineSymbolId",
            "events",
            "schedule",
            "performerSymbolId",
            "trace",
            "advance",
        ],
        _ => return Ok(()),
    };
    let Some(obj) = params.as_object() else {
        return Ok(());
    };
    let mut unsupported: Vec<&str> = obj
        .keys()
        .map(String::as_str)
        .filter(|key| !allowed.contains(key))
        .collect();
    if unsupported.is_empty() {
        return Ok(());
    }
    unsupported.sort_unstable();
    Err(Error::Service {
        status: Status::Unimplemented,
        message: format!(
            "sysml-wasm {method} does not support field(s): {}",
            unsupported.join(", ")
        ),
    })
}

fn check_request_frame_size(method: &str, len: usize) -> Result<(), Error> {
    if len > MAX_BODY_BYTES {
        return Err(Error::InvalidRequest(format!(
            "sysml-wasm {method} request of {len} bytes exceeds the {MAX_BODY_BYTES}-byte frame limit"
        )));
    }
    Ok(())
}

#[cfg_attr(unix, allow(dead_code))]
fn normalize_win_segments(rest: &str) -> Option<Vec<&str>> {
    let mut parts = Vec::new();
    for seg in rest.split(['/', '\\']) {
        match seg {
            "" | "." => {}
            ".." => {
                parts.pop()?;
            }
            other => parts.push(other),
        }
    }
    Some(parts)
}

#[cfg_attr(unix, allow(dead_code))]
fn split_windows_root(path: &str) -> Option<(String, &str)> {
    let bytes = path.as_bytes();
    if bytes.len() >= 2
        && (bytes[0] == b'\\' || bytes[0] == b'/')
        && (bytes[1] == b'\\' || bytes[1] == b'/')
    {
        let trimmed = path.trim_start_matches(['\\', '/']);
        let mut iter = trimmed.splitn(3, ['\\', '/']);
        let server = iter.next().filter(|s| !s.is_empty())?;
        let share = iter.next().filter(|s| !s.is_empty())?;
        let rest = iter.next().unwrap_or("");
        return Some((
            format!(
                "//{}/{}",
                server.to_ascii_lowercase(),
                share.to_ascii_lowercase()
            ),
            rest,
        ));
    }
    if bytes.len() >= 2 && bytes[0].is_ascii_alphabetic() && bytes[1] == b':' {
        let rest = &path[2..];
        if rest.starts_with(['\\', '/']) {
            let drive = (bytes[0] as char).to_ascii_lowercase();
            return Some((format!("{drive}:"), rest));
        }
    }
    None
}

#[cfg_attr(unix, allow(dead_code))]
fn resolve_non_unix_guest_path(raw: &str, cwd: &str) -> Result<String, Error> {
    let outside_err = || {
        Error::InvalidRequest(format!(
            "sysml-wasm cannot read host path {raw:?} outside working directory {cwd:?} on this platform; pass a path under the working directory or use inline content"
        ))
    };

    let bytes = raw.as_bytes();
    let is_unc = bytes.len() >= 2
        && (bytes[0] == b'\\' || bytes[0] == b'/')
        && (bytes[1] == b'\\' || bytes[1] == b'/');
    let has_drive = bytes.len() >= 2 && bytes[0].is_ascii_alphabetic() && bytes[1] == b':';
    let is_root_rel = !is_unc && raw.starts_with(['\\', '/']);

    if is_unc || has_drive {
        let Some((raw_root, raw_rest)) = split_windows_root(raw) else {
            return Err(outside_err());
        };
        let Some((cwd_root, cwd_rest)) = split_windows_root(cwd) else {
            return Err(outside_err());
        };
        if raw_root != cwd_root {
            return Err(outside_err());
        }
        let raw_parts = normalize_win_segments(raw_rest).ok_or_else(outside_err)?;
        let cwd_parts = normalize_win_segments(cwd_rest).ok_or_else(outside_err)?;
        if raw_parts.len() < cwd_parts.len()
            || !raw_parts
                .iter()
                .zip(cwd_parts.iter())
                .all(|(a, b)| a.eq_ignore_ascii_case(b))
        {
            return Err(outside_err());
        }
        let rel = &raw_parts[cwd_parts.len()..];
        return Ok(if rel.is_empty() {
            "/".to_owned()
        } else {
            format!("/{}", rel.join("/"))
        });
    }

    if is_root_rel {
        let cwd_rest = split_windows_root(cwd).map(|(_, rest)| rest).unwrap_or(cwd);
        let raw_parts = normalize_win_segments(raw).ok_or_else(outside_err)?;
        let cwd_parts = normalize_win_segments(cwd_rest).ok_or_else(outside_err)?;
        if raw_parts.len() < cwd_parts.len()
            || !raw_parts
                .iter()
                .zip(cwd_parts.iter())
                .all(|(a, b)| a.eq_ignore_ascii_case(b))
        {
            return Err(outside_err());
        }
        let rel = &raw_parts[cwd_parts.len()..];
        return Ok(if rel.is_empty() {
            "/".to_owned()
        } else {
            format!("/{}", rel.join("/"))
        });
    }

    let parts = normalize_win_segments(raw).ok_or_else(outside_err)?;
    Ok(if parts.is_empty() {
        "/".to_owned()
    } else {
        format!("/{}", parts.join("/"))
    })
}

fn resolve_relative_file_path(value: &mut JsonValue, mount_cwd: Option<&str>) -> Result<(), Error> {
    let Some(raw) = value.as_str() else {
        return Ok(());
    };
    if raw.is_empty() {
        return Ok(());
    }
    #[cfg(unix)]
    {
        let _ = mount_cwd;
        let path = Path::new(raw);
        if path.is_relative() {
            if let Ok(cwd) = std::env::current_dir() {
                let joined = cwd.join(path);
                if let Some(resolved) = joined.to_str() {
                    *value = JsonValue::String(resolved.to_owned());
                }
            }
        }
        Ok(())
    }
    #[cfg(not(unix))]
    {
        let fallback_cwd;
        let cwd_str = match mount_cwd {
            Some(cwd) => cwd,
            None => {
                let cwd = std::env::current_dir().map_err(|error| {
                    Error::InvalidRequest(format!(
                        "resolve working directory for sysml-wasm: {error}"
                    ))
                })?;
                fallback_cwd = cwd
                    .to_str()
                    .ok_or_else(|| {
                        Error::InvalidRequest(
                            "working directory path is not valid UTF-8".to_owned(),
                        )
                    })?
                    .to_owned();
                fallback_cwd.as_str()
            }
        };
        let resolved = resolve_non_unix_guest_path(raw, cwd_str)?;
        *value = JsonValue::String(resolved);
        Ok(())
    }
}

fn normalize_wasm_paths(
    method: &str,
    params: &mut JsonValue,
    mount_cwd: Option<&str>,
) -> Result<(), Error> {
    match method {
        "ParseFile" => {
            if let Some(field) = params.get_mut("filePath") {
                resolve_relative_file_path(field, mount_cwd)?;
            }
        }
        "ParseSources" => {
            if let Some(docs) = params
                .get_mut("documents")
                .and_then(JsonValue::as_array_mut)
            {
                for doc in docs {
                    if let Some(field) = doc.get_mut("filePath") {
                        resolve_relative_file_path(field, mount_cwd)?;
                    }
                }
            }
        }
        _ => {}
    }
    Ok(())
}

fn write_frame(writer: &mut impl Write, body: &[u8]) -> io::Result<()> {
    write!(
        writer,
        "Content-Length: {}\r\nContent-Type: application/json\r\n\r\n",
        body.len()
    )?;
    writer.write_all(body)?;
    writer.flush()
}

fn read_header_line(
    reader: &mut impl BufRead,
    remaining: &mut usize,
) -> io::Result<Option<String>> {
    let mut line = Vec::new();
    loop {
        let available = reader.fill_buf()?;
        if available.is_empty() {
            return if line.is_empty() {
                Ok(None)
            } else {
                Err(io::Error::new(
                    io::ErrorKind::UnexpectedEof,
                    "sysml-wasm closed stdout mid-header",
                ))
            };
        }
        let newline_pos = available.iter().position(|&b| b == b'\n');
        let take = match newline_pos {
            Some(pos) => pos + 1,
            None => available.len(),
        };
        if take > *remaining {
            return Err(io::Error::new(
                io::ErrorKind::InvalidData,
                format!("frame headers exceed the {MAX_HEADER_BYTES}-byte limit"),
            ));
        }
        line.extend_from_slice(&available[..take]);
        *remaining -= take;
        reader.consume(take);
        if newline_pos.is_some() {
            let text = String::from_utf8(line).map_err(|_| {
                io::Error::new(io::ErrorKind::InvalidData, "non-UTF-8 frame header")
            })?;
            return Ok(Some(text));
        }
    }
}

fn read_frame(reader: &mut impl BufRead) -> io::Result<Vec<u8>> {
    let mut content_length: Option<usize> = None;
    let mut saw_header = false;
    let mut header_budget = MAX_HEADER_BYTES;
    loop {
        let Some(line) = read_header_line(reader, &mut header_budget)? else {
            return Err(io::Error::new(
                io::ErrorKind::UnexpectedEof,
                "sysml-wasm closed stdout before answering",
            ));
        };
        let trimmed = line.trim_end_matches(['\r', '\n']);
        if trimmed.is_empty() {
            if saw_header {
                break;
            }
            continue;
        }
        saw_header = true;
        if let Some((name, value)) = trimmed.split_once(':') {
            if name.trim().eq_ignore_ascii_case("content-length") {
                let parsed = value.trim().parse::<usize>().map_err(|_| {
                    io::Error::new(
                        io::ErrorKind::InvalidData,
                        format!("unreadable Content-Length {value:?}"),
                    )
                })?;
                if parsed > MAX_BODY_BYTES {
                    return Err(io::Error::new(
                        io::ErrorKind::InvalidData,
                        format!("frame of {parsed} bytes exceeds the {MAX_BODY_BYTES}-byte limit"),
                    ));
                }
                content_length = Some(parsed);
            }
        }
    }
    let length = content_length
        .ok_or_else(|| io::Error::new(io::ErrorKind::InvalidData, "frame has no Content-Length"))?;
    let mut body = vec![0u8; length];
    reader.read_exact(&mut body)?;
    Ok(body)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::io::Cursor;

    #[test]
    fn frame_roundtrip_writes_and_reads_content_length() {
        let payload = br#"{"jsonrpc":"2.0","id":1,"result":{"version":"dev"}}"#;
        let mut wire = Vec::new();
        write_frame(&mut wire, payload).expect("write_frame");
        let mut reader = BufReader::new(Cursor::new(wire));
        let decoded = read_frame(&mut reader).expect("read_frame");
        assert_eq!(decoded, payload);
    }

    #[test]
    fn oversized_frame_is_refused() {
        let header = format!("Content-Length: {}\r\n\r\n", MAX_BODY_BYTES + 1);
        let mut reader = BufReader::new(Cursor::new(header.into_bytes()));
        let error = read_frame(&mut reader).expect_err("oversized frame should fail");
        assert_eq!(error.kind(), io::ErrorKind::InvalidData);
        assert!(error.to_string().contains("exceeds"));
    }

    #[test]
    fn invalid_wasm_bytes_are_rejected_as_service_start() {
        let error = compile_wasip1(b"not a wasm binary")
            .err()
            .expect("invalid wasm bytes should fail");
        assert!(matches!(error, Error::ServiceStart(_)));
    }

    #[test]
    fn jsonrpc_and_grpc_error_codes_map_to_canonical_status() {
        assert_eq!(Status::from_jsonrpc_code(12), Status::Unimplemented);
        assert_eq!(Status::from_jsonrpc_code(-32601), Status::Unimplemented);
        assert_eq!(Status::from_jsonrpc_code(-32602), Status::InvalidArgument);
        assert_eq!(Status::from_jsonrpc_code(-32603), Status::Internal);
        assert_eq!(Status::from_jsonrpc_code(5), Status::NotFound);
    }

    #[test]
    fn oversized_headers_are_refused() {
        let mut wire = Vec::new();
        for _ in 0..(MAX_HEADER_BYTES / 32 + 4) {
            wire.extend_from_slice(b"X-Pad: 01234567890123456789012345\r\n");
        }
        let mut reader = BufReader::new(Cursor::new(wire));
        let error = read_frame(&mut reader).expect_err("oversized headers should fail");
        assert_eq!(error.kind(), io::ErrorKind::InvalidData);
        assert!(error.to_string().contains("headers exceed"));
    }

    #[test]
    fn stderr_tail_caps_line_bytes_and_count() {
        let lines = Arc::new(Mutex::new(VecDeque::new()));
        let mut tail = StderrTail::new(Arc::clone(&lines));
        let oversized = vec![b'a'; STDERR_LINE_MAX_BYTES * 3];
        tail.write_all(&oversized).expect("write oversized");
        tail.write_all(b"\nsecond\n").expect("write second");
        let guard = lines.lock().unwrap();
        assert_eq!(guard.len(), 2);
        assert_eq!(guard[0].len(), STDERR_LINE_MAX_BYTES);
        assert_eq!(guard[1], "second");
    }

    #[test]
    fn relative_paths_in_parse_requests_are_resolved_against_cwd() {
        let cwd = std::env::current_dir().expect("cwd");
        let mut single = serde_json::json!({"filePath": "model.sysml"});
        normalize_wasm_paths("ParseFile", &mut single, cwd.to_str()).expect("normalize single");
        #[cfg(unix)]
        assert_eq!(
            single["filePath"].as_str(),
            cwd.join("model.sysml").to_str()
        );
        #[cfg(not(unix))]
        assert_eq!(single["filePath"].as_str(), Some("/model.sysml"));

        let mut multi = serde_json::json!({
            "documents": [
                {"filePath": "sub/a.sysml"},
                {"content": "package Inline {}"}
            ]
        });
        normalize_wasm_paths("ParseSources", &mut multi, cwd.to_str()).expect("normalize multi");
        #[cfg(unix)]
        assert_eq!(
            multi["documents"][0]["filePath"].as_str(),
            cwd.join("sub/a.sysml").to_str()
        );
        #[cfg(not(unix))]
        assert_eq!(
            multi["documents"][0]["filePath"].as_str(),
            Some("/sub/a.sysml")
        );
        assert_eq!(
            multi["documents"][1]["content"].as_str(),
            Some("package Inline {}")
        );
    }

    #[test]
    fn non_unix_guest_paths_resolve_relative_and_cwd_absolute_paths_against_root_mount() {
        let cwd = r"C:\Work\Repo";
        assert_eq!(
            resolve_non_unix_guest_path("model.sysml", cwd)
                .expect("relative path")
                .as_str(),
            "/model.sysml"
        );
        assert_eq!(
            resolve_non_unix_guest_path(r".\sub\a.sysml", cwd)
                .expect("backslash relative path")
                .as_str(),
            "/sub/a.sysml"
        );
        assert_eq!(
            resolve_non_unix_guest_path(r"c:\work\repo\sub\a.sysml", cwd)
                .expect("same-drive cwd-prefixed path")
                .as_str(),
            "/sub/a.sysml"
        );
        assert_eq!(
            resolve_non_unix_guest_path(r"\Work\Repo\sub\a.sysml", cwd)
                .expect("root-relative path under cwd")
                .as_str(),
            "/sub/a.sysml"
        );
        assert_eq!(
            resolve_non_unix_guest_path(
                r"\\fileserver\share\repo\sub\a.sysml",
                r"\\FILESERVER\SHARE\repo"
            )
            .expect("UNC path under UNC cwd")
            .as_str(),
            "/sub/a.sysml"
        );
        for outside in [
            r"..\outside.sysml",
            r"C:\Other\a.sysml",
            r"D:\Work\Repo\a.sysml",
            r"C:relative_drive.sysml",
            r"\\server\share\a.sysml",
            r"\Other\a.sysml",
        ] {
            let err = resolve_non_unix_guest_path(outside, cwd)
                .expect_err("path outside cwd must return InvalidRequest");
            assert!(
                matches!(err, Error::InvalidRequest(_)),
                "unexpected error for {outside}: {err:?}"
            );
        }
    }

    #[test]
    fn oversized_request_frame_is_rejected_before_writing() {
        check_request_frame_size("ParseFile", MAX_BODY_BYTES).expect("exact limit is allowed");
        let err = check_request_frame_size("ParseFile", MAX_BODY_BYTES + 1)
            .expect_err("over-limit request must fail before sending");
        assert!(matches!(err, Error::InvalidRequest(_)));
    }

    #[test]
    fn unsupported_wasm_diagnostics_and_execution_fields_are_refused() {
        reject_unsupported_wasm_fields(
            "GetDiagnostics",
            &serde_json::json!({
                "modelHash": "abc",
                "disableLint": ["L001"],
                "enableLint": ["unused-definition"]
            }),
            true,
        )
        .expect("lint filters are supported when run_lint_options is advertised");
        let diag_err = reject_unsupported_wasm_fields(
            "GetDiagnostics",
            &serde_json::json!({"modelHash": "abc", "unknownField": true}),
            true,
        )
        .expect_err("unknown GetDiagnostics fields must be refused on wasm");
        assert!(matches!(
            diag_err,
            Error::Service {
                status: Status::Unimplemented,
                ..
            }
        ));

        reject_unsupported_wasm_fields(
            "ExecuteAction",
            &serde_json::json!({
                "modelHash": "abc",
                "actionSymbolId": "a",
                "trace": true,
                "seed": 42,
                "draws": "fixed",
                "clockStep": 0.1
            }),
            true,
        )
        .expect("seed, draws, and clockStep are supported on wasm ExecuteAction");
        let action_err = reject_unsupported_wasm_fields(
            "ExecuteAction",
            &serde_json::json!({"modelHash": "abc", "actionSymbolId": "a", "unknownField": 1}),
            true,
        )
        .expect_err("unknown ExecuteAction fields must be refused on wasm");
        assert!(matches!(
            action_err,
            Error::Service {
                status: Status::Unimplemented,
                ..
            }
        ));

        reject_unsupported_wasm_fields(
            "ExecuteState",
            &serde_json::json!({
                "modelHash": "abc",
                "stateMachineSymbolId": "s",
                "seed": 42,
                "draws": "fixed",
                "clockStep": 0.1
            }),
            true,
        )
        .expect("seed, draws, and clockStep are supported on wasm ExecuteState");
        let state_err = reject_unsupported_wasm_fields(
            "ExecuteState",
            &serde_json::json!({"modelHash": "abc", "stateMachineSymbolId": "s", "unknownField": 1}),
            true,
        )
        .expect_err("unknown ExecuteState fields must be refused on wasm");
        assert!(matches!(
            state_err,
            Error::Service {
                status: Status::Unimplemented,
                ..
            }
        ));
    }

    #[test]
    fn wasm_run_lint_options_gate_follows_capability_flag() {
        let diag_params =
            serde_json::json!({"modelHash": "abc", "disableLint": ["L001"], "enableLint": ["X"]});
        let action_params = serde_json::json!({"modelHash": "abc", "actionSymbolId": "a", "seed": 42, "draws": "fixed", "clockStep": 0.5});
        let state_params = serde_json::json!({"modelHash": "abc", "stateMachineSymbolId": "s", "seed": 42, "draws": "fixed", "clockStep": 0.5});

        let old_diag = reject_unsupported_wasm_fields("GetDiagnostics", &diag_params, false)
            .expect_err("module without run_lint_options must refuse lint filters");
        assert_eq!(old_diag.status(), Some(Status::Unimplemented));
        reject_unsupported_wasm_fields("GetDiagnostics", &diag_params, true)
            .expect("module with run_lint_options must allow lint filters");

        let old_action = reject_unsupported_wasm_fields("ExecuteAction", &action_params, false)
            .expect_err(
                "module without run_lint_options must refuse seed/draws/clockStep on ExecuteAction",
            );
        assert_eq!(old_action.status(), Some(Status::Unimplemented));
        reject_unsupported_wasm_fields("ExecuteAction", &action_params, true).expect(
            "module with run_lint_options must allow seed/draws/clockStep on ExecuteAction",
        );

        let old_state = reject_unsupported_wasm_fields("ExecuteState", &state_params, false)
            .expect_err(
                "module without run_lint_options must refuse seed/draws/clockStep on ExecuteState",
            );
        assert_eq!(old_state.status(), Some(Status::Unimplemented));
        reject_unsupported_wasm_fields("ExecuteState", &state_params, true)
            .expect("module with run_lint_options must allow seed/draws/clockStep on ExecuteState");
    }

    #[test]
    fn unsupported_wasm_parse_symbol_and_evaluate_fields_are_refused() {
        reject_unsupported_wasm_fields(
            "ParseSources",
            &serde_json::json!({"documents": [], "strictConformance": true}),
            true,
        )
        .expect("standard ParseSources fields are supported");
        let parse_err = reject_unsupported_wasm_fields(
            "ParseSources",
            &serde_json::json!({"documents": [], "baseModelHash": "abc"}),
            true,
        )
        .expect_err("baseModelHash must be refused on wasm");
        assert_eq!(parse_err.status(), Some(Status::Unimplemented));

        reject_unsupported_wasm_fields(
            "GetSymbol",
            &serde_json::json!({"modelHash": "abc", "symbolId": "Demo::x"}),
            true,
        )
        .expect("standard GetSymbol fields are supported");
        for field in [
            serde_json::json!({"modelHash": "abc", "symbolId": "Demo::x", "properties": ["name"]}),
            serde_json::json!({"modelHash": "abc", "symbolId": "Demo::x", "includeImplied": true}),
            serde_json::json!({"modelHash": "abc", "symbolId": "Demo::x", "allSupertypes": true}),
        ] {
            let sym_err = reject_unsupported_wasm_fields("GetSymbol", &field, true)
                .expect_err("unsupported GetSymbol field must be refused on wasm");
            assert_eq!(sym_err.status(), Some(Status::Unimplemented));
        }

        reject_unsupported_wasm_fields(
            "Evaluate",
            &serde_json::json!({"modelHash": "abc", "expression": "1 + 1"}),
            true,
        )
        .expect("standard Evaluate fields are supported");
        let eval_err = reject_unsupported_wasm_fields(
            "Evaluate",
            &serde_json::json!({"modelHash": "abc", "expression": "1 + 1", "unitSystem": "si"}),
            true,
        )
        .expect_err("unitSystem must be refused on wasm");
        assert_eq!(eval_err.status(), Some(Status::Unimplemented));
    }

    #[test]
    fn pipe_reader_times_out_when_deadline_expires() {
        let (_writer, mut reader) = pipe();
        reader.set_deadline(Some(Instant::now() + Duration::from_millis(20)));
        let mut buf = [0u8; 8];
        let err = reader
            .read(&mut buf)
            .expect_err("read past deadline must time out");
        assert_eq!(err.kind(), io::ErrorKind::TimedOut);
    }

    /// Minimal Wasm module whose `_start` runs an infinite loop: `(loop (br 0))`.
    fn infinite_loop_wasm() -> Vec<u8> {
        vec![
            0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00, // magic + version
            0x01, 0x04, 0x01, 0x60, 0x00, 0x00, // type 0: () -> ()
            0x03, 0x02, 0x01, 0x00, // func 0: type 0
            0x07, 0x0a, 0x01, 0x06, b'_', b's', b't', b'a', b'r', b't', 0x00, 0x00, 0x0a, 0x09,
            0x01, 0x07, 0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b,
        ]
    }

    #[test]
    fn wasm_options_default_and_builders() {
        assert_eq!(
            WasmOptions::default().call_timeout,
            Some(DEFAULT_WASM_CALL_TIMEOUT)
        );
        assert_eq!(
            WasmOptions::default()
                .with_call_timeout(Some(Duration::from_secs(120)))
                .call_timeout,
            Some(Duration::from_secs(120))
        );
        assert_eq!(WasmOptions::default().without_timeout().call_timeout, None);
    }

    #[test]
    fn pipe_round_trips_frame_larger_than_pipe_capacity() {
        let (mut writer, reader) = pipe();
        let payload = vec![b'x'; PIPE_CAPACITY + 65_536];
        let expected_len = payload.len();

        let reader_thread = thread::spawn(move || {
            let mut buffered = BufReader::new(reader);
            read_frame(&mut buffered)
        });
        write_frame(&mut writer, &payload).expect("write frame larger than pipe capacity");
        drop(writer);

        let received = reader_thread
            .join()
            .expect("reader thread joined")
            .expect("read frame larger than pipe capacity");
        assert_eq!(received.len(), expected_len);
        assert!(received.iter().all(|&b| b == b'x'));
    }

    /// Minimal WASI module whose `_start` blocks in `fd_read(0, ...)` until stdin closes.
    fn blocking_fd_read_wasm() -> Vec<u8> {
        let mut out = vec![0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00];
        // Type section: type 0 = (i32, i32, i32, i32) -> (i32), type 1 = () -> ()
        out.extend_from_slice(&[
            0x01, 0x0c, 0x02, 0x60, 0x04, 0x7f, 0x7f, 0x7f, 0x7f, 0x01, 0x7f, 0x60, 0x00, 0x00,
        ]);
        // Import section: wasi_snapshot_preview1.fd_read : func 0 (type 0)
        let mut import_body = vec![0x01];
        import_body.push(b"wasi_snapshot_preview1".len() as u8);
        import_body.extend_from_slice(b"wasi_snapshot_preview1");
        import_body.push(b"fd_read".len() as u8);
        import_body.extend_from_slice(b"fd_read");
        import_body.extend_from_slice(&[0x00, 0x00]);
        out.push(0x02);
        out.push(import_body.len() as u8);
        out.extend_from_slice(&import_body);
        // Function section: func 1 has type 1
        out.extend_from_slice(&[0x03, 0x02, 0x01, 0x01]);
        // Memory section: 1 page
        out.extend_from_slice(&[0x05, 0x03, 0x01, 0x00, 0x01]);
        // Export section: memory + _start (func 1)
        out.extend_from_slice(&[
            0x07, 0x13, 0x02, 0x06, b'm', b'e', b'm', b'o', b'r', b'y', 0x02, 0x00, 0x06, b'_',
            b's', b't', b'a', b'r', b't', 0x00, 0x01,
        ]);
        // Code section: loop calling fd_read(0, 0, 1, 8) until nread == 0 (EOF).
        let body = [
            0x00, // 0 locals
            0x41, 0x00, 0x41, 0x10, 0x36, 0x02, 0x00, // i32.store(0, 16)
            0x41, 0x04, 0x41, 0x10, 0x36, 0x02, 0x00, // i32.store(4, 16)
            0x03, 0x40, // loop
            0x41, 0x00, 0x41, 0x00, 0x41, 0x01, 0x41, 0x08, // args (0, 0, 1, 8)
            0x10, 0x00, 0x1a, // call 0; drop
            0x41, 0x08, 0x28, 0x02, 0x00, // i32.load(8) -> nread
            0x0d, 0x00, // br_if 0 (continue while nread != 0)
            0x0b, 0x0b, // end loop; end func
        ];
        out.push(0x0a);
        out.push((body.len() + 2) as u8);
        out.push(0x01);
        out.push(body.len() as u8);
        out.extend_from_slice(&body);
        out
    }

    #[test]
    fn wasm_drop_unblocks_worker_blocked_in_wasi_fd_read() {
        let bytes = blocking_fd_read_wasm();
        let session =
            WasmSession::from_bytes(&bytes, WasmOptions::default()).expect("start fd_read module");
        let err = session
            .call_with_timeout::<_, crate::wire::ServerInfoResponse>(
                "GetServerInfo",
                crate::wire::ServerInfoRequest {},
                Some(Duration::from_millis(40)),
            )
            .expect_err("call against fd_read-only module must time out");
        assert_eq!(err.status(), Some(Status::DeadlineExceeded));

        let drop_start = Instant::now();
        drop(session);
        assert!(
            drop_start.elapsed() < Duration::from_secs(5),
            "drop took {:?}; fd_read worker was not unblocked",
            drop_start.elapsed()
        );
    }

    #[test]
    fn wasm_call_deadline_and_drop_interrupt_infinite_loop_worker() {
        let bytes = infinite_loop_wasm();
        let session =
            WasmSession::from_bytes(&bytes, WasmOptions::default()).expect("start looping module");

        let preexpired: Error = session
            .call_with_timeout::<_, crate::wire::ServerInfoResponse>(
                "GetServerInfo",
                crate::wire::ServerInfoRequest {},
                Some(Duration::ZERO),
            )
            .expect_err("zero timeout must fail immediately");
        assert_eq!(preexpired.status(), Some(Status::DeadlineExceeded));

        let oversized: Error = session
            .call_with_timeout::<_, crate::wire::ServerInfoResponse>(
                "GetServerInfo",
                crate::wire::ServerInfoRequest {},
                Some(Duration::MAX),
            )
            .expect_err("oversized timeout must return an error instead of panicking");
        assert!(
            matches!(oversized, Error::InvalidRequest(_)),
            "expected InvalidRequest for oversized timeout, got {oversized:?}"
        );

        let timed_out: Error = session
            .call_with_timeout::<_, crate::wire::ServerInfoResponse>(
                "GetServerInfo",
                crate::wire::ServerInfoRequest {},
                Some(Duration::from_millis(50)),
            )
            .expect_err("call against looping module must time out");
        assert_eq!(timed_out.status(), Some(Status::DeadlineExceeded));

        let drop_start = Instant::now();
        drop(session);
        assert!(
            drop_start.elapsed() < Duration::from_secs(5),
            "drop took {:?}; worker was not interrupted",
            drop_start.elapsed()
        );

        // Dropping an active looping session without any timed-out call must also exit promptly.
        let active = WasmSession::from_bytes(&bytes, WasmOptions::default())
            .expect("start second looping module");
        let active_drop = Instant::now();
        drop(active);
        assert!(
            active_drop.elapsed() < Duration::from_secs(5),
            "active drop took {:?}; worker was not interrupted",
            active_drop.elapsed()
        );
    }
}
