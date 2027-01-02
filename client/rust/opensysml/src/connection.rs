use std::collections::{HashMap, VecDeque};
use std::env;
use std::io::{BufRead, BufReader, Read};
use std::path::{Path, PathBuf};
use std::process::{Child, ChildStdin, Command, ExitStatus, Stdio};
use std::sync::{Arc, Mutex, OnceLock, PoisonError, Weak};
use std::thread;
use std::time::{Duration, Instant};

use prost::Message;

use crate::binary;
use crate::capabilities::{
    upgrade_remedy, CAPABILITY_EDIT_DOCUMENTS, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
    CAPABILITY_FEATURE_VALUES, CAPABILITY_GRAPH_CUTOFF_WARNINGS, CAPABILITY_INSTANCE_FETCH,
    CAPABILITY_INSTANCE_PATHS, CAPABILITY_PARSE_GRAPH_FORMATS, CAPABILITY_STRICT_CONFORMANCE,
    CAPABILITY_SYMBOL_DERIVED_READS, CAPABILITY_SYMBOL_MEMBERS, CAPABILITY_SYMBOL_MEMBER_DIRECTION,
    CAPABILITY_USER_LIBRARY,
};
use crate::document::ObjectRef;
use crate::domain::{
    is_graph_path, Capabilities, EvalOptions, Evaluation, InstancePaths, Instantiation, Language,
    Lookup, Model, ParseOptions, ServerInfo, Symbol, SymbolOptions,
};
use crate::edit::{edit_result_of, EditCapabilities, EditResult};
use crate::error::{Error, Status};
#[cfg(feature = "wasm")]
use crate::wasm::{WasmCallError, WasmOptions, WasmSession, WASM_ENV};
use crate::wire;

const START_TIMEOUT: Duration = Duration::from_millis(2500);
const USER_LIBRARY_START_TIMEOUT: Duration = Duration::from_secs(30);
// A service that closes its stdout without serving an address is on its way
// out; its exit status is the evidence of why, so it gets this long to arrive
// before it is killed instead.
const STOP_TIMEOUT: Duration = Duration::from_secs(5);
// A child killed under a connection closes its sockets a moment before its exit
// is reportable; a joined child that refuses the handshake gets this long to die.
const EXIT_REPORT_GRACE: Duration = Duration::from_millis(500);
const STDERR_LINES_KEPT: usize = 20;
/// Bound on a buffered response, so a runaway service cannot exhaust memory.
/// A parse of a large model answers far above ureq's 10 MB default.
const RESPONSE_LIMIT: u64 = 1 << 30;

static PRIVATE_SERVICES: OnceLock<Mutex<HashMap<Option<PathBuf>, Weak<PrivateService>>>> =
    OnceLock::new();
static HTTP_AGENT: OnceLock<ureq::Agent> = OnceLock::new();

fn private_services() -> &'static Mutex<HashMap<Option<PathBuf>, Weak<PrivateService>>> {
    PRIVATE_SERVICES.get_or_init(|| Mutex::new(HashMap::new()))
}

fn prune_private_services(registry: &mut HashMap<Option<PathBuf>, Weak<PrivateService>>) {
    registry.retain(|_, weak| weak.strong_count() > 0);
}

fn http_agent() -> &'static ureq::Agent {
    HTTP_AGENT.get_or_init(|| {
        ureq::Agent::config_builder()
            .http_status_as_error(false)
            .timeout_connect(Some(Duration::from_secs(5)))
            .build()
            .into()
    })
}

/// TLS options for connecting to a remote `https://` service.
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct TlsOptions {
    /// PEM-encoded root CA certificate(s) to trust in place of the default WebPKI roots.
    pub ca_cert_pem: Option<Vec<u8>>,
}

impl TlsOptions {
    /// Trust the PEM-encoded root CA certificate(s) in `pem`.
    pub fn with_ca_cert_pem(pem: impl Into<Vec<u8>>) -> Self {
        Self {
            ca_cert_pem: Some(pem.into()),
        }
    }

    /// Trust the PEM-encoded root CA certificate(s) read from `path`.
    pub fn with_ca_cert_file(path: impl AsRef<Path>) -> Result<Self, Error> {
        let bytes = std::fs::read(path.as_ref())?;
        Ok(Self {
            ca_cert_pem: Some(bytes),
        })
    }

    fn build_agent(&self) -> Result<Option<ureq::Agent>, Error> {
        let Some(pem) = self.ca_cert_pem.as_deref() else {
            return Ok(None);
        };
        let mut certs = Vec::new();
        for item in ureq::tls::parse_pem(pem) {
            let item = item.map_err(|error| {
                Error::Transport(format!("invalid CA certificate PEM: {error}"))
            })?;
            if let ureq::tls::PemItem::Certificate(cert) = item {
                certs.push(cert);
            }
        }
        if certs.is_empty() {
            return Err(Error::Transport(
                "CA certificate PEM contains no CERTIFICATE blocks".to_owned(),
            ));
        }
        let tls = ureq::tls::TlsConfig::builder()
            .root_certs(ureq::tls::RootCerts::new_with_certs(&certs))
            .build();
        let agent: ureq::Agent = ureq::Agent::config_builder()
            .http_status_as_error(false)
            .timeout_connect(Some(Duration::from_secs(5)))
            .tls_config(tls)
            .build()
            .into();
        Ok(Some(agent))
    }
}

/// A blocking connection to sysml-grpc.
#[derive(Clone, Debug)]
pub struct Connection {
    pub(crate) inner: Arc<ConnectionInner>,
}

pub(crate) struct ConnectionInner {
    base_url: String,
    info: ServerInfo,
    private: Option<Arc<PrivateService>>,
    token: Option<String>,
    agent: std::panic::AssertUnwindSafe<Option<ureq::Agent>>,
    #[cfg(feature = "wasm")]
    wasm: std::panic::AssertUnwindSafe<Option<Arc<WasmSession>>>,
}

impl std::fmt::Debug for ConnectionInner {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ConnectionInner")
            .field("base_url", &self.base_url)
            .field("info", &self.info)
            .field("private", &self.private)
            .field("authenticated", &self.token.is_some())
            .finish_non_exhaustive()
    }
}

/// Names the bearer token every call carries when none is given to the connection.
pub const TOKEN_ENV: &str = "OPENSYSML_GRPC_TOKEN";

fn env_token() -> Option<String> {
    env::var(TOKEN_ENV)
        .ok()
        .filter(|token| !token.trim().is_empty())
}

impl Connection {
    /// Start or join the process-wide private sysml-grpc child; one that has exited, or
    /// that exits as it is joined, is replaced.
    pub fn private() -> Result<Self, Error> {
        Self::private_for_library(None)
    }

    /// Start or join a private sysml-grpc child with `--user-library-path <path>`, keyed
    /// separately in the private-service registry from the default child and other paths.
    pub fn private_with_user_library(path: impl AsRef<Path>) -> Result<Self, Error> {
        let normalized = normalize_library_path(path.as_ref());
        Self::private_for_library(Some(normalized))
    }

    fn private_for_library(user_library_path: Option<PathBuf>) -> Result<Self, Error> {
        let (service, joined) = Self::private_service(user_library_path.clone(), None)?;
        let base_url = format!("http://{}", service.address);
        let token = service.token.clone();
        match Self::from_target(base_url, Some(Arc::clone(&service)), token, None) {
            Err(Error::Transport(reason)) if joined => {
                if !service.exits_within(EXIT_REPORT_GRACE) {
                    return Err(Error::Transport(reason));
                }
                let (replacement, _) = Self::private_service(user_library_path, Some(&service))?;
                let replacement_url = format!("http://{}", replacement.address);
                let replacement_token = replacement.token.clone();
                Self::from_target(replacement_url, Some(replacement), replacement_token, None)
            }
            connection => connection,
        }
    }

    /// The registered private child for `user_library_path`, started when none runs; `dead` is
    /// one the caller has seen exit, never joined again. True means an existing child was joined.
    fn private_service(
        user_library_path: Option<PathBuf>,
        dead: Option<&Arc<PrivateService>>,
    ) -> Result<(Arc<PrivateService>, bool), Error> {
        let mut registry = private_services()
            .lock()
            .unwrap_or_else(PoisonError::into_inner);
        prune_private_services(&mut registry);
        let existing = registry
            .get(&user_library_path)
            .and_then(Weak::upgrade)
            .filter(|service| dead.is_none_or(|dead| !Arc::ptr_eq(service, dead)))
            .filter(|service| service.running());
        if let Some(existing) = existing {
            return Ok((existing, true));
        }
        let started = Arc::new(PrivateService::start(user_library_path.as_deref())?);
        registry.insert(user_library_path, Arc::downgrade(&started));
        Ok((started, false))
    }

    /// Connect to an explicitly managed external service over plaintext HTTP, carrying the
    /// bearer token `$OPENSYSML_GRPC_TOKEN` names if it names one.
    pub fn external(host: impl Into<String>, port: u16) -> Result<Self, Error> {
        let host = host.into();
        Self::from_target(
            format!("http://{}", format_target(&host, port)),
            None,
            env_token(),
            None,
        )
    }

    /// Connect to an external service over plaintext HTTP that requires a bearer token (one
    /// serving an address other machines reach); every call carries it as `Authorization: Bearer`.
    pub fn external_with_token(
        host: impl Into<String>,
        port: u16,
        token: impl Into<String>,
    ) -> Result<Self, Error> {
        let host = host.into();
        Self::from_target(
            format!("http://{}", format_target(&host, port)),
            None,
            Some(token.into()),
            None,
        )
    }

    /// Connect to an external service by URL (`http://host[:port]`, `https://host[:port]` or
    /// `host:port`), carrying `$OPENSYSML_GRPC_TOKEN` if set.
    pub fn external_url(url: impl AsRef<str>) -> Result<Self, Error> {
        let base_url = parse_service_url(url.as_ref())?;
        Self::from_target(base_url, None, env_token(), None)
    }

    /// Connect to an external service by URL with an explicit bearer token.
    pub fn external_url_with_token(
        url: impl AsRef<str>,
        token: impl Into<String>,
    ) -> Result<Self, Error> {
        let base_url = parse_service_url(url.as_ref())?;
        Self::from_target(base_url, None, Some(token.into()), None)
    }

    /// Connect to an external `https://` (or `http://`) service with explicit TLS options and
    /// an optional bearer token (falling back to `$OPENSYSML_GRPC_TOKEN` when `token` is `None`).
    pub fn external_url_with_tls(
        url: impl AsRef<str>,
        token: Option<&str>,
        tls: &TlsOptions,
    ) -> Result<Self, Error> {
        let base_url = parse_service_url(url.as_ref())?;
        let agent = tls.build_agent()?;
        let token = token.map(ToOwned::to_owned).or_else(env_token);
        Self::from_target(base_url, None, token, agent)
    }

    /// Connect via `$OPENSYSML_SERVICE` (`host:port`, `http://`, or `https://`), falling
    /// back to a private child when the variable is unset or empty.
    pub fn connect() -> Result<Self, Error> {
        match env::var("OPENSYSML_SERVICE") {
            Ok(target) if !target.trim().is_empty() => Self::external_url(&target),
            _ => Self::private(),
        }
    }

    /// Run `sysml-wasm` from `$OPENSYSML_WASM_WASIP1` with a 60s default per-call timeout.
    /// A timeout closes the session; use [`Self::wasm_with_options`] to raise or disable it.
    #[cfg(feature = "wasm")]
    pub fn wasm() -> Result<Self, Error> {
        Self::wasm_with_options(WasmOptions::default())
    }

    /// Run `sysml-wasm` from `$OPENSYSML_WASM_WASIP1` with explicit [`WasmOptions`].
    /// A timeout returns [`Status::DeadlineExceeded`] and closes the session.
    #[cfg(feature = "wasm")]
    pub fn wasm_with_options(options: WasmOptions) -> Result<Self, Error> {
        let path = env::var_os(WASM_ENV)
            .filter(|value| !value.is_empty())
            .ok_or_else(|| {
                Error::ServiceStart(format!(
                    "{WASM_ENV} is not set; point it at bin/wasm/wasip1/sysml-wasm.wasm (make build-wasm-wasip1) or pass a path to Connection::wasm_from_file"
                ))
            })?;
        Self::wasm_from_file_with_options(PathBuf::from(path), options)
    }

    /// Run `sysml-wasm` at `path` in-process with a 60s default per-call timeout.
    /// A timeout closes the session; use [`Self::wasm_from_file_with_options`] to configure it.
    #[cfg(feature = "wasm")]
    pub fn wasm_from_file(path: impl AsRef<Path>) -> Result<Self, Error> {
        Self::wasm_from_file_with_options(path, WasmOptions::default())
    }

    /// Run `sysml-wasm` at `path` in-process with explicit [`WasmOptions`].
    /// A timeout returns [`Status::DeadlineExceeded`] and closes the session.
    #[cfg(feature = "wasm")]
    pub fn wasm_from_file_with_options(
        path: impl AsRef<Path>,
        options: WasmOptions,
    ) -> Result<Self, Error> {
        let session = Arc::new(WasmSession::from_file(path.as_ref(), options)?);
        Self::from_wasm_session(session)
    }

    /// Run `sysml-wasm` from `bytes` in-process with a 60s default per-call timeout.
    /// A timeout closes the session; use [`Self::wasm_from_bytes_with_options`] to configure it.
    #[cfg(feature = "wasm")]
    pub fn wasm_from_bytes(bytes: &[u8]) -> Result<Self, Error> {
        Self::wasm_from_bytes_with_options(bytes, WasmOptions::default())
    }

    /// Run `sysml-wasm` from `bytes` in-process with explicit [`WasmOptions`].
    /// A timeout returns [`Status::DeadlineExceeded`] and closes the session.
    #[cfg(feature = "wasm")]
    pub fn wasm_from_bytes_with_options(bytes: &[u8], options: WasmOptions) -> Result<Self, Error> {
        let session = Arc::new(WasmSession::from_bytes(bytes, options)?);
        Self::from_wasm_session(session)
    }

    #[cfg(feature = "wasm")]
    fn from_wasm_session(session: Arc<WasmSession>) -> Result<Self, Error> {
        let info_wire: wire::ServerInfoResponse =
            session.call("GetServerInfo", wire::ServerInfoRequest {})?;
        let info = ServerInfo::from_wire(info_wire);
        session.set_supports_run_lint_options(info.capabilities.has("run_lint_options"));
        Ok(Self {
            inner: Arc::new(ConnectionInner {
                base_url: "wasm://in-process".to_owned(),
                info,
                private: None,
                token: None,
                agent: std::panic::AssertUnwindSafe(None),
                wasm: std::panic::AssertUnwindSafe(Some(session)),
            }),
        })
    }

    fn from_target(
        base_url: String,
        private: Option<Arc<PrivateService>>,
        token: Option<String>,
        agent: Option<ureq::Agent>,
    ) -> Result<Self, Error> {
        let info_wire = Self::rpc_raw_at(
            agent.as_ref().unwrap_or_else(|| http_agent()),
            &base_url,
            token.as_deref(),
            "GetServerInfo",
            wire::ServerInfoRequest {},
        )?;
        let info = ServerInfo::from_wire(info_wire);
        if let Some(expected) = binary::env_release_version() {
            Self::check_target_version(private.is_some(), &base_url, &info.version, &expected)?;
        }
        Ok(Self {
            inner: Arc::new(ConnectionInner {
                base_url,
                info,
                private,
                token,
                agent: std::panic::AssertUnwindSafe(agent),
                #[cfg(feature = "wasm")]
                wasm: std::panic::AssertUnwindSafe(None),
            }),
        })
    }

    fn check_target_version(
        is_private: bool,
        address: &str,
        service_version: &str,
        expected_version: &str,
    ) -> Result<(), Error> {
        if is_private {
            return Ok(());
        }
        Self::check_expected_version(address, service_version, expected_version)
    }

    fn check_expected_version(
        address: &str,
        service_version: &str,
        expected_version: &str,
    ) -> Result<(), Error> {
        let expected = expected_version.trim();
        if expected.is_empty() || expected.eq_ignore_ascii_case("latest") {
            return Ok(());
        }
        let actual = service_version.trim();
        let norm_expected = expected.strip_prefix('v').unwrap_or(expected);
        let norm_actual = actual.strip_prefix('v').unwrap_or(actual);
        if norm_actual != norm_expected {
            return Err(Error::StaleService {
                address: address.to_owned(),
                service_version: actual.to_owned(),
                expected_version: expected.to_owned(),
            });
        }
        Ok(())
    }

    /// The service handshake received at connection time.
    pub fn server_info(&self) -> &ServerInfo {
        &self.inner.info
    }

    /// The capabilities advertised by the service.
    pub fn capabilities(&self) -> &Capabilities {
        &self.inner.info.capabilities
    }

    /// Parse a file.
    pub fn parse_file(
        &self,
        path: impl AsRef<Path>,
        options: &ParseOptions,
    ) -> Result<Model, Error> {
        if options.strict_conformance {
            self.capabilities()
                .require("strict_conformance", upgrade_remedy("strict_conformance"))?;
        }
        if is_graph_path(path.as_ref()) {
            self.capabilities().require(
                CAPABILITY_PARSE_GRAPH_FORMATS,
                upgrade_remedy(CAPABILITY_PARSE_GRAPH_FORMATS),
            )?;
        }
        let request = wire::ParseFileRequest {
            strict_conformance: options.strict_conformance,
            source: Some(wire::parse_file_request::Source::FilePath(
                path.as_ref().to_string_lossy().into_owned(),
            )),
            ..Default::default()
        };
        let response: wire::ParseFileResponse = self.rpc("ParseFile", request)?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error));
        }
        Model::from_wire(response, Some(path.as_ref().to_path_buf()), self.clone())
    }

    /// Parse inline content.
    pub fn parse_content(&self, content: &str, options: &ParseOptions) -> Result<Model, Error> {
        if options.strict_conformance {
            self.capabilities()
                .require("strict_conformance", upgrade_remedy("strict_conformance"))?;
        }
        // An empty language is SysML to every service, including one without `inline_language`.
        let language = match options.language {
            Language::Sysml => "",
            named => {
                self.capabilities()
                    .require("inline_language", upgrade_remedy("inline_language"))?;
                if named.is_graph() {
                    self.capabilities().require(
                        CAPABILITY_PARSE_GRAPH_FORMATS,
                        upgrade_remedy(CAPABILITY_PARSE_GRAPH_FORMATS),
                    )?;
                }
                named.as_str()
            }
        };
        let request = wire::ParseFileRequest {
            language: language.to_owned(),
            strict_conformance: options.strict_conformance,
            source: Some(wire::parse_file_request::Source::Content(
                content.to_owned(),
            )),
            ..Default::default()
        };
        let response: wire::ParseFileResponse = self.rpc("ParseFile", request)?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error));
        }
        Model::from_wire(response, None, self.clone())
    }

    /// Retrieve diagnostics for a model cached by the service.
    pub fn diagnostics(&self, model_hash: &str) -> Result<Vec<crate::Diagnostic>, Error> {
        self.diagnostics_with_lints(model_hash, &[], &[])
    }

    /// Retrieve diagnostics under a lint selection: the lints `disabled` left out and the
    /// opt-in lints `enabled` kept, as `sysml -disable-lint`/`-enable-lint` select them.
    pub fn diagnostics_with_lints(
        &self,
        model_hash: &str,
        disabled: &[&str],
        enabled: &[&str],
    ) -> Result<Vec<crate::Diagnostic>, Error> {
        let response: wire::DiagnosticsResponse = self.rpc(
            "GetDiagnostics",
            wire::DiagnosticsRequest {
                model_hash: model_hash.to_owned(),
                disable_lint: disabled.iter().map(|c| (*c).to_owned()).collect(),
                enable_lint: enabled.iter().map(|c| (*c).to_owned()).collect(),
                user_library: false,
                strict_conformance: false,
            },
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error));
        }
        Ok(response
            .diagnostics
            .into_iter()
            .map(crate::Diagnostic::from)
            .collect())
    }

    /// Retrieve diagnostics for the service's configured user library (requires the
    /// `user_library` capability and `ServerInfo::user_library_configured`).
    pub fn user_library_diagnostics(
        &self,
        strict_conformance: bool,
    ) -> Result<Vec<crate::Diagnostic>, Error> {
        self.capabilities().require(
            CAPABILITY_USER_LIBRARY,
            upgrade_remedy(CAPABILITY_USER_LIBRARY),
        )?;
        if strict_conformance {
            self.capabilities().require(
                CAPABILITY_STRICT_CONFORMANCE,
                upgrade_remedy(CAPABILITY_STRICT_CONFORMANCE),
            )?;
        }
        if !self.server_info().user_library_configured {
            return Err(Error::InvalidRequest(
                "the connected sysml-grpc service has no configured user library".to_owned(),
            ));
        }
        let response: wire::DiagnosticsResponse = self.gated_rpc(
            "GetDiagnostics",
            wire::DiagnosticsRequest {
                model_hash: String::new(),
                disable_lint: Vec::new(),
                enable_lint: Vec::new(),
                user_library: true,
                strict_conformance,
            },
            &[CAPABILITY_USER_LIBRARY],
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error));
        }
        Ok(response
            .diagnostics
            .into_iter()
            .map(crate::Diagnostic::from)
            .collect())
    }

    /// Create a handle for a hash obtained elsewhere; the service decides whether it remains cached.
    pub fn model_by_hash(&self, hash: &str) -> Model {
        Model::from_hash(hash, self.clone())
    }

    /// Return the process identifier of the private child, for diagnostics only.
    pub fn private_service_pid(&self) -> Option<u32> {
        self.inner.private.as_ref().map(|service| service.pid())
    }

    /// Call one method of the service with [`crate::wire`] messages: the protocol layer, for
    /// methods the ergonomic surface does not wrap. In-band `error` fields are left to the caller.
    pub fn call<T, R>(&self, method: &str, request: T) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        self.rpc(method, request)
    }

    /// The kind a request states: none to a service without `symbol_lookup_kind`, which
    /// reads the string as either.
    pub(crate) fn lookup_kind(&self, lookup: Lookup) -> i32 {
        if self
            .capabilities()
            .has(crate::capabilities::CAPABILITY_SYMBOL_LOOKUP_KIND)
        {
            lookup.wire() as i32
        } else {
            wire::LookupKind::Unspecified as i32
        }
    }

    pub(crate) fn get_symbol(
        &self,
        model_hash: &str,
        symbol_id: &str,
        options: &SymbolOptions,
    ) -> Result<Symbol, Error> {
        if options.include_library_members {
            self.capabilities().require(
                CAPABILITY_SYMBOL_MEMBERS,
                upgrade_remedy(CAPABILITY_SYMBOL_MEMBERS),
            )?;
        }
        if !options.member_of.is_empty() {
            self.capabilities().require(
                CAPABILITY_SYMBOL_MEMBER_DIRECTION,
                upgrade_remedy(CAPABILITY_SYMBOL_MEMBER_DIRECTION),
            )?;
        }
        if !options.properties.is_empty() || options.include_implied || options.all_supertypes {
            self.capabilities().require(
                CAPABILITY_SYMBOL_DERIVED_READS,
                upgrade_remedy(CAPABILITY_SYMBOL_DERIVED_READS),
            )?;
        }
        if !options.properties.is_empty() && options.include_implied {
            self.capabilities().require(
                CAPABILITY_ELEMENT_PROPERTIES_IMPLIED,
                upgrade_remedy(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED),
            )?;
        }
        let response: wire::SymbolResponse = self.rpc(
            "GetSymbol",
            wire::GetSymbolRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: symbol_id.to_owned(),
                include_library_members: options.include_library_members,
                // The legacy form of a stated kind, which is all an older service reads.
                resolve_name: match options.lookup {
                    Lookup::Either => !options.by_reported_id,
                    Lookup::QualifiedName => true,
                    Lookup::ElementId => false,
                } && self
                    .capabilities()
                    .has(crate::capabilities::CAPABILITY_SYMBOL_NAME_RESOLUTION),
                lookup: self.lookup_kind(options.lookup),
                member_of: options.member_of.clone(),
                properties: options.properties.clone(),
                include_implied: options.include_implied,
                all_supertypes: options.all_supertypes,
            },
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error));
        }
        let symbol = response
            .symbol
            .ok_or_else(|| Error::Decode("symbol response has no symbol".to_owned()))?;
        Ok(
            Symbol::new(symbol, self.inner.clone(), model_hash.to_owned())
                .with_excluded_documents(response.excluded_documents),
        )
    }

    pub(crate) fn evaluate(
        &self,
        model_hash: &str,
        expression: &str,
        options: &EvalOptions,
    ) -> Result<Evaluation, Error> {
        if options.subject.is_some() {
            self.capabilities()
                .require("evaluate_subject", upgrade_remedy("evaluate_subject"))?;
        }
        let unit_system = options.unit_system.as_deref().unwrap_or_default();
        if !unit_system.is_empty() {
            self.capabilities()
                .require("unit_system", upgrade_remedy("unit_system"))?;
        }
        let response: wire::EvaluateResponse = self.rpc(
            "Evaluate",
            wire::EvaluateRequest {
                model_hash: model_hash.to_owned(),
                expression: expression.to_owned(),
                context_symbol_id: options.context.clone().unwrap_or_default(),
                subject_symbol_id: options.subject.clone().unwrap_or_default(),
                unit_system: unit_system.to_owned(),
            },
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error.clone()));
        }
        let result_wire = response
            .result
            .clone()
            .ok_or_else(|| Error::Decode("evaluate response has no result".to_owned()))?;
        let result = crate::domain::value_from_wire(result_wire)?;
        Ok(Evaluation::new(result, response))
    }

    pub(crate) fn instantiate(
        &self,
        model_hash: &str,
        symbol_id: &str,
    ) -> Result<Instantiation, Error> {
        self.capabilities().require(
            CAPABILITY_FEATURE_VALUES,
            upgrade_remedy(CAPABILITY_FEATURE_VALUES),
        )?;
        let response: wire::InstantiateResponse = self.rpc(
            "Instantiate",
            wire::InstantiateRequest {
                model_hash: model_hash.to_owned(),
                symbol_id: symbol_id.to_owned(),
            },
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error.clone()));
        }
        Instantiation::from_wire(
            response,
            self.capabilities().has(CAPABILITY_GRAPH_CUTOFF_WARNINGS),
        )
    }

    /// Fetch one held object of `model_hash` by id or by path, together with the graph below it.
    pub fn get_instance(
        &self,
        model_hash: &str,
        object: &ObjectRef,
    ) -> Result<Instantiation, Error> {
        self.capabilities().require(
            CAPABILITY_INSTANCE_FETCH,
            upgrade_remedy(CAPABILITY_INSTANCE_FETCH),
        )?;
        let response: wire::GetInstanceResponse = self.gated_rpc(
            "GetInstance",
            wire::GetInstanceRequest {
                model_hash: model_hash.to_owned(),
                object: Some(wire::DocumentObject {
                    instance_id: object.id,
                    path: object.path.clone(),
                    element: None,
                    generation: object.generation,
                }),
            },
            &[CAPABILITY_INSTANCE_FETCH],
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error.clone()));
        }
        Instantiation::from_get_instance_wire(
            response,
            self.capabilities().has(CAPABILITY_GRAPH_CUTOFF_WARNINGS),
        )
    }

    /// List every root-relative usage path that reaches `object` in `model_hash`.
    pub fn instance_paths(
        &self,
        model_hash: &str,
        object: &ObjectRef,
    ) -> Result<InstancePaths, Error> {
        self.capabilities().require(
            CAPABILITY_INSTANCE_PATHS,
            upgrade_remedy(CAPABILITY_INSTANCE_PATHS),
        )?;
        let response: wire::InstancePathsResponse = self.gated_rpc(
            "InstancePaths",
            wire::InstancePathsRequest {
                model_hash: model_hash.to_owned(),
                object: Some(wire::DocumentObject {
                    instance_id: object.id,
                    path: object.path.clone(),
                    element: None,
                    generation: object.generation,
                }),
            },
            &[CAPABILITY_INSTANCE_PATHS],
        )?;
        if !response.error.is_empty() {
            return Err(Error::Model(response.error.clone()));
        }
        Ok(InstancePaths::from_wire(response))
    }

    /// Apply wire edit operations to a loaded model, as an [`crate::Editor`] collects them.
    ///
    /// Each capability an operation needs is required before anything is sent; a service
    /// refusal of the edit is [`Error::Edit`].
    pub fn apply_edits(
        &self,
        model_hash: &str,
        document: &str,
        operations: Vec<wire::EditOperation>,
    ) -> Result<EditResult, Error> {
        let mut reader = EditCapabilities::new(self.capabilities())?;
        for operation in &operations {
            reader.read(operation)?;
        }
        let mut requested = reader.finish()?;
        if !document.is_empty() {
            self.capabilities().require(
                CAPABILITY_EDIT_DOCUMENTS,
                upgrade_remedy(CAPABILITY_EDIT_DOCUMENTS),
            )?;
            requested.push(CAPABILITY_EDIT_DOCUMENTS);
        }
        let request = wire::ApplyEditsRequest {
            model_hash: model_hash.to_owned(),
            operations,
            document: document.to_owned(),
            accept_documents: true,
        };
        let response = self.gated_rpc("ApplyEdits", request, &requested)?;
        edit_result_of(response, self.capabilities().has(CAPABILITY_EDIT_DOCUMENTS))
    }

    /// Call `method`, reading a remote `UNIMPLEMENTED` refusal as the first of `capabilities`
    /// it names while preserving local WASM field refusals as `Error::Service(Unimplemented)`.
    pub(crate) fn gated_rpc<T, R>(
        &self,
        method: &str,
        request: T,
        capabilities: &[&str],
    ) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        #[cfg(feature = "wasm")]
        let result = if let Some(session) = self.inner.wasm.0.as_ref() {
            match session.call_checked(method, request) {
                Ok(resp) => Ok(resp),
                Err(WasmCallError::LocalRefusal(err)) => return Err(err),
                Err(WasmCallError::Other(err)) => Err(err),
            }
        } else {
            Self::rpc_raw_at(
                self.inner.agent.0.as_ref().unwrap_or_else(|| http_agent()),
                &self.inner.base_url,
                self.inner.token.as_deref(),
                method,
                request,
            )
        };
        #[cfg(not(feature = "wasm"))]
        let result = self.rpc(method, request);
        match result {
            Err(Error::Service {
                status: Status::Unimplemented,
                message,
            }) if !capabilities.is_empty() => {
                let capability = capabilities
                    .iter()
                    .find(|name| message.contains(**name))
                    .unwrap_or(&capabilities[0]);
                Err(Error::MissingCapability {
                    capability: (*capability).to_owned(),
                    remedy: upgrade_remedy(capability),
                })
            }
            other => other,
        }
    }

    /// Call `method`, keeping any `QueryResultView` error detail on refusal.
    pub(crate) fn gated_rpc_view<T, R>(
        &self,
        method: &str,
        request: T,
        capabilities: &[&str],
    ) -> Result<R, crate::error::QueryViewError>
    where
        T: Message,
        R: Message + Default,
    {
        match Self::rpc_raw_at_view(
            self.inner.agent.0.as_ref().unwrap_or_else(|| http_agent()),
            &self.inner.base_url,
            self.inner.token.as_deref(),
            method,
            request,
        ) {
            Err(crate::error::QueryViewError {
                error:
                    Error::Service {
                        status: Status::Unimplemented,
                        message,
                    },
                result_view,
            }) if !capabilities.is_empty() => {
                let capability = capabilities
                    .iter()
                    .find(|name| message.contains(**name))
                    .unwrap_or(&capabilities[0]);
                Err(crate::error::QueryViewError {
                    error: Error::MissingCapability {
                        capability: (*capability).to_owned(),
                        remedy: upgrade_remedy(capability),
                    },
                    result_view,
                })
            }
            other => other,
        }
    }

    pub(crate) fn rpc<T, R>(&self, method: &str, request: T) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        #[cfg(feature = "wasm")]
        if let Some(session) = self.inner.wasm.0.as_ref() {
            return session.call(method, request);
        }
        Self::rpc_raw_at(
            self.inner.agent.0.as_ref().unwrap_or_else(|| http_agent()),
            &self.inner.base_url,
            self.inner.token.as_deref(),
            method,
            request,
        )
    }

    fn rpc_raw_at<T, R>(
        agent: &ureq::Agent,
        base_url: &str,
        token: Option<&str>,
        method: &str,
        request: T,
    ) -> Result<R, Error>
    where
        T: Message,
        R: Message + Default,
    {
        Self::rpc_raw_at_view(agent, base_url, token, method, request)
            .map_err(crate::error::QueryViewError::into_error)
    }

    fn rpc_raw_at_view<T, R>(
        agent: &ureq::Agent,
        base_url: &str,
        token: Option<&str>,
        method: &str,
        request: T,
    ) -> Result<R, crate::error::QueryViewError>
    where
        T: Message,
        R: Message + Default,
    {
        let body = request.encode_to_vec();
        let url = format!("{base_url}/sysml.SysMLService/{method}");
        let mut post = agent
            .post(&url)
            .header("Content-Type", "application/proto")
            .header("Connect-Protocol-Version", "1");
        if let Some(token) = token {
            post = post.header("Authorization", &format!("Bearer {token}"));
        }
        let response = post
            .send(body)
            .map_err(|error| Error::Transport(error.to_string()))?;
        let status = response.status();
        let bytes = response
            .into_body()
            .into_with_config()
            .limit(RESPONSE_LIMIT)
            .read_to_vec()
            .map_err(|error| match error {
                ureq::Error::BodyExceedsLimit(limit) => Error::Transport(format!(
                    "the {method} response is larger than the {limit} bytes this client buffers"
                )),
                error => Error::Transport(error.to_string()),
            })?;
        if !status.is_success() {
            return Err(connect_error_detail(status.as_u16(), &bytes));
        }
        R::decode(bytes.as_slice()).map_err(|error| Error::Decode(error.to_string()).into())
    }
}

#[derive(serde::Deserialize)]
struct ConnectErrorDetail {
    #[serde(rename = "type")]
    r#type: Option<String>,
    value: Option<String>,
}

#[cfg(test)]
fn connect_error(status: u16, bytes: &[u8]) -> Error {
    connect_error_detail(status, bytes).into_error()
}

fn connect_error_detail(status: u16, bytes: &[u8]) -> crate::error::QueryViewError {
    #[derive(serde::Deserialize)]
    struct ConnectError {
        code: Option<String>,
        message: Option<String>,
        details: Option<Vec<ConnectErrorDetail>>,
    }
    let parsed = serde_json::from_slice::<ConnectError>(bytes).ok();
    let code = parsed
        .as_ref()
        .and_then(|item| item.code.as_deref())
        .map(ToOwned::to_owned);
    let result_view = parsed
        .as_ref()
        .and_then(|item| item.details.as_deref())
        .and_then(extract_query_result_view);
    let message = parsed
        .and_then(|item| item.message)
        .filter(|item| !item.is_empty())
        .unwrap_or_else(|| String::from_utf8_lossy(bytes).into_owned());
    let status = match code.as_deref() {
        Some(code) => Status::from_connect_code(code),
        None => match status {
            400 => Status::InvalidArgument,
            401 => Status::Unauthenticated,
            403 => Status::PermissionDenied,
            404 => Status::NotFound,
            408 => Status::DeadlineExceeded,
            409 => Status::Aborted,
            429 => Status::ResourceExhausted,
            500 => Status::Internal,
            501 => Status::Unimplemented,
            503 => Status::Unavailable,
            _ => Status::Unknown,
        },
    };
    crate::error::QueryViewError {
        error: Error::Service { status, message },
        result_view,
    }
}

fn extract_query_result_view(details: &[ConnectErrorDetail]) -> Option<String> {
    for detail in details {
        let type_name = detail.r#type.as_deref().unwrap_or_default();
        let type_name = type_name.rsplit('/').next().unwrap_or(type_name);
        if type_name != "sysml.QueryResultView" {
            continue;
        }
        let encoded = detail.value.as_deref()?;
        let decoded = decode_base64(encoded)?;
        let view = wire::QueryResultView::decode(decoded.as_slice()).ok()?;
        if !view.text.is_empty() {
            return Some(view.text);
        }
    }
    None
}

fn decode_base64(input: &str) -> Option<Vec<u8>> {
    let mut out = Vec::with_capacity(input.len() * 3 / 4);
    let mut buf: u32 = 0;
    let mut bits: u8 = 0;
    for byte in input.bytes() {
        if byte == b'=' || byte.is_ascii_whitespace() {
            continue;
        }
        let val = match byte {
            b'A'..=b'Z' => byte - b'A',
            b'a'..=b'z' => byte - b'a' + 26,
            b'0'..=b'9' => byte - b'0' + 52,
            b'+' | b'-' => 62,
            b'/' | b'_' => 63,
            _ => return None,
        };
        buf = (buf << 6) | u32::from(val);
        bits += 6;
        if bits >= 8 {
            bits -= 8;
            out.push((buf >> bits) as u8);
            buf &= (1 << bits) - 1;
        }
    }
    Some(out)
}

fn normalize_library_path(path: &Path) -> PathBuf {
    std::fs::canonicalize(path).unwrap_or_else(|_| path.to_path_buf())
}

fn format_target(host: &str, port: u16) -> String {
    if host.contains(':') && !host.starts_with('[') {
        format!("[{host}]:{port}")
    } else {
        format!("{host}:{port}")
    }
}

fn parse_service_url(target: &str) -> Result<String, Error> {
    let written = target;
    let target = target.trim();
    let (scheme, rest, explicit_scheme) = match target.split_once("://") {
        Some(("http", rest)) => ("http", rest.trim_end_matches('/'), true),
        Some(("https", rest)) => ("https", rest.trim_end_matches('/'), true),
        Some((scheme, _)) => {
            return Err(Error::Transport(format!(
                "service address {written:?} names the {scheme:?} scheme; expected http or https"
            )))
        }
        None => ("http", target.trim_end_matches('/'), false),
    };
    if rest.is_empty() {
        return Err(Error::Transport(format!(
            "invalid service address {written:?}"
        )));
    }
    if rest.contains('/') {
        return Err(Error::Transport(format!(
            "service address {written:?} names a path; a sysml-grpc address is [http(s)://]host[:port]"
        )));
    }
    if let Some(after_bracket) = rest.strip_prefix('[') {
        let Some(end) = after_bracket.find(']') else {
            return Err(Error::Transport(format!(
                "invalid service address {written:?}"
            )));
        };
        let host = &after_bracket[..end];
        let tail = &after_bracket[end + 1..];
        if tail.is_empty() {
            if !explicit_scheme {
                return Err(Error::Transport(format!(
                    "invalid service address {written:?}"
                )));
            }
            return Ok(format!("{scheme}://[{host}]"));
        }
        let port: u16 = tail
            .strip_prefix(':')
            .and_then(|value| value.parse().ok())
            .ok_or_else(|| Error::Transport(format!("invalid service address {written:?}")))?;
        return Ok(format!("{scheme}://[{host}]:{port}"));
    }
    // An unbracketed IPv6 address has colons of its own, so its last one names
    // no port: reading one would connect somewhere nobody asked for.
    if rest.matches(':').count() > 1 {
        return Err(Error::Transport(format!(
            "service address {written:?} names no port; write an IPv6 address bracketed, as [{rest}]:PORT"
        )));
    }
    match rest.rsplit_once(':') {
        Some((host, port)) => {
            if host.is_empty() {
                return Err(Error::Transport(format!(
                    "invalid service address {written:?}"
                )));
            }
            let port: u16 = port
                .parse()
                .map_err(|_| Error::Transport(format!("invalid service port in {written:?}")))?;
            Ok(format!("{scheme}://{host}:{port}"))
        }
        None => {
            if !explicit_scheme {
                return Err(Error::Transport(format!(
                    "service address must be host:port, got {written:?}"
                )));
            }
            Ok(format!("{scheme}://{rest}"))
        }
    }
}

struct PrivateService {
    process: Mutex<Child>,
    stdin: Mutex<Option<ChildStdin>>,
    address: String,
    token: Option<String>,
}

impl std::fmt::Debug for PrivateService {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("PrivateService")
            .field("address", &self.address)
            .field("authenticated", &self.token.is_some())
            .finish_non_exhaustive()
    }
}

fn generate_private_token() -> Result<String, Error> {
    let mut bytes = [0u8; 32];
    getrandom::getrandom(&mut bytes)
        .map_err(|error| Error::ServiceStart(format!("generating private token: {error}")))?;
    let mut hex = String::with_capacity(bytes.len() * 2);
    for byte in bytes {
        use std::fmt::Write as _;
        let _ = write!(hex, "{byte:02x}");
    }
    Ok(hex)
}

impl PrivateService {
    fn start(user_library_path: Option<&Path>) -> Result<Self, Error> {
        let binary = resolve_binary()?;
        let mut command = Command::new(&binary);
        command.args([
            "-port",
            "0",
            "-health-port",
            "0",
            "-report-address",
            "-exit-with-parent",
        ]);
        let token = if let Some(path) = user_library_path {
            let generated = generate_private_token()?;
            command.arg("-user-library-path").arg(path);
            command.env_remove("OPENSYSML_USER_LIBRARY_PATH");
            // Require a per-child bearer token so other local OS users cannot read the library.
            command.env(TOKEN_ENV, &generated);
            Some(generated)
        } else {
            // The child serves loopback without the caller's remote-service token.
            command.env_remove(TOKEN_ENV);
            None
        };
        command
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped());
        #[cfg(unix)]
        {
            use std::os::unix::process::CommandExt;
            command.process_group(0);
        }
        let mut process = command
            .spawn()
            .map_err(|error| Error::ServiceStart(format!("{}: {error}", binary.display())))?;
        let stdin = process.stdin.take();
        let stdout = process
            .stdout
            .take()
            .ok_or_else(|| Error::ServiceStart("service stdout was not piped".to_owned()))?;
        let stderr = process
            .stderr
            .take()
            .ok_or_else(|| Error::ServiceStart("service stderr was not piped".to_owned()))?;
        let tail = Arc::new(Mutex::new(VecDeque::with_capacity(STDERR_LINES_KEPT)));
        let tail_reader = Arc::clone(&tail);
        thread::spawn(move || {
            for line in BufReader::new(stderr).lines().map_while(Result::ok) {
                let mut tail = tail_reader.lock().unwrap_or_else(PoisonError::into_inner);
                if tail.len() == STDERR_LINES_KEPT {
                    tail.pop_front();
                }
                tail.push_back(line);
            }
        });
        let (address_sender, address_receiver) = std::sync::mpsc::channel();
        thread::spawn(move || {
            let mut reader = BufReader::new(stdout);
            let mut line = String::new();
            let result = reader
                .read_line(&mut line)
                .ok()
                .filter(|count| *count > 0)
                .map(|_| line.trim().to_owned());
            let _ = address_sender.send(result);
            let mut discarded = Vec::new();
            let _ = reader.read_to_end(&mut discarded);
        });
        let timeout = if user_library_path.is_some() {
            USER_LIBRARY_START_TIMEOUT
        } else {
            START_TIMEOUT
        };
        let address = match address_receiver.recv_timeout(timeout) {
            Ok(Some(address)) if !address.is_empty() => address,
            Ok(_) => {
                drop(stdin);
                let message = match terminate_process(&mut process, STOP_TIMEOUT) {
                    Ending::Own(status) => {
                        format!("{} without serving an address", describe_exit(status))
                    }
                    Ending::Killed => format!(
                        "closed stdout without serving an address and was still running {}s later, so it was killed",
                        STOP_TIMEOUT.as_secs()
                    ),
                };
                return Err(Error::ServiceStart(format!(
                    "{message}; {}",
                    stderr_tail(&tail)
                )));
            }
            Err(_) => {
                drop(stdin);
                let message = match terminate_process(&mut process, Duration::ZERO) {
                    Ending::Own(status) => format!(
                        "did not report a listening address within 2.5s and had {}",
                        describe_exit(status)
                    ),
                    Ending::Killed => {
                        "did not report a listening address within 2.5s, so it was killed"
                            .to_owned()
                    }
                };
                return Err(Error::ServiceStart(format!(
                    "{message}; {}",
                    stderr_tail(&tail)
                )));
            }
        };
        Ok(Self {
            process: Mutex::new(process),
            stdin: Mutex::new(stdin),
            address,
            token,
        })
    }

    fn pid(&self) -> u32 {
        self.process
            .lock()
            .unwrap_or_else(PoisonError::into_inner)
            .id()
    }

    fn running(&self) -> bool {
        matches!(
            self.process
                .lock()
                .unwrap_or_else(PoisonError::into_inner)
                .try_wait(),
            Ok(None)
        )
    }

    /// Whether the child's exit becomes reportable within `grace`.
    fn exits_within(&self, grace: Duration) -> bool {
        let deadline = Instant::now() + grace;
        loop {
            if !self.running() {
                return true;
            }
            if Instant::now() >= deadline {
                return false;
            }
            thread::sleep(Duration::from_millis(5));
        }
    }
}

impl Drop for PrivateService {
    fn drop(&mut self) {
        if let Ok(mut stdin) = self.stdin.lock() {
            stdin.take();
        }
        if let Ok(mut process) = self.process.lock() {
            terminate_process(&mut process, Duration::from_secs(2));
        }
    }
}

fn stderr_tail(tail: &Arc<Mutex<VecDeque<String>>>) -> String {
    let lines = tail.lock().unwrap_or_else(PoisonError::into_inner);
    if lines.is_empty() {
        "stderr was empty".to_owned()
    } else {
        format!(
            "stderr tail: {}",
            lines.iter().cloned().collect::<Vec<_>>().join(" | ")
        )
    }
}

/// How a child the connection gave up on ended.
enum Ending {
    /// It ended on its own, with this status.
    Own(ExitStatus),
    /// It was still running when its grace ran out, so it was killed.
    Killed,
}

/// Waits up to `grace` for the process to exit on its own, then kills it,
/// and reports which of the two happened.
fn terminate_process(process: &mut Child, grace: Duration) -> Ending {
    let deadline = Instant::now() + grace;
    loop {
        if let Ok(Some(status)) = process.try_wait() {
            return Ending::Own(status);
        }
        let now = Instant::now();
        if now >= deadline {
            break;
        }
        thread::sleep((deadline - now).min(Duration::from_millis(10)));
    }
    let _ = process.kill();
    // A child that ended between the last poll and the kill keeps its own
    // status: the kill signal reaches a zombie and changes nothing.
    match process.wait() {
        Ok(status) if !ended_by_kill(status) => Ending::Own(status),
        _ => Ending::Killed,
    }
}

/// Whether `status` is the one `Child::kill` leaves behind.
#[cfg(unix)]
fn ended_by_kill(status: ExitStatus) -> bool {
    use std::os::unix::process::ExitStatusExt;
    const SIGKILL: i32 = 9;
    status.signal() == Some(SIGKILL)
}

/// Whether `status` is the one `Child::kill` leaves behind: TerminateProcess
/// ends the child with exit code 1.
#[cfg(not(unix))]
fn ended_by_kill(status: ExitStatus) -> bool {
    status.code() == Some(1)
}

/// The exit a child chose for itself, or the signal that ended it.
fn describe_exit(status: ExitStatus) -> String {
    match status.code() {
        Some(code) => format!("exited with code {code}"),
        None => format!("ended with {status}"),
    }
}

/// Resolve the service binary: explicit path, matching cache, download, then `$PATH`.
fn resolve_binary() -> Result<PathBuf, Error> {
    if let Ok(path) = env::var("OPENSYSML_GRPC_BINARY") {
        let candidate = PathBuf::from(path);
        if candidate.is_file() {
            return Ok(candidate);
        }
    }

    let explicit_version = binary::env_release_version();
    let implicit_version = format!("v{}", env!("CARGO_PKG_VERSION"));
    let version = explicit_version.as_deref().unwrap_or(&implicit_version);

    if explicit_version.is_some() {
        return binary::Downloader::from_env()?.ensure_binary(Some(version));
    }

    let result = binary::Downloader::from_env()
        .and_then(|downloader| downloader.ensure_implicit_binary(version));
    match result {
        Ok(path) => Ok(path),
        Err(error) if is_availability_failure(&error) => {
            if let Some(path) = binary_on_path() {
                eprintln!(
                    "opensysml: warning: could not download sysml-grpc release {version} \
                     ({error}); using {} from $PATH",
                    path.display(),
                );
                return Ok(path);
            }
            let detail = error.to_string();
            let unreleased = if detail.contains("404") {
                " This may be an unreleased checkout."
            } else {
                ""
            };
            Err(Error::BinaryDownload(format!(
                "could not download sysml-grpc release {version}: {detail}.{unreleased} \
                 Install sysml-grpc on $PATH, set $OPENSYSML_GRPC_BINARY, or choose another \
                 release with $OPENSYSML_GRPC_VERSION."
            )))
        }
        Err(error) => Err(error),
    }
}

fn is_availability_failure(error: &Error) -> bool {
    matches!(
        error,
        Error::BinaryDownload(_) | Error::UnpinnedRelease(_) | Error::UnsupportedPlatform { .. }
    )
}

fn binary_on_path() -> Option<PathBuf> {
    if let Some(path) = env::var_os("PATH") {
        for directory in env::split_paths(&path) {
            let candidate = directory.join(binary::binary_file_name());
            if binary::is_executable(&candidate) {
                return Some(candidate);
            }
        }
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    use crate::capabilities::{CAPABILITY_PARSE_SOURCES, CAPABILITY_PARSE_SOURCES_KEEP};
    use crate::operations::SourcesOptions;
    use crate::sources::SourceDocument;

    /// A connection to an address nothing listens on, advertising the ordinary
    /// parse capabilities but not `parse_sources_keep`.
    fn without_keep_capability() -> Connection {
        let info = ServerInfo::from_wire(wire::ServerInfoResponse {
            capabilities: vec![CAPABILITY_PARSE_SOURCES.to_owned()],
            ..Default::default()
        });
        Connection {
            inner: Arc::new(ConnectionInner {
                // A request that escapes the capability gate fails as a transport
                // error, never as a missing-capability one.
                base_url: "http://127.0.0.1:1".to_owned(),
                info,
                private: None,
                token: None,
                agent: std::panic::AssertUnwindSafe(None),
                #[cfg(feature = "wasm")]
                wasm: std::panic::AssertUnwindSafe(None),
            }),
        }
    }

    #[test]
    fn a_stated_keep_is_refused_before_the_request_when_the_capability_is_absent() {
        let connection = without_keep_capability();
        let documents = [SourceDocument::inline("a.sysml", "package A {}\n")];
        for keep in [Some(false), Some(true)] {
            let error = connection
                .parse_sources(
                    &documents,
                    &SourcesOptions {
                        keep,
                        ..Default::default()
                    },
                )
                .expect_err("a stated keep needs parse_sources_keep");
            let Error::MissingCapability { capability, remedy } = error else {
                panic!("{error:?}");
            };
            assert_eq!(capability, CAPABILITY_PARSE_SOURCES_KEEP);
            assert!(remedy.contains(CAPABILITY_PARSE_SOURCES_KEEP), "{remedy}");
        }
    }

    /// A connection to an address nothing listens on, advertising `capabilities`.
    fn advertising(capabilities: &[&str]) -> Connection {
        let info = ServerInfo::from_wire(wire::ServerInfoResponse {
            capabilities: capabilities.iter().map(|&name| name.to_owned()).collect(),
            ..Default::default()
        });
        Connection {
            inner: Arc::new(ConnectionInner {
                base_url: "http://127.0.0.1:1".to_owned(),
                info,
                private: None,
                token: None,
                agent: std::panic::AssertUnwindSafe(None),
                #[cfg(feature = "wasm")]
                wasm: std::panic::AssertUnwindSafe(None),
            }),
        }
    }

    #[test]
    fn an_operation_is_refused_without_the_operations_capability() {
        let connection = advertising(&[CAPABILITY_ELEMENT_PROPERTIES_IMPLIED]);
        let error = connection
            .invoke_operation("hash", "P::A", "allSupertypes", &[])
            .expect_err("an operation needs element_operations");
        let Error::MissingCapability { capability, .. } = error else {
            panic!("{error:?}");
        };
        assert_eq!(
            capability,
            crate::capabilities::CAPABILITY_ELEMENT_OPERATIONS
        );
    }

    #[test]
    fn implied_properties_on_a_symbol_are_refused_without_the_implied_capability() {
        let connection = advertising(&[CAPABILITY_SYMBOL_DERIVED_READS]);
        let error = connection
            .get_symbol(
                "hash",
                "P::A",
                &SymbolOptions {
                    properties: vec!["owner".to_owned()],
                    include_implied: true,
                    ..SymbolOptions::default()
                },
            )
            .expect_err("implied properties need element_properties_implied");
        let Error::MissingCapability { capability, remedy } = error else {
            panic!("{error:?}");
        };
        assert_eq!(capability, CAPABILITY_ELEMENT_PROPERTIES_IMPLIED);
        assert!(
            remedy.contains(CAPABILITY_ELEMENT_PROPERTIES_IMPLIED),
            "{remedy}"
        );
    }

    #[test]
    fn a_member_direction_is_not_asked_without_the_capability() {
        let older = advertising(&[CAPABILITY_SYMBOL_MEMBERS]);
        let options = SymbolOptions {
            member_of: "P::Device::pIn".to_owned(),
            ..SymbolOptions::default()
        };
        let error = older
            .get_symbol("hash", "P::CmdPort::cmd", &options)
            .expect_err("a member direction needs symbol_member_direction");
        let Error::MissingCapability { capability, remedy } = error else {
            panic!("{error:?}");
        };
        assert_eq!(capability, CAPABILITY_SYMBOL_MEMBER_DIRECTION);
        assert!(
            remedy.contains(CAPABILITY_SYMBOL_MEMBER_DIRECTION),
            "{remedy}"
        );

        let current = advertising(&[CAPABILITY_SYMBOL_MEMBER_DIRECTION]);
        for options in [options, SymbolOptions::default()] {
            let error = current
                .get_symbol("hash", "P::CmdPort::cmd", &options)
                .expect_err("nothing listens at the fixture address");
            assert!(
                !matches!(error, Error::MissingCapability { .. }),
                "the capability is advertised: {error:?}"
            );
        }
        let error = older
            .get_symbol("hash", "P::CmdPort::cmd", &SymbolOptions::default())
            .expect_err("nothing listens at the fixture address");
        assert!(
            !matches!(error, Error::MissingCapability { .. }),
            "a lookup naming no type needs nothing: {error:?}"
        );
    }

    #[test]
    fn a_symbol_read_without_implied_properties_does_not_need_the_implied_capability() {
        let connection = advertising(&[CAPABILITY_SYMBOL_DERIVED_READS]);
        for options in [
            SymbolOptions {
                properties: vec!["owner".to_owned()],
                ..SymbolOptions::default()
            },
            SymbolOptions {
                include_implied: true,
                all_supertypes: true,
                ..SymbolOptions::default()
            },
        ] {
            let error = connection
                .get_symbol("hash", "P::A", &options)
                .expect_err("nothing listens at the fixture address");
            assert!(
                !matches!(error, Error::MissingCapability { .. }),
                "only implied properties need the capability: {error:?}"
            );
        }
    }

    #[test]
    fn an_omitted_keep_does_not_need_the_capability() {
        let connection = without_keep_capability();
        let documents = [SourceDocument::inline("a.sysml", "package A {}\n")];
        let error = connection
            .parse_sources(&documents, &SourcesOptions::default())
            .expect_err("nothing listens at the fixture address");
        assert!(
            !matches!(error, Error::MissingCapability { .. }),
            "an absent keep must stay on the ordinary parse path: {error:?}"
        );
    }

    #[test]
    fn a_release_asked_for_is_not_answered_by_a_binary_of_unknown_version() {
        // Serialized against the other test reading these variables.
        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&[
            "OPENSYSML_GRPC_BINARY",
            "OPENSYSML_GITHUB_REPO",
            "OPENSYSML_GRPC_VERSION",
        ]);
        env::set_var("OPENSYSML_GRPC_BINARY", "");
        env::set_var("OPENSYSML_GITHUB_REPO", "not-an-owner-repo");
        env::set_var("OPENSYSML_GRPC_VERSION", "v0.1.0");

        let error = resolve_binary().expect_err("the release cannot be downloaded");
        assert!(
            matches!(&error, Error::BinaryDownload(message) if message.contains("owner/repo")),
            "{error}"
        );
        drop(restore);
    }

    #[test]
    fn without_a_release_asked_for_an_unusable_repository_is_no_obstacle() {
        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&[
            "OPENSYSML_GRPC_BINARY",
            "OPENSYSML_GITHUB_REPO",
            "OPENSYSML_GRPC_VERSION",
            "PATH",
        ]);
        let no_path =
            env::temp_dir().join(format!("opensysml-rust-no-path-{}", std::process::id()));
        env::set_var("OPENSYSML_GRPC_BINARY", "");
        env::set_var("OPENSYSML_GITHUB_REPO", "not-an-owner-repo");
        env::remove_var("OPENSYSML_GRPC_VERSION");
        env::set_var("PATH", &no_path);

        let error = resolve_binary().expect_err("the built-against release cannot be downloaded");
        assert!(
            matches!(&error, Error::BinaryDownload(message)
                if message.contains(&format!("v{}", env!("CARGO_PKG_VERSION")))
                    && message.contains("owner/repo")),
            "{error}"
        );
        drop(restore);
    }

    #[test]
    fn an_unavailable_implicit_release_falls_back_to_path() {
        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&[
            "OPENSYSML_GRPC_BINARY",
            "OPENSYSML_GITHUB_REPO",
            "OPENSYSML_GRPC_VERSION",
            "PATH",
            "HOME",
        ]);
        let directory = env::temp_dir().join(format!("opensysml-rust-path-{}", std::process::id()));
        let binary = directory.join(binary::binary_file_name());
        std::fs::create_dir_all(&directory).expect("create PATH entry");
        std::fs::write(&binary, b"hand-installed binary").expect("place PATH binary");
        #[cfg(unix)]
        {
            use std::os::unix::fs::PermissionsExt;
            std::fs::set_permissions(&binary, std::fs::Permissions::from_mode(0o700))
                .expect("make executable");
        }
        env::set_var("OPENSYSML_GRPC_BINARY", "");
        env::set_var("OPENSYSML_GITHUB_REPO", "not-an-owner-repo");
        env::remove_var("OPENSYSML_GRPC_VERSION");
        env::set_var("PATH", &directory);
        env::set_var("HOME", &directory);

        assert_eq!(resolve_binary().expect("fall back to PATH"), binary);

        std::fs::remove_dir_all(directory).expect("remove test binaries");
        drop(restore);
    }

    #[test]
    fn an_unavailable_implicit_release_names_the_release_and_remedy() {
        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&[
            "OPENSYSML_GRPC_BINARY",
            "OPENSYSML_GITHUB_REPO",
            "OPENSYSML_GRPC_VERSION",
            "PATH",
            "HOME",
        ]);
        let directory =
            env::temp_dir().join(format!("opensysml-rust-empty-{}", std::process::id()));
        std::fs::create_dir_all(&directory).expect("create isolated home");
        env::set_var("OPENSYSML_GRPC_BINARY", "");
        env::set_var("OPENSYSML_GITHUB_REPO", "not-an-owner-repo");
        env::remove_var("OPENSYSML_GRPC_VERSION");
        env::set_var("PATH", "");
        env::set_var("HOME", &directory);

        let error = resolve_binary().expect_err("no release or PATH binary");
        assert!(
            matches!(&error, Error::BinaryDownload(message)
                if message.contains(&format!("v{}", env!("CARGO_PKG_VERSION")))
                    && message.contains("owner/repo")
                    && message.contains("OPENSYSML_GRPC_BINARY")),
            "{error}"
        );

        std::fs::remove_dir_all(directory).expect("remove isolated home");
        drop(restore);
    }

    #[test]
    fn checksum_mismatches_are_not_availability_failures() {
        assert!(!is_availability_failure(&Error::ChecksumMismatch(
            "tampered".to_owned()
        )));
        assert!(is_availability_failure(&Error::UnpinnedRelease(
            "not verifiable".to_owned()
        )));
    }

    #[test]
    fn without_a_home_directory_the_cache_is_not_the_working_directory() {
        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&[
            "OPENSYSML_GRPC_BINARY",
            "OPENSYSML_GITHUB_REPO",
            "OPENSYSML_GRPC_VERSION",
            "HOME",
            "USERPROFILE",
            "PATH",
        ]);
        env::set_var("OPENSYSML_GRPC_BINARY", "");
        env::set_var("OPENSYSML_GITHUB_REPO", binary::DEFAULT_GITHUB_REPO);
        env::remove_var("OPENSYSML_GRPC_VERSION");
        env::remove_var("HOME");
        env::remove_var("USERPROFILE");
        let no_path =
            env::temp_dir().join(format!("opensysml-rust-no-path-{}", std::process::id()));
        env::set_var("PATH", &no_path);

        assert!(binary::Downloader::from_env().is_err());
        let error = resolve_binary().expect_err("the cache needs a home");
        assert!(error
            .to_string()
            .contains(&format!("v{}", env!("CARGO_PKG_VERSION"))));
        drop(restore);
    }

    static ENV: Mutex<()> = Mutex::new(());

    /// Environment variables put back as they were when dropped.
    struct Restore(Vec<(&'static str, Option<std::ffi::OsString>)>);

    impl Restore {
        fn of(names: &[&'static str]) -> Self {
            Self(
                names
                    .iter()
                    .map(|name| (*name, env::var_os(name)))
                    .collect(),
            )
        }
    }

    impl Drop for Restore {
        fn drop(&mut self) {
            for (name, value) in &self.0 {
                match value {
                    Some(value) => env::set_var(name, value),
                    None => env::remove_var(name),
                }
            }
        }
    }

    #[test]
    fn connect_errors_map_canonical_codes() {
        let error = connect_error(404, br#"{"code":"not_found","message":"model not found"}"#);
        assert!(matches!(
            error,
            Error::Service { status: Status::NotFound, message } if message == "model not found"
        ));
    }

    #[test]
    fn http_status_is_used_when_connect_code_is_missing() {
        let error = connect_error(503, b"unrecognized response");
        assert!(matches!(
            error,
            Error::Service {
                status: Status::Unavailable,
                ..
            }
        ));
    }

    #[test]
    fn unknown_connect_code_is_not_replaced_by_http_status() {
        let error = connect_error(500, br#"{"code":"unknown","message":"opaque failure"}"#);
        assert!(matches!(
            error,
            Error::Service {
                status: Status::Unknown,
                message
            } if message == "opaque failure"
        ));

        let error = connect_error(500, b"");
        assert!(matches!(
            error,
            Error::Service {
                status: Status::Internal,
                ..
            }
        ));
    }

    #[test]
    fn bracketed_ipv6_targets_are_parsed() {
        assert_eq!(
            parse_service_url("[::1]:9000").ok(),
            Some("http://[::1]:9000".to_owned())
        );
        assert_eq!(
            parse_service_url("https://[::1]:9443").ok(),
            Some("https://[::1]:9443".to_owned())
        );
    }

    #[test]
    fn host_targets_are_parsed() {
        assert_eq!(
            parse_service_url("localhost:9000").ok(),
            Some("http://localhost:9000".to_owned())
        );
    }

    #[test]
    fn malformed_targets_are_rejected() {
        for target in ["localhost", "localhost:not-a-port", "[::1", "[::1]9000"] {
            assert!(
                parse_service_url(target).is_err(),
                "{target} should be rejected"
            );
        }
    }

    #[test]
    fn surrounding_whitespace_and_http_or_https_schemes_are_read() {
        for (target, expected) in [
            ("  localhost:9000  ", "http://localhost:9000"),
            ("http://localhost:9000", "http://localhost:9000"),
            ("http://localhost:9000/", "http://localhost:9000"),
            ("https://localhost:9443", "https://localhost:9443"),
            ("https://example.com/", "https://example.com"),
        ] {
            assert_eq!(
                parse_service_url(target).ok().as_deref(),
                Some(expected),
                "{target} should be read"
            );
        }
    }

    #[test]
    fn an_unbracketed_ipv6_address_is_not_read_as_a_port() {
        let error =
            parse_service_url("::1:9000").expect_err("an unbracketed address names no port");
        assert!(
            matches!(&error, Error::Transport(message) if message.contains("[::1:9000]:PORT")),
            "{error}"
        );
    }

    #[test]
    fn addresses_this_client_cannot_reach_are_legible() {
        let error = parse_service_url("ftp://localhost:9000").expect_err("ftp is unsupported");
        assert!(
            matches!(&error, Error::Transport(message) if message.contains("ftp")),
            "{error}"
        );
        let error = parse_service_url("localhost:9000/sysml").expect_err("no path is served");
        assert!(
            matches!(&error, Error::Transport(message) if message.contains("path")),
            "{error}"
        );
    }

    #[test]
    fn connect_error_decodes_query_result_view_detail() {
        let detail = wire::QueryResultView {
            text: "view result : QVTSView::QueryResult {}".to_owned(),
        };
        let encoded = encode_base64_for_test(&detail.encode_to_vec());
        let body = format!(
            r#"{{"code":"invalid_argument","message":"bad query","details":[{{"type":"sysml.QueryResultView","value":"{encoded}"}}]}}"#
        );
        let error = connect_error_detail(400, body.as_bytes());
        assert_eq!(error.status(), Some(Status::InvalidArgument));
        assert_eq!(
            error.result_view(),
            Some("view result : QVTSView::QueryResult {}")
        );
        let plain: Error = error.into();
        assert_eq!(plain.status(), Some(Status::InvalidArgument));
    }

    #[test]
    fn parity_capabilities_are_preflight_gated() {
        use crate::capabilities::{
            CAPABILITY_DOCUMENT_QUERY, CAPABILITY_INLINE_DOCUMENT_QUERY, CAPABILITY_OSLC_QUERY,
            CAPABILITY_QUERY, CAPABILITY_QUERY_RESULT_VIEW, CAPABILITY_RENDER_VIEW,
            CAPABILITY_RENDER_VIEW_FORM,
        };
        use crate::document::{DocumentValue, RenderViewOptions};
        use crate::query::Query;

        let empty = advertising(&[]);
        assert!(matches!(
            empty.get_instance("h", &ObjectRef::by_id(1)),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_INSTANCE_FETCH
        ));
        assert!(matches!(
            empty.instance_paths("h", &ObjectRef::by_id(1)),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_INSTANCE_PATHS
        ));
        assert!(matches!(
            empty.user_library_diagnostics(false),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_USER_LIBRARY
        ));

        let query_only = advertising(&[
            CAPABILITY_QUERY,
            CAPABILITY_OSLC_QUERY,
            CAPABILITY_DOCUMENT_QUERY,
            CAPABILITY_INLINE_DOCUMENT_QUERY,
            CAPABILITY_RENDER_VIEW,
        ]);
        assert!(matches!(
            query_only.query_as_view("h", &Query::new()).map_err(crate::error::QueryViewError::into_error),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_QUERY_RESULT_VIEW
        ));
        assert!(matches!(
            query_only
                .query_oslc_as_view("h", "oslc.where=rdf:type=\"PartUsage\"")
                .map_err(crate::error::QueryViewError::into_error),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_QUERY_RESULT_VIEW
        ));
        assert!(matches!(
            query_only
                .run_document_query_as_view::<&str>("h", "Q", &[])
                .map_err(crate::error::QueryViewError::into_error),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_QUERY_RESULT_VIEW
        ));
        assert!(matches!(
            query_only
                .run_inline_document_query_as_view::<&str>("h", "1", &[] as &[(&str, Vec<DocumentValue>)])
                .map_err(crate::error::QueryViewError::into_error),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_QUERY_RESULT_VIEW
        ));
        assert!(matches!(
            query_only.render_view_with(
                "h",
                "V",
                &RenderViewOptions {
                    form: "dot".to_owned(),
                    ..Default::default()
                },
            ),
            Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_RENDER_VIEW_FORM
        ));

        let form_only = advertising(&[CAPABILITY_RENDER_VIEW, CAPABILITY_RENDER_VIEW_FORM]);
        for form in ["html", "asciidoc"] {
            assert!(matches!(
                form_only.render_view_with(
                    "h",
                    "V",
                    &RenderViewOptions {
                        form: form.to_owned(),
                        ..Default::default()
                    },
                ),
                Err(Error::MissingCapability { capability, .. }) if capability == CAPABILITY_QUERY_RESULT_VIEW
            ));
        }
    }

    fn encode_base64_for_test(bytes: &[u8]) -> String {
        const TABLE: &[u8; 64] =
            b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
        let mut out = String::new();
        for chunk in bytes.chunks(3) {
            let b0 = u32::from(chunk[0]);
            let b1 = chunk.get(1).copied().map(u32::from).unwrap_or(0);
            let b2 = chunk.get(2).copied().map(u32::from).unwrap_or(0);
            let n = (b0 << 16) | (b1 << 8) | b2;
            out.push(TABLE[((n >> 18) & 63) as usize] as char);
            out.push(TABLE[((n >> 12) & 63) as usize] as char);
            if chunk.len() > 1 {
                out.push(TABLE[((n >> 6) & 63) as usize] as char);
            } else {
                out.push('=');
            }
            if chunk.len() > 2 {
                out.push(TABLE[(n & 63) as usize] as char);
            } else {
                out.push('=');
            }
        }
        out
    }

    #[test]
    fn expired_private_service_entries_are_pruned() {
        let mut registry: HashMap<Option<PathBuf>, Weak<PrivateService>> = HashMap::new();
        registry.insert(Some(PathBuf::from("/tmp/expired-a")), Weak::new());
        registry.insert(Some(PathBuf::from("/tmp/expired-b")), Weak::new());
        registry.insert(None, Weak::new());
        prune_private_services(&mut registry);
        assert!(registry.is_empty());
    }

    #[test]
    fn private_user_library_requires_bearer_token() {
        let unique = format!(
            "opensysml-auth-test-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .expect("clock")
                .as_nanos()
        );
        let lib_dir = std::env::temp_dir().join(unique);
        std::fs::create_dir_all(&lib_dir).expect("create temp user library");
        std::fs::write(
            lib_dir.join("secret.sysml"),
            "package SecretLib {\n    part def Secret { attribute code = 77; }\n}\n",
        )
        .expect("write secret library");

        let conn = Connection::private_with_user_library(&lib_dir).expect("authenticated conn");
        let token = conn.inner.token.as_deref().expect("private library token");
        let debug = format!("{conn:?}");
        assert!(
            !debug.contains(token),
            "Connection Debug must not expose bearer token"
        );
        assert!(debug.contains("authenticated: true"));
        assert!(conn.user_library_diagnostics(false).is_ok());

        let unauthenticated =
            Connection::from_target(conn.inner.base_url.clone(), None, None, None);
        assert!(matches!(
            unauthenticated,
            Err(Error::Service {
                status: Status::Unauthenticated,
                ..
            })
        ));
        let wrong_token = Connection::external_url_with_token(&conn.inner.base_url, "wrong-token");
        assert!(matches!(
            wrong_token,
            Err(Error::Service {
                status: Status::Unauthenticated,
                ..
            })
        ));

        let _ = std::fs::remove_dir_all(&lib_dir);
    }

    #[test]
    fn connection_debug_redacts_bearer_token() {
        let secret = "super-secret-bearer-token-value";
        let conn = Connection {
            inner: Arc::new(ConnectionInner {
                base_url: "http://127.0.0.1:50051".to_owned(),
                info: ServerInfo::from_wire(wire::ServerInfoResponse::default()),
                private: None,
                token: Some(secret.to_owned()),
                agent: std::panic::AssertUnwindSafe(None),
                #[cfg(feature = "wasm")]
                wasm: std::panic::AssertUnwindSafe(None),
            }),
        };
        let debug = format!("{conn:?}");
        assert!(!debug.contains(secret));
        assert!(debug.contains("authenticated: true"));
    }

    #[test]
    fn stale_service_is_refused_when_env_version_mismatches_loopback_handshake() {
        use std::io::{Read, Write};
        use std::net::TcpListener;

        let _guard = ENV.lock().unwrap_or_else(PoisonError::into_inner);
        let restore = Restore::of(&["OPENSYSML_GRPC_VERSION"]);

        let listener = TcpListener::bind("127.0.0.1:0").expect("bind loopback");
        let port = listener.local_addr().expect("local addr").port();
        let payload = wire::ServerInfoResponse {
            version: "v0.0.1".to_owned(),
            ..Default::default()
        }
        .encode_to_vec();

        let server = thread::spawn(move || {
            for _ in 0..2 {
                let (mut stream, _) = listener.accept().expect("accept");
                let mut buf = [0u8; 4096];
                let _ = stream.read(&mut buf);
                let header = format!(
                    "HTTP/1.1 200 OK\r\nContent-Type: application/proto\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                    payload.len()
                );
                stream.write_all(header.as_bytes()).expect("write header");
                stream.write_all(&payload).expect("write body");
            }
        });

        env::set_var("OPENSYSML_GRPC_VERSION", "v0.14.1");
        let err =
            Connection::external("127.0.0.1", port).expect_err("v0.0.1 service must be refused");
        assert!(
            matches!(
                &err,
                Error::StaleService {
                    service_version,
                    expected_version,
                    ..
                } if service_version == "v0.0.1" && expected_version == "v0.14.1"
            ),
            "unexpected error: {err:?}"
        );

        env::set_var("OPENSYSML_GRPC_VERSION", "v0.0.1");
        let conn = Connection::external("127.0.0.1", port).expect("matching version must succeed");
        assert_eq!(conn.server_info().version, "v0.0.1");

        server.join().expect("server thread");
        drop(restore);
    }

    #[test]
    fn private_service_is_not_rejected_by_env_release_version() {
        Connection::check_target_version(true, "127.0.0.1:9000", "dev", "v0.14.1")
            .expect("private OPENSYSML_GRPC_BINARY reporting dev must connect");
        Connection::check_target_version(true, "127.0.0.1:9000", "v0.13.0", "v0.14.1")
            .expect("private cached fallback binary must connect");
        let err = Connection::check_target_version(false, "127.0.0.1:9000", "dev", "v0.14.1")
            .expect_err("external service with mismatched version must still be refused");
        assert!(matches!(err, Error::StaleService { .. }), "got {err:?}");
    }

    #[cfg(unix)]
    #[test]
    fn only_the_kill_signal_counts_as_a_kill() {
        use std::os::unix::process::ExitStatusExt;
        assert!(ended_by_kill(ExitStatus::from_raw(9)));
        assert!(!ended_by_kill(ExitStatus::from_raw(15)));
        assert!(!ended_by_kill(ExitStatus::from_raw(3 << 8)));
        assert!(!ended_by_kill(ExitStatus::from_raw(0)));
    }

    #[cfg(feature = "wasm")]
    #[test]
    fn wasm_local_option_refusal_survives_gated_rpc() {
        use std::collections::BTreeMap;

        use crate::operations::RunOptions;

        let session = Arc::new(WasmSession::for_test(|method, _params| {
            if method == "GetServerInfo" {
                return serde_json::json!({
                    "result": {
                        "version": "v0.14.1-595-g9320536ed0",
                        "capabilities": [
                            "action_trace",
                            "state_trace",
                            "performer",
                            "schedule",
                            "schedule_explore",
                            "final_time",
                            "unit_system"
                        ]
                    }
                });
            }
            // Genuine remote UNIMPLEMENTED for the control check below.
            serde_json::json!({
                "error": {
                    "code": -32601,
                    "message": "action_trace is not implemented"
                }
            })
        }));
        let conn = Connection::from_wasm_session(session).expect("connect fake wasm session");
        assert!(conn.capabilities().has("action_trace"));
        assert!(conn.capabilities().has("state_trace"));
        assert!(!conn.capabilities().has("run_lint_options"));

        let assert_local_unimplemented = |err: Error, field: &str| {
            assert!(
                matches!(
                    &err,
                    Error::Service {
                        status: Status::Unimplemented,
                        message
                    } if message.contains(field)
                ),
                "expected Service(Unimplemented) naming {field:?}, got {err:?}"
            );
        };

        // Action trace + seed must report unsupported `seed`, not missing `action_trace`.
        let opts = RunOptions {
            trace: true,
            seed: Some(7),
            ..RunOptions::default()
        };
        let err = conn
            .execute_action("h", "P::act", &BTreeMap::new(), &opts)
            .expect_err("seed on pre-capability wasm must be refused locally");
        assert_local_unimplemented(err, "seed");

        // State trace + seed must report unsupported `seed`, not missing `state_trace`.
        let err = conn
            .execute_state("h", "P::sm", &[] as &[&str], &opts)
            .expect_err("seed on state trace must be refused locally");
        assert_local_unimplemented(err, "seed");

        // Performer + draws must report unsupported `draws`, not missing `performer`.
        let opts = RunOptions {
            performer: Some("P::host".to_owned()),
            draws: Some("sample".to_owned()),
            ..RunOptions::default()
        };
        let err = conn
            .execute_action("h", "P::act", &BTreeMap::new(), &opts)
            .expect_err("draws with performer must be refused locally");
        assert_local_unimplemented(err, "draws");

        // Explore + clock_step must report unsupported `clockStep`, not missing `schedule_explore`.
        let opts = RunOptions {
            clock_step: 1.0,
            ..RunOptions::default()
        };
        let err = conn
            .explore_state("h", "P::sm", &[] as &[&str], &opts)
            .expect_err("clock_step with explore_state must be refused locally");
        assert_local_unimplemented(err, "clockStep");

        // Action unit_system + seed must report unsupported `seed`, not missing `unit_system`.
        let opts = RunOptions {
            seed: Some(11),
            unit_system: Some("si".to_owned()),
            ..RunOptions::default()
        };
        let err = conn
            .execute_action("h", "P::act", &BTreeMap::new(), &opts)
            .expect_err("seed with unit_system must be refused locally");
        assert_local_unimplemented(err, "seed");

        // Diagnostics lint filter must stay Service(Unimplemented) naming `disableLint`.
        let err = conn
            .diagnostics_with_lints("h", &["W001"], &[])
            .expect_err("disable_lint must be refused locally");
        assert_local_unimplemented(err, "disableLint");

        // Control: a genuine remote UNIMPLEMENTED without unsupported local options still maps to MissingCapability.
        let opts = RunOptions {
            trace: true,
            ..RunOptions::default()
        };
        let err = conn
            .execute_action("h", "P::act", &BTreeMap::new(), &opts)
            .expect_err("remote UNIMPLEMENTED must map to MissingCapability");
        assert!(
            matches!(
                &err,
                Error::MissingCapability { capability, .. } if capability == "action_trace"
            ),
            "expected MissingCapability(action_trace), got {err:?}"
        );
    }
}
