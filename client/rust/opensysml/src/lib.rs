//! A blocking Rust client for the OpenSysML `sysml-grpc` service.
#![deny(unsafe_code)]
#![warn(missing_docs)]

mod binary;
mod capabilities;
mod check;
mod connection;
mod conversion;
mod document;
mod domain;
mod edit;
mod element_operations;
mod element_properties;
mod encode;
mod error;
mod frame;
mod graphs;
mod migration;
mod model;
mod operations;
mod query;
mod rational;
mod results;
mod sources;
mod typefacts;
#[cfg(feature = "wasm")]
mod wasm;

/// Generated protobuf protocol types; this is the protocol layer, not the ergonomic surface.
#[allow(missing_docs)]
pub mod wire {
    include!("proto/sysml/sysml.rs");
}

pub use check::{
    CheckDivergence, CheckDivergentValue, CheckFinal, CheckOptions, CheckResult, CheckSearch,
    CheckViolation, CheckWitness,
};
pub use connection::{Connection, TlsOptions, TOKEN_ENV};
pub use domain::{
    Annotation, Array, BigInteger, Capabilities, Complex, DeclaredValue, Diagnostic,
    DiagnosticEdit, DiagnosticFix, ElementRead, EnumLiteral, EvalOptions, Evaluation, FeatureValue,
    Function, Instance, InstancePath, InstancePathStep, InstancePaths, InstanceReach, InstanceRoot,
    Instantiation, Language, Lookup, Magnitude, MeasurementRef, Member, Metaobject, Model,
    ModelResponse, ParseOptions, Quantity, ServerInfo, Set, Span, Symbol, SymbolOptions,
    TensorQuantity, Undetermined, UnitFactor, UnitTerm, Value, Vector, VectorQuantity,
    GRAPH_CUTOFF_CODES,
};
pub use error::{Error, QueryViewError, Status};
pub use frame::{
    CoordinateFrame, CoordinateTransformation, FramePose, FrameShape, FrameStep, FrameStepKind,
    MeasurementScale, QuantityValueMapping,
};
pub use graphs::Graphs;
pub use rational::Rational;
#[cfg(feature = "wasm")]
pub use wasm::{WasmOptions, DEFAULT_WASM_CALL_TIMEOUT, WASM_ENV};
pub use wire::FailureReason;

pub use capabilities::*;
pub use conversion::{
    format_of_path, is_experimental, Conversion, ConvertOptions, ConvertSource, IdForm,
    LibraryReference, Projection, EXPERIMENTAL_NOTICE, FORMAT_API_JSON, FORMAT_SYSML,
    FORMAT_TURTLE,
};
pub use document::{
    document_event_to_wire, DocumentEvent, DocumentForm, DocumentQueryResult, DocumentRow,
    DocumentState, DocumentValue, DocumentVerdict, ElementRef, ObjectRef, RenderCanvas, RenderEdge,
    RenderFrame, RenderGeometry, RenderHeaderField, RenderNode, RenderNote, RenderPoint,
    RenderPort, RenderRow, RenderSpan, RenderStyle, RenderViewCompartments, RenderViewOptions,
    RenderViewPorts, RenderViewRoles, RenderedView,
};
pub use edit::{
    ActionOptions, AppliedEdit, Body, CalcOptions, CommentOptions, ConnectionOptions,
    DocumentationOptions, EditError, EditFailure, EditResult, EditedDocument, Editor,
    ImportOptions, MemberOptions, MetadataOptions, Referrer, SatisfyOptions, StateActionKind,
    StatementOptions, ThenStep, TransitionOptions,
};
pub use element_operations::{OperationArgument, OperationResult};
pub use element_properties::{
    ElementIdentity, ElementProperties, ElementProperty, ExcludedDocument, PropertyValue,
};
pub use migration::{
    is_v1, path_is_v1, Layout, MigrateOptions, MigrateSource, Migration, MigrationEntry,
    MigrationReport, MIGRATED_NOT_CONVERTED, MIGRATION_NOTICE, V1_FORMATS, VERDICT_APPROXIMATED,
    VERDICT_MAPPED, VERDICT_SKIPPED, VERDICT_UNMAPPED,
};
pub use operations::{
    AnalysisOptions, CalcRunOptions, CompareOptions, DataImport, DataImportOptions,
    DiagramImportOptions, RecordOptions, RunOptions, RunsOptions, SourcesOptions, SweepOptions,
    VerifyOptions, SCHEDULE_EXPLORE,
};
pub use query::{
    CompositeOperator, Constraint, PrimitiveOperator, Query, QueryAnswer, QueryElement,
    TYPE_COMPOSITE_CONSTRAINT, TYPE_PRIMITIVE_CONSTRAINT, TYPE_QUERY,
};
pub use results::*;
pub use sources::SourceDocument;
pub use typefacts::{
    AttributeFacts, Multiplicity, Specialization, SymbolFacts, TypeFacts, TypeRef,
};

/// Parse a SysML file using a private or externally selected service.
pub fn load(path: impl AsRef<std::path::Path>) -> Result<Model, Error> {
    Connection::connect()?.parse_file(path.as_ref(), &ParseOptions::default())
}

/// Parse inline SysML content using a private or externally selected service.
pub fn loads(content: &str) -> Result<Model, Error> {
    Connection::connect()?.parse_content(content, &ParseOptions::default())
}

/// Parse a file with explicit options.
pub fn load_with(
    path: impl AsRef<std::path::Path>,
    options: &ParseOptions,
) -> Result<Model, Error> {
    Connection::connect()?.parse_file(path.as_ref(), options)
}

/// Parse inline content with explicit options.
pub fn loads_with(content: &str, options: &ParseOptions) -> Result<Model, Error> {
    Connection::connect()?.parse_content(content, options)
}
