use std::str::FromStr;
use thiserror::Error;

use crate::document::DocumentEvent;
use crate::domain::Diagnostic;
use crate::edit::EditError;
use crate::results::AnalysisResult;
use crate::wire::FailureReason;

/// Canonical status names used by gRPC and Connect.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Status {
    /// The operation completed successfully.
    Ok,
    /// The request was cancelled.
    Cancelled,
    /// An unknown service error occurred.
    Unknown,
    /// The caller supplied an invalid argument.
    InvalidArgument,
    /// The deadline expired before completion.
    DeadlineExceeded,
    /// The requested resource was not found.
    NotFound,
    /// The requested operation is not available.
    Unimplemented,
    /// The service is unavailable.
    Unavailable,
    /// The request is unauthenticated.
    Unauthenticated,
    /// The caller is not authorized.
    PermissionDenied,
    /// The resource already exists.
    AlreadyExists,
    /// The operation was refused because the resource is exhausted.
    ResourceExhausted,
    /// The service refused the operation because of preconditions.
    FailedPrecondition,
    /// The operation was aborted.
    Aborted,
    /// The caller attempted an operation outside its range.
    OutOfRange,
    /// The service encountered an internal error.
    Internal,
    /// The service cannot provide the requested data.
    DataLoss,
}

impl Status {
    /// Return the canonical gRPC status name.
    pub fn canonical_name(&self) -> &'static str {
        match self {
            Self::Ok => "OK",
            Self::Cancelled => "CANCELLED",
            Self::Unknown => "UNKNOWN",
            Self::InvalidArgument => "INVALID_ARGUMENT",
            Self::DeadlineExceeded => "DEADLINE_EXCEEDED",
            Self::NotFound => "NOT_FOUND",
            Self::Unimplemented => "UNIMPLEMENTED",
            Self::Unavailable => "UNAVAILABLE",
            Self::Unauthenticated => "UNAUTHENTICATED",
            Self::PermissionDenied => "PERMISSION_DENIED",
            Self::AlreadyExists => "ALREADY_EXISTS",
            Self::ResourceExhausted => "RESOURCE_EXHAUSTED",
            Self::FailedPrecondition => "FAILED_PRECONDITION",
            Self::Aborted => "ABORTED",
            Self::OutOfRange => "OUT_OF_RANGE",
            Self::Internal => "INTERNAL",
            Self::DataLoss => "DATA_LOSS",
        }
    }

    /// Parse a canonical gRPC status name.
    pub fn from_canonical_name(name: &str) -> Option<Self> {
        Some(match name {
            "OK" => Self::Ok,
            "CANCELLED" => Self::Cancelled,
            "UNKNOWN" => Self::Unknown,
            "INVALID_ARGUMENT" => Self::InvalidArgument,
            "DEADLINE_EXCEEDED" => Self::DeadlineExceeded,
            "NOT_FOUND" => Self::NotFound,
            "UNIMPLEMENTED" => Self::Unimplemented,
            "UNAVAILABLE" => Self::Unavailable,
            "UNAUTHENTICATED" => Self::Unauthenticated,
            "PERMISSION_DENIED" => Self::PermissionDenied,
            "ALREADY_EXISTS" => Self::AlreadyExists,
            "RESOURCE_EXHAUSTED" => Self::ResourceExhausted,
            "FAILED_PRECONDITION" => Self::FailedPrecondition,
            "ABORTED" => Self::Aborted,
            "OUT_OF_RANGE" => Self::OutOfRange,
            "INTERNAL" => Self::Internal,
            "DATA_LOSS" => Self::DataLoss,
            _ => return None,
        })
    }

    #[cfg(feature = "wasm")]
    pub(crate) fn from_jsonrpc_code(code: i32) -> Self {
        match code {
            0 => Self::Ok,
            1 => Self::Cancelled,
            2 => Self::Unknown,
            3 | -32600 | -32602 | -32700 => Self::InvalidArgument,
            4 => Self::DeadlineExceeded,
            5 => Self::NotFound,
            6 => Self::AlreadyExists,
            7 => Self::PermissionDenied,
            8 => Self::ResourceExhausted,
            9 => Self::FailedPrecondition,
            10 => Self::Aborted,
            11 => Self::OutOfRange,
            12 | -32601 => Self::Unimplemented,
            13 | -32603 => Self::Internal,
            14 => Self::Unavailable,
            15 => Self::DataLoss,
            16 => Self::Unauthenticated,
            _ => Self::Unknown,
        }
    }

    pub(crate) fn from_connect_code(code: &str) -> Self {
        match code.to_ascii_lowercase().as_str() {
            "ok" => Self::Ok,
            "cancelled" => Self::Cancelled,
            "invalid_argument" => Self::InvalidArgument,
            "deadline_exceeded" => Self::DeadlineExceeded,
            "not_found" => Self::NotFound,
            "unimplemented" => Self::Unimplemented,
            "unavailable" => Self::Unavailable,
            "unauthenticated" => Self::Unauthenticated,
            "permission_denied" => Self::PermissionDenied,
            "already_exists" => Self::AlreadyExists,
            "resource_exhausted" => Self::ResourceExhausted,
            "failed_precondition" => Self::FailedPrecondition,
            "aborted" => Self::Aborted,
            "out_of_range" => Self::OutOfRange,
            "internal" => Self::Internal,
            "data_loss" => Self::DataLoss,
            _ => Self::Unknown,
        }
    }
}

impl FromStr for Status {
    type Err = ();

    fn from_str(value: &str) -> Result<Self, Self::Err> {
        Self::from_canonical_name(value).ok_or(())
    }
}

/// Errors returned by the blocking OpenSysML client.
#[derive(Debug, Error)]
pub enum Error {
    /// The service refused an RPC at the transport layer.
    #[error("service returned {status:?}: {message}")]
    Service {
        /// Canonical gRPC status.
        status: Status,
        /// Message supplied by the service.
        message: String,
    },
    /// The service does not advertise an operation's required capability.
    #[error("missing capability {capability:?}: {remedy}")]
    MissingCapability {
        /// Capability that was required.
        capability: String,
        /// Suggested way to obtain the capability.
        remedy: String,
    },
    /// The connected service reports a version different from the one requested.
    #[error("service at {address} reports version {service_version}, but {expected_version} was requested; unset $OPENSYSML_GRPC_VERSION or connect to a matching service")]
    StaleService {
        /// Address of the service that answered.
        address: String,
        /// Version reported by `GetServerInfo`.
        service_version: String,
        /// Version requested via `$OPENSYSML_GRPC_VERSION`.
        expected_version: String,
    },
    /// A private service could not be started or stopped cleanly.
    #[error("service start failed: {0}")]
    ServiceStart(String),
    /// No sysml-grpc binary could be resolved.
    #[error("sysml-grpc binary not found; looked in: {looked_in:?}")]
    BinaryNotFound {
        /// Locations searched.
        looked_in: Vec<String>,
    },
    /// No sysml-grpc release asset is published for this platform.
    #[error("no sysml-grpc release asset is published for {os}/{arch}")]
    UnsupportedPlatform {
        /// Operating system, as `std::env::consts::OS` names it.
        os: String,
        /// Architecture, as `std::env::consts::ARCH` names it.
        arch: String,
    },
    /// A release binary could not be downloaded or installed.
    #[error("sysml-grpc download failed: {0}")]
    BinaryDownload(String),
    /// A download did not match the digest expected for it.
    #[error("sysml-grpc checksum mismatch: {0}")]
    ChecksumMismatch(String),
    /// This client pins no digest for the release, so it cannot verify it.
    #[error("unpinned sysml-grpc release: {0}")]
    UnpinnedRelease(String),
    /// The HTTP transport failed before a response was decoded.
    #[error("transport error: {0}")]
    Transport(String),
    /// A successful HTTP response was not valid protobuf.
    #[error("protobuf decode error: {0}")]
    Decode(String),
    /// The service answered successfully but reported an in-band model error.
    #[error("model error: {0}")]
    Model(String),
    /// A request this client refused to send: an argument or option the service cannot read
    /// as asked. Nothing was sent.
    #[error("invalid request: {0}")]
    InvalidRequest(String),
    /// A value the wire format cannot carry: an argument, so nothing was sent, or a result
    /// the service could not send, named by the reason it gave.
    #[error("unsupported value: {0}")]
    UnsupportedValue(String),
    /// A symbol a lookup required is not in the model.
    #[error("no symbol named {name:?} in this model{}", did_you_mean(.suggestions))]
    SymbolNotFound {
        /// Name that was looked up.
        name: String,
        /// Names in the model close enough to be typos of it.
        suggestions: Vec<String>,
    },
    /// A model the service parsed has errors and the caller asked for none.
    #[error("{message}")]
    ModelErrors {
        /// What failed, naming the error count.
        message: String,
        /// The error-severity diagnostics.
        diagnostics: Vec<Diagnostic>,
    },
    /// The service could not write a model in the requested format.
    #[error("conversion failed: {message}")]
    Conversion {
        /// The service's description of the failure.
        message: String,
        /// Diagnostics behind the failure, when the source could not be read.
        diagnostics: Vec<Diagnostic>,
    },
    /// The service could not read the SysML v1 model it was asked to migrate.
    #[error("migration failed: {message}")]
    Migration {
        /// The service's description of the failure.
        message: String,
    },
    /// A migration could not be written where it was asked to: the destination names the v1
    /// model it came from, or an image of it would land outside the model's directory.
    #[error("refusing to write the migration: {0}")]
    Unwritable(String),
    /// A runtime operation (execution, verification, calculation, analysis) could not be answered.
    #[error("execution failed: {message}")]
    Execution {
        /// The service's description of the failure.
        message: String,
        /// The kind of failure the service classified it as.
        reason: FailureReason,
        /// Diagnostics reported with it.
        diagnostics: Vec<Diagnostic>,
        /// Records made before a traced state run failed.
        trace: Vec<DocumentEvent>,
        /// Oldest trace records the service discarded.
        trace_dropped: i32,
        /// The simulated time the run stopped at; 0 when the service reported none.
        final_time: f64,
    },
    /// A call named an element of another kind than it asks about: a wrong request, not a verdict.
    #[error("wrong kind: {message}")]
    WrongKind {
        /// The service's description of the mismatch.
        message: String,
        /// Diagnostics reported with it.
        diagnostics: Vec<Diagnostic>,
    },
    /// An analysis could not run to its end and left something to inspect.
    #[error("analysis run failed: {message}")]
    AnalysisRun {
        /// The service's description of the failure.
        message: String,
        /// What the run established before it failed.
        result: Box<AnalysisResult>,
    },
    /// The service refused an edit; nothing was written.
    #[error(transparent)]
    Edit(Box<EditError>),
    /// A query is not one the SysML v2 API query model describes.
    #[error("invalid query: {0}")]
    Query(String),
    /// Local filesystem or process I/O failed.
    #[error("I/O error: {0}")]
    Io(#[from] std::io::Error),
}

fn did_you_mean(suggestions: &[String]) -> String {
    if suggestions.is_empty() {
        String::new()
    } else {
        format!("; did you mean {}?", suggestions.join(", "))
    }
}

impl Error {
    /// The diagnostics a failure carries, empty for one that carries none.
    pub fn diagnostics(&self) -> &[Diagnostic] {
        match self {
            Self::ModelErrors { diagnostics, .. }
            | Self::Conversion { diagnostics, .. }
            | Self::Execution { diagnostics, .. }
            | Self::WrongKind { diagnostics, .. } => diagnostics,
            Self::AnalysisRun { result, .. } => &result.diagnostics,
            Self::Edit(error) => &error.diagnostics,
            _ => &[],
        }
    }

    /// The transport status of a service refusal, `None` for every other failure.
    pub fn status(&self) -> Option<Status> {
        match self {
            Self::Service { status, .. } => Some(*status),
            _ => None,
        }
    }
}

/// Error from a `*_as_view` query, carrying any `QVTSView::QueryResult` detail.
#[derive(Debug, Error)]
#[error("{error}")]
pub struct QueryViewError {
    /// Underlying client or service error.
    #[source]
    pub error: Error,
    /// Refused query rendered as a `QVTSView::QueryResult` view, if sent.
    pub result_view: Option<String>,
}

impl QueryViewError {
    /// The transport status of a service refusal, `None` for every other failure.
    pub fn status(&self) -> Option<Status> {
        self.error.status()
    }

    /// The `QVTSView::QueryResult` view attached to a refused query, if sent.
    pub fn result_view(&self) -> Option<&str> {
        self.result_view.as_deref().filter(|view| !view.is_empty())
    }

    /// Unwrap the underlying [`Error`], discarding any attached result view.
    pub fn into_error(self) -> Error {
        self.error
    }
}

impl From<Error> for QueryViewError {
    fn from(error: Error) -> Self {
        Self {
            error,
            result_view: None,
        }
    }
}

impl From<QueryViewError> for Error {
    fn from(error: QueryViewError) -> Self {
        error.error
    }
}

#[cfg(test)]
mod tests {
    use super::Status;
    use std::str::FromStr;

    #[test]
    fn canonical_names_round_trip() {
        let statuses = [
            Status::Ok,
            Status::Cancelled,
            Status::Unknown,
            Status::InvalidArgument,
            Status::DeadlineExceeded,
            Status::NotFound,
            Status::Unimplemented,
            Status::Unavailable,
            Status::Unauthenticated,
            Status::PermissionDenied,
            Status::AlreadyExists,
            Status::ResourceExhausted,
            Status::FailedPrecondition,
            Status::Aborted,
            Status::OutOfRange,
            Status::Internal,
            Status::DataLoss,
        ];
        for status in statuses {
            assert_eq!(Status::from_str(status.canonical_name()), Ok(status));
        }
        assert_eq!(Status::from_canonical_name("not_found"), None);
    }
}
