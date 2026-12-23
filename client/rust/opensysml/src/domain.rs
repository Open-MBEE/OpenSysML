use std::collections::HashMap;
use std::fmt;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use crate::capabilities::{
    upgrade_remedy, CAPABILITY_SYMBOL_ANNOTATING_METADATA, CAPABILITY_SYMBOL_MEMBERS,
    CAPABILITY_SYMBOL_MEMBER_DIRECTION,
};
use crate::element_properties::{element_property_of, ElementProperty, ExcludedDocument};
use crate::frame::{
    frame_from_wire, transformation_from_wire, CoordinateFrame, CoordinateTransformation,
};
use crate::rational::Rational;
use crate::typefacts::TypeRef;
use crate::{error::Error, wire, Connection};

/// What inline content is written in: a notation, or a graph of the model, which the service
/// reads as its notation.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub enum Language {
    /// SysML v2 notation.
    Sysml,
    /// KerML notation.
    Kerml,
    /// The Systems Modeling API's JSON element form, a graph of the model.
    ApiJson,
    /// RDF Turtle, a graph of the model.
    Turtle,
}

impl Language {
    pub(crate) fn as_str(self) -> &'static str {
        match self {
            Self::Sysml => "sysml",
            Self::Kerml => "kerml",
            Self::ApiJson => "api-json",
            Self::Turtle => "ttl",
        }
    }

    /// Whether content in this language is a graph of the model rather than its notation,
    /// which needs the `parse_graph_formats` capability.
    pub fn is_graph(self) -> bool {
        matches!(self, Self::ApiJson | Self::Turtle)
    }
}

/// Whether the service reads the file at `path` as a Turtle graph, which needs the
/// `parse_graph_formats` capability. A `.json` path is a graph every service reads.
pub(crate) fn is_graph_path(path: &std::path::Path) -> bool {
    path.extension()
        .and_then(std::ffi::OsStr::to_str)
        .is_some_and(|extension| {
            extension.eq_ignore_ascii_case("ttl") || extension.eq_ignore_ascii_case("turtle")
        })
}

/// Options controlling a parse operation.
#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub struct ParseOptions {
    /// Language of inline content.
    pub language: Language,
    /// Require strict SysML v2 conformance.
    pub strict_conformance: bool,
}

impl Default for ParseOptions {
    fn default() -> Self {
        Self {
            language: Language::Sysml,
            strict_conformance: false,
        }
    }
}

/// An exact service capability set.
#[derive(Clone, Debug)]
pub struct Capabilities {
    wire: wire::ServerInfoResponse,
}

impl Capabilities {
    pub(crate) fn new(wire: wire::ServerInfoResponse) -> Self {
        Self { wire }
    }

    /// Whether the service advertises `capability`.
    pub fn has(&self, capability: &str) -> bool {
        self.wire.capabilities.iter().any(|item| item == capability)
    }

    /// Require a capability, returning a legible remedy when it is absent.
    pub fn require(&self, capability: &str, remedy: impl Into<String>) -> Result<(), Error> {
        if self.has(capability) {
            Ok(())
        } else {
            Err(Error::MissingCapability {
                capability: capability.to_owned(),
                remedy: remedy.into(),
            })
        }
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::ServerInfoResponse {
        &self.wire
    }
}

/// Information advertised by a connected service.
#[derive(Clone, Debug)]
pub struct ServerInfo {
    /// Build version reported by the service.
    pub version: String,
    /// Service capabilities.
    pub capabilities: Capabilities,
    /// Whether the connected service has a configured user library (`user_library` capability).
    pub user_library_configured: bool,
    wire: wire::ServerInfoResponse,
}

impl ServerInfo {
    pub(crate) fn from_wire(wire: wire::ServerInfoResponse) -> Self {
        let capabilities = Capabilities::new(wire.clone());
        Self {
            version: wire.version.clone(),
            capabilities,
            user_library_configured: wire.user_library_configured,
            wire,
        }
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::ServerInfoResponse {
        &self.wire
    }
}

/// A source span attached to a diagnostic.
#[derive(Clone, Debug)]
pub struct Span {
    /// Source file name.
    pub file: String,
    /// One-based starting line.
    pub start_line: i32,
    /// One-based starting column.
    pub start_col: i32,
    /// One-based ending line.
    pub end_line: i32,
    /// One-based ending column.
    pub end_col: i32,
}

impl From<wire::Span> for Span {
    fn from(value: wire::Span) -> Self {
        Self {
            file: value.file,
            start_line: value.start_line,
            start_col: value.start_col,
            end_line: value.end_line,
            end_col: value.end_col,
        }
    }
}

/// A source replacement in a diagnostic quick fix.
#[derive(Clone, Debug)]
pub struct DiagnosticEdit {
    /// The range to replace; a zero-length range is an insertion.
    pub span: Option<Span>,
    /// The replacement text.
    pub new_text: String,
}

/// One suggested way to resolve a diagnostic.
#[derive(Clone, Debug)]
pub struct DiagnosticFix {
    /// Human-readable description of the fix.
    pub title: String,
    /// Whether the service recommends this fix.
    pub preferred: bool,
    /// The edits to apply together.
    pub edits: Vec<DiagnosticEdit>,
}

/// A parser or semantic diagnostic.
#[derive(Clone, Debug)]
pub struct Diagnostic {
    /// Severity such as `error`, `warning`, or `info`.
    pub severity: String,
    /// Human-readable diagnostic message.
    pub message: String,
    /// What was found, stable across message wording: `syntax`, a validation
    /// code, `choice-point` or `guard-unevaluable`; empty when the service assigned none.
    pub code: String,
    /// Optional source location.
    pub span: Option<Span>,
    /// Suggested source edits, empty when the service supplied none.
    pub fixes: Vec<DiagnosticFix>,
    /// Names of values that depended on the choice this diagnostic reports (`order_dependence`).
    pub order_dependent: Vec<String>,
    /// Whether every schedule agrees despite the choice point (`order_dependence`).
    pub independent: bool,
    wire: wire::Diagnostic,
}

impl From<wire::Diagnostic> for Diagnostic {
    fn from(wire: wire::Diagnostic) -> Self {
        let span = wire.span.clone().map(Span::from);
        let fixes = wire
            .fixes
            .iter()
            .map(|fix| DiagnosticFix {
                title: fix.title.clone(),
                preferred: fix.preferred,
                edits: fix
                    .edits
                    .iter()
                    .map(|edit| DiagnosticEdit {
                        span: edit.span.clone().map(Span::from),
                        new_text: edit.new_text.clone(),
                    })
                    .collect(),
            })
            .collect();
        Self {
            severity: wire.severity.clone(),
            message: wire.message.clone(),
            code: wire.code.clone(),
            span,
            fixes,
            order_dependent: wire.order_dependent.clone(),
            independent: wire.independent,
            wire,
        }
    }
}

impl fmt::Display for Diagnostic {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if let Some(span) = &self.span {
            write!(f, "{}:{}:{}: ", span.file, span.start_line, span.start_col)?;
        }
        write!(f, "{}: {}", self.severity, self.message)
    }
}

impl Diagnostic {
    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::Diagnostic {
        &self.wire
    }
}

/// An integer, rational or real quantity magnitude.
#[derive(Clone, Debug, PartialEq)]
pub enum Magnitude {
    /// An exact integer magnitude within `i64`.
    Integer(i64),
    /// An exact integer magnitude beyond `i64`.
    BigInteger(BigInteger),
    /// An exact rational magnitude no `f64` holds.
    Rational(Rational),
    /// A floating-point magnitude.
    Real(f64),
}

/// An integer beyond `i64`, held as its decimal digits. KerML Integers are
/// unbounded, and an integer within `i64` is always [`Value::Integer`] (or
/// [`Magnitude::Integer`]), never this, so two integers are equal exactly when
/// their arms and digits are.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct BigInteger(String);

impl BigInteger {
    /// The integer `digits` spells: an optional `-`, then decimal digits with
    /// no leading zero, of a value beyond `i64`.
    pub fn parse(digits: &str) -> Result<Self, Error> {
        let magnitude = digits.strip_prefix('-').unwrap_or(digits);
        if magnitude.is_empty()
            || !magnitude.bytes().all(|b| b.is_ascii_digit())
            || magnitude.starts_with('0')
        {
            return Err(Error::Decode(format!(
                "not the decimal digits of an integer: {digits:?}"
            )));
        }
        if digits.parse::<i64>().is_ok() {
            return Err(Error::Decode(format!(
                "{digits} is within i64, which int_value carries"
            )));
        }
        Ok(Self(digits.to_owned()))
    }

    /// The decimal digits, `-` signed.
    pub fn as_str(&self) -> &str {
        &self.0
    }

    /// The nearest `f64`, ties to even; infinite only beyond the finite range.
    pub fn to_f64(&self) -> f64 {
        self.0.parse().unwrap_or(f64::NAN)
    }

    // Whether `r` is exactly this integer.
    fn equals_real(&self, r: f64) -> bool {
        r.is_finite() && r.fract() == 0.0 && format!("{r:.0}") == self.0
    }
}

impl fmt::Display for BigInteger {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

/// A reduced measurement unit.
#[derive(Clone, Debug, PartialEq)]
pub struct UnitTerm {
    /// Scale numerator.
    pub scale_num: f64,
    /// Scale denominator.
    pub scale_den: f64,
    /// Base-unit factors.
    pub factors: Vec<UnitFactor>,
}

/// One base unit raised to an exponent.
#[derive(Clone, Debug, PartialEq)]
pub struct UnitFactor {
    /// Identity of the base unit: its qualified name, or a library unit's element id where the
    /// model declares a unit under that name.
    pub unit_id: String,
    /// Exponent of the base unit.
    pub exponent: f64,
}

/// A numeric magnitude and its measurement unit.
#[derive(Clone, Debug, PartialEq)]
pub struct Quantity {
    /// Magnitude, preserving integer versus real.
    pub magnitude: Magnitude,
    /// Unit as written by the model.
    pub unit: String,
    /// Reduced unit term, when supplied by the service.
    pub unit_term: Option<UnitTerm>,
    /// Qualified name of the quantity value type the service holds it as, empty for none;
    /// sent back, it is kept, so a sibling type still refuses the quantity.
    pub value_type: String,
}

impl fmt::Display for Magnitude {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Integer(n) => n.fmt(f),
            Self::BigInteger(n) => n.fmt(f),
            Self::Rational(q) => q.fmt(f),
            Self::Real(r) => r.fmt(f),
        }
    }
}

impl fmt::Display for Quantity {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.unit.is_empty() {
            self.magnitude.fmt(f)
        } else {
            write!(f, "{} [{}]", self.magnitude, self.unit)
        }
    }
}

/// A complex number in rectangular form: one value, never two reals.
///
/// A service advertising `complex_values` sends one as itself; an older one
/// sends an unsupported null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Complex {
    /// Real part.
    pub real: f64,
    /// Imaginary part.
    pub imaginary: f64,
}

impl fmt::Display for Complex {
    /// Writes `1.5 - 2.0i`; the sign between the parts is the imaginary part's.
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let sign = if self.imaginary.is_sign_negative() {
            '-'
        } else {
            '+'
        };
        write!(f, "{:?} {sign} {:?}i", self.real, self.imaginary.abs())
    }
}

/// An enumeration literal value.
#[derive(Clone, Debug, PartialEq)]
pub struct EnumLiteral {
    /// Fully qualified literal identity.
    pub literal_id: String,
    /// Fully qualified enumeration definition.
    pub enumeration_id: String,
    /// Reader-facing literal name.
    pub name: String,
    /// The scalar the literal equals when its enumeration specializes a scalar
    /// type (`3` for `high = 3` in `enum def Level :> Integer`), else `None`.
    pub value: Option<Box<Value>>,
}

/// A multidimensional array: its shape, and its elements flattened in
/// row-major order (last dimension varying fastest).
///
/// A rank-0 array holds exactly one element. An element is any [`Value`], a
/// nested array or a quantity included. A service advertising
/// `structured_values` sends one as itself; an older one sends an unsupported
/// null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, PartialEq)]
pub struct Array {
    dimensions: Vec<i64>,
    elements: Vec<Value>,
}

impl Array {
    /// Builds an array, checking that every dimension is positive and that
    /// the elements fill the dimensions exactly.
    pub fn new(dimensions: Vec<i64>, elements: Vec<Value>) -> Result<Self, Error> {
        let size = shape_size("array", &dimensions)?;
        if u64::try_from(size).ok() != u64::try_from(elements.len()).ok() {
            return Err(Error::Decode(format!(
                "array of dimensions {dimensions:?} holds {} element(s), want {size}",
                elements.len()
            )));
        }
        Ok(Self {
            dimensions,
            elements,
        })
    }

    /// Extent of each dimension, all positive.
    pub fn dimensions(&self) -> &[i64] {
        &self.dimensions
    }

    /// Number of dimensions.
    pub fn rank(&self) -> usize {
        self.dimensions.len()
    }

    /// The elements in row-major order.
    pub fn elements(&self) -> &[Value] {
        &self.elements
    }

    /// The element at a multi-index, one coordinate per dimension; `None` when
    /// the index has the wrong rank or a coordinate is outside its dimension.
    pub fn get(&self, index: &[i64]) -> Option<&Value> {
        row_major(&self.dimensions, index).and_then(|flat| self.elements.get(flat))
    }
}

/// A vector of numbers, each kept as the [`Magnitude`] the model computed:
/// one value, never a sequence of numbers.
///
/// A service advertising `structured_values` sends one as itself; an older
/// one sends an unsupported null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, PartialEq)]
pub struct Vector {
    /// The components, in order.
    pub components: Vec<Magnitude>,
}

impl Vector {
    /// Number of components.
    pub fn dimension(&self) -> usize {
        self.components.len()
    }
}

/// A vector whose components are quantities, each with its own unit:
/// `VectorOf((3.0, 4.0)) [m]` holds two metres. The units usually agree but
/// need not.
///
/// A service advertising `structured_values` sends one as itself; an older
/// one sends an unsupported null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, PartialEq)]
pub struct VectorQuantity {
    components: Vec<Quantity>,
}

impl VectorQuantity {
    /// Builds a vector quantity, refusing one with no components.
    pub fn new(components: Vec<Quantity>) -> Result<Self, Error> {
        if components.is_empty() {
            return Err(Error::Decode(
                "vector quantity has no components".to_owned(),
            ));
        }
        Ok(Self { components })
    }

    /// The components, at least one, in order.
    pub fn components(&self) -> &[Quantity] {
        &self.components
    }

    /// Number of components.
    pub fn dimension(&self) -> usize {
        self.components.len()
    }

    /// The one unit every component is written in, or `None` when they differ.
    pub fn unit(&self) -> Option<&str> {
        let first = &self.components[0].unit;
        self.components
            .iter()
            .all(|component| component.unit == *first)
            .then_some(first.as_str())
    }
}

/// A unique, unordered collection: a `Collections::Set`'s elements.
///
/// The service sends the members in its canonical order (numbers ascending,
/// then strings, and so on), each exactly once; two sets are equal when they
/// hold the same members whatever the order, judged by
/// [`Value::same_value`]. A service advertising `set_values` sends one as
/// itself; an older one sends an unsupported null, read as
/// [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug)]
pub struct Set {
    elements: Vec<Value>,
}

impl Set {
    /// Builds a set, refusing one that lists a member twice by
    /// [`Value::same_value`].
    pub fn new(elements: Vec<Value>) -> Result<Self, Error> {
        for (i, element) in elements.iter().enumerate() {
            if elements[..i].iter().any(|e| e.same_value(element)) {
                return Err(Error::Decode(format!(
                    "set lists a member twice: {element:?}"
                )));
            }
        }
        Ok(Self { elements })
    }

    /// The members, each once, in the order the service sent them.
    pub fn elements(&self) -> &[Value] {
        &self.elements
    }

    /// Number of members.
    pub fn len(&self) -> usize {
        self.elements.len()
    }

    /// Whether the set has no members.
    pub fn is_empty(&self) -> bool {
        self.elements.is_empty()
    }

    /// Whether `value` is a member, by [`Value::same_value`].
    pub fn contains(&self, value: &Value) -> bool {
        self.elements.iter().any(|e| e.same_value(value))
    }
}

impl PartialEq for Set {
    /// Order-insensitive: the same members in any order are the same set.
    fn eq(&self, other: &Self) -> bool {
        self.len() == other.len() && self.elements.iter().all(|e| other.contains(e))
    }
}

/// A tensor of quantities of any rank: its shape, and its components
/// flattened in row-major order, each a [`Quantity`] with its own unit.
///
/// A rank-one tensor stays a tensor, distinct from a [`VectorQuantity`]. A
/// service advertising `tensor_values` sends one as itself; an older one
/// sends an unsupported null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, PartialEq)]
pub struct TensorQuantity {
    dimensions: Vec<i64>,
    components: Vec<Quantity>,
}

impl TensorQuantity {
    /// Builds a tensor, checking that every dimension is positive and that
    /// the components fill the dimensions exactly.
    pub fn new(dimensions: Vec<i64>, components: Vec<Quantity>) -> Result<Self, Error> {
        let size = shape_size("tensor quantity", &dimensions)?;
        if u64::try_from(size).ok() != u64::try_from(components.len()).ok() {
            return Err(Error::Decode(format!(
                "tensor quantity of dimensions {dimensions:?} holds {} component(s), want {size}",
                components.len()
            )));
        }
        Ok(Self {
            dimensions,
            components,
        })
    }

    /// Extent of each dimension, all positive.
    pub fn dimensions(&self) -> &[i64] {
        &self.dimensions
    }

    /// Number of dimensions.
    pub fn rank(&self) -> usize {
        self.dimensions.len()
    }

    /// The components in row-major order.
    pub fn components(&self) -> &[Quantity] {
        &self.components
    }

    /// The component at a multi-index, one coordinate per dimension; `None`
    /// when the index has the wrong rank or a coordinate is outside its
    /// dimension.
    pub fn get(&self, index: &[i64]) -> Option<&Quantity> {
        row_major(&self.dimensions, index).and_then(|flat| self.components.get(flat))
    }

    /// The one unit every component is written in, or `None` when they differ
    /// (a rank-0 tensor has exactly one component, so always its unit).
    pub fn unit(&self) -> Option<&str> {
        let first = &self.components.first()?.unit;
        self.components
            .iter()
            .all(|component| component.unit == *first)
            .then_some(first.as_str())
    }
}

/// The element count a shape describes, refusing a non-positive extent or
/// one that overflows.
fn shape_size(what: &str, dimensions: &[i64]) -> Result<i64, Error> {
    let mut size: i64 = 1;
    for &extent in dimensions {
        if extent <= 0 {
            return Err(Error::Decode(format!(
                "{what} dimension is not positive: {extent}"
            )));
        }
        size = size
            .checked_mul(extent)
            .ok_or_else(|| Error::Decode(format!("{what} dimensions {dimensions:?} overflow")))?;
    }
    Ok(size)
}

/// The row-major offset of a multi-index, `None` when it is out of shape.
fn row_major(dimensions: &[i64], index: &[i64]) -> Option<usize> {
    if index.len() != dimensions.len() {
        return None;
    }
    let mut flat: i64 = 0;
    for (&coordinate, &extent) in index.iter().zip(dimensions) {
        if coordinate < 0 || coordinate >= extent {
            return None;
        }
        flat = flat * extent + coordinate;
    }
    usize::try_from(flat).ok()
}

/// A measurement unit held as a value by itself, with no magnitude: `SI::m`,
/// or `m / s` as an operation composed it.
///
/// A service advertising `measurement_refs` sends one as itself; an older one
/// sends an unsupported null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, PartialEq)]
pub struct MeasurementRef {
    /// Unit as written by the model (`km`), empty for one never written down.
    pub unit: String,
    /// What the unit reduces to; the service always sends it.
    pub unit_term: UnitTerm,
    /// FQN of the one declaration the unit names (`SI::kilometre`); `None` for
    /// a unit an operation composed.
    pub unit_id: Option<String>,
}

/// A calc held as a value: a calc definition, or a calc usage with an input no
/// read could supply, as `Sq` in `Fn(Sq, 3.0)` or the `f` of `in calc f {...}`.
///
/// It is the declaration it is a value of, which is its identity: two functions
/// are equal exactly when both fields are. A function closing over the bindings
/// of the behavior body it is declared in has no wire form; the service sends
/// it as an unsupported null, read as [`Error::UnsupportedValue`], as does a service without
/// `function_values` for every function.
#[derive(Clone, Debug, PartialEq, Eq, Hash)]
pub struct Function {
    /// FQN of the calc declaration (`Analysis::Sq`).
    pub calc_id: String,
    /// ID of the object the calc's feature names resolve against, for a calc
    /// usage read off a part (`holder.scale`); `None` for a function closing
    /// over no object.
    pub self_id: Option<i64>,
}

/// An element of the model held as an instance of its reflective metaclass:
/// what `x meta KerML::Feature`, or the last element of `x.metadata`,
/// evaluates to.
///
/// It is the element it reflects on, which is its identity: two metaobjects
/// are equal exactly when `element_id` is, whatever type each was cast to. Its
/// features (`declaredName`, `ownedFeature`, ...) are read in the model, not
/// carried. A service without `metaobject_values` sends an unsupported
/// null, read as [`Error::UnsupportedValue`], in its place.
#[derive(Clone, Debug, Eq)]
pub struct Metaobject {
    /// The id a client keeps for the element reflected on: its FQN
    /// (`Vehicle::seatBelt`), the positional id of an unnamed member
    /// (`Vehicle::@2`), or the element form's `@id` of an element the model
    /// synthesizes, such as a send's or accept's argument.
    pub element_id: String,
    /// FQN of the element's own reflective metaclass
    /// (`SysML::Systems::PartUsage`), not the type it was cast to.
    pub metaclass_id: String,
}

impl PartialEq for Metaobject {
    /// The element is the identity, whatever type each side was cast to.
    fn eq(&self, other: &Self) -> bool {
        self.element_id == other.element_id
    }
}

impl std::hash::Hash for Metaobject {
    fn hash<H: std::hash::Hasher>(&self, state: &mut H) {
        self.element_id.hash(state);
    }
}

/// A runtime value returned by the service.
#[derive(Clone, Debug, PartialEq)]
pub enum Value {
    /// Integer value within `i64`.
    Integer(i64),
    /// Integer value beyond `i64`.
    BigInteger(BigInteger),
    /// Exact Rational value no `f64` holds.
    Rational(Rational),
    /// Real value.
    Real(f64),
    /// Complex value.
    Complex(Complex),
    /// Boolean value.
    Boolean(bool),
    /// Text value.
    Text(String),
    /// Instance reference.
    InstanceRef(i64),
    /// Sequence value.
    Sequence(Vec<Value>),
    /// Quantity value.
    Quantity(Quantity),
    /// Enumeration literal value.
    EnumLiteral(EnumLiteral),
    /// Multidimensional array value.
    Array(Array),
    /// Numeric vector value.
    Vector(Vector),
    /// Vector of quantities.
    VectorQuantity(VectorQuantity),
    /// A bare measurement unit.
    MeasurementRef(MeasurementRef),
    /// A calc held as a value.
    Function(Function),
    /// A unique, unordered collection.
    Set(Set),
    /// A tensor of quantities of any rank.
    TensorQuantity(TensorQuantity),
    /// An element reflected on, under its own metaclass.
    Metaobject(Metaobject),
    /// Explicit null value.
    Null,
    /// A materialized feature with no value.
    Unset,
    /// A model-level result the model leaves open: a successful answer, not an error.
    Undetermined(Undetermined),
    /// A coordinate frame or measurement scale held as a value.
    CoordinateFrame(Box<CoordinateFrame>),
    /// A coordinate transformation held as a value.
    CoordinateTransformation(Box<CoordinateTransformation>),
    /// The unbounded value `*`, ordered above every finite magnitude.
    Infinity,
}

/// A model-level result the model leaves open (an unbound feature, an unfixed count),
/// distinct from [`Value::Unset`]. Sent by a service advertising `undetermined_value`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct Undetermined {
    /// Why the model fixes no answer: `"u has no value in the model"`.
    pub reason: String,
    /// Lower bound of the result's count as `MultiplicityInfo` spells it; empty when unknown.
    pub count_lower: String,
    /// Upper bound likewise: `"1"` for a scalar, `"*"` when unbounded.
    pub count_upper: String,
}

impl Value {
    /// Whether two values are the same value to the model, as the service
    /// judges a set's membership: numbers by value, so a whole [`Value::Real`]
    /// is the [`Value::Integer`] of its value and a [`Value::Complex`] on the
    /// real axis is its real part, exactly across the whole `i64` range; a
    /// sequence's order counts and a set's does not; a quantity is compared
    /// over its base units, so `1 [m]` is `100 [cm]` — exactly while integer
    /// magnitudes scale by whole factors — and one lacking a reduction is
    /// compared in its unit as written; a measurement reference is one
    /// reduction at one scale however spelt, except that a named unit of
    /// dimension one is only its own declaration (`rad` is not `sr`); an
    /// enumeration literal is its `literal_id`, whatever else describes it;
    /// [`Value::Null`], an empty sequence and an empty set are one value, the
    /// model's absent value however spelt. Every other arm compares as `==` does.
    pub fn same_value(&self, other: &Value) -> bool {
        if self.is_absent() || other.is_absent() {
            return self.is_absent() && other.is_absent();
        }
        match (self, other) {
            (
                Value::Integer(_)
                | Value::BigInteger(_)
                | Value::Rational(_)
                | Value::Real(_)
                | Value::Complex(_),
                _,
            ) => numbers_equal(self, other),
            (Value::Sequence(a), Value::Sequence(b)) => sequences_equal(a, b),
            (Value::Quantity(a), Value::Quantity(b)) => quantities_equal(a, b),
            (Value::Array(a), Value::Array(b)) => {
                a.dimensions == b.dimensions && sequences_equal(&a.elements, &b.elements)
            }
            (Value::Vector(a), Value::Vector(b)) => {
                a.components.len() == b.components.len()
                    && a.components
                        .iter()
                        .zip(&b.components)
                        .all(|(m, n)| magnitudes_equal(m, n))
            }
            (Value::VectorQuantity(a), Value::VectorQuantity(b)) => {
                components_equal(&a.components, &b.components)
            }
            (Value::TensorQuantity(a), Value::TensorQuantity(b)) => {
                a.dimensions == b.dimensions && components_equal(&a.components, &b.components)
            }
            (Value::MeasurementRef(a), Value::MeasurementRef(b)) => measurement_refs_equal(a, b),
            (Value::EnumLiteral(a), Value::EnumLiteral(b)) => a.literal_id == b.literal_id,
            _ => self == other,
        }
    }

    /// The model's absent value: a null, or a collection with no members.
    fn is_absent(&self) -> bool {
        match self {
            Value::Null => true,
            Value::Sequence(elements) => elements.is_empty(),
            Value::Set(set) => set.is_empty(),
            _ => false,
        }
    }
}

// One reduction at one scale (`SI::'m/s'` is `m/s`, `km/m` is `m/mm`); a named
// unit reducing to nothing is only the declaration it names.
fn measurement_refs_equal(a: &MeasurementRef, b: &MeasurementRef) -> bool {
    if !same_reduction(&a.unit_term, &b.unit_term) {
        return false;
    }
    if exponents(&a.unit_term).is_empty() && (a.unit_id.is_some() || b.unit_id.is_some()) {
        return a.unit_id == b.unit_id;
    }
    true
}

// One reduction: commensurable at one scale, however the ratio is written.
fn same_reduction(a: &UnitTerm, b: &UnitTerm) -> bool {
    commensurable(a, b)
        && !zero_scale(a)
        && !zero_scale(b)
        && a.scale_num * b.scale_den == b.scale_num * a.scale_den
}

fn numbers_equal(a: &Value, b: &Value) -> bool {
    let on_axis = |v: &Value| match v {
        Value::Complex(z) if z.imaginary == 0.0 => Some(Magnitude::Real(z.real)),
        Value::Integer(n) => Some(Magnitude::Integer(*n)),
        Value::BigInteger(n) => Some(Magnitude::BigInteger(n.clone())),
        Value::Rational(q) => Some(Magnitude::Rational(q.clone())),
        Value::Real(r) => Some(Magnitude::Real(*r)),
        _ => None,
    };
    match (on_axis(a), on_axis(b)) {
        (Some(x), Some(y)) => magnitudes_equal(&x, &y),
        _ => a == b,
    }
}

fn magnitudes_equal(a: &Magnitude, b: &Magnitude) -> bool {
    match (a, b) {
        (Magnitude::Integer(x), Magnitude::Integer(y)) => x == y,
        (Magnitude::BigInteger(x), Magnitude::BigInteger(y)) => x == y,
        (Magnitude::Real(x), Magnitude::Real(y)) => x == y,
        (Magnitude::Integer(n), Magnitude::Real(r))
        | (Magnitude::Real(r), Magnitude::Integer(n)) => real_is_int(*r, *n),
        (Magnitude::BigInteger(n), Magnitude::Real(r))
        | (Magnitude::Real(r), Magnitude::BigInteger(n)) => n.equals_real(*r),
        (Magnitude::Integer(_), Magnitude::BigInteger(_))
        | (Magnitude::BigInteger(_), Magnitude::Integer(_)) => false,
        (Magnitude::Rational(x), Magnitude::Rational(y)) => x == y,
        // A Rational meets a Real at Real precision, as the service compares them.
        (Magnitude::Rational(q), Magnitude::Real(r))
        | (Magnitude::Real(r), Magnitude::Rational(q)) => q.to_f64() == *r,
        // A rational is never whole, so it is no Integer.
        (Magnitude::Rational(_), _) | (_, Magnitude::Rational(_)) => false,
    }
}

// Whether `r` is exactly the integer `n`, never rounding `n`.
fn real_is_int(r: f64, n: i64) -> bool {
    r.fract() == 0.0
        && (-9_223_372_036_854_775_808.0..9_223_372_036_854_775_808.0).contains(&r)
        && r as i64 == n
}

fn sequences_equal(a: &[Value], b: &[Value]) -> bool {
    a.len() == b.len() && a.iter().zip(b).all(|(x, y)| x.same_value(y))
}

// As the service judges it: over the base units when both carry a reduction,
// exactly while integer magnitudes scale by whole factors.
fn quantities_equal(a: &Quantity, b: &Quantity) -> bool {
    let (Some(x), Some(y)) = (&a.unit_term, &b.unit_term) else {
        return magnitudes_equal(&a.magnitude, &b.magnitude)
            && a.unit == b.unit
            && a.unit_term == b.unit_term;
    };
    if !commensurable(x, y) || zero_scale(x) || zero_scale(y) {
        return false;
    }
    if let (Some(m), Some(n)) = (exact_base_magnitude(a), exact_base_magnitude(b)) {
        return m == n;
    }
    base_magnitude(&a.magnitude, x) == base_magnitude(&b.magnitude, y)
}

// The base unit exponents, repeated units summed and cancelled ones dropped.
fn exponents(term: &UnitTerm) -> HashMap<&str, f64> {
    let mut totals: HashMap<&str, f64> = HashMap::new();
    for factor in &term.factors {
        *totals.entry(factor.unit_id.as_str()).or_insert(0.0) += factor.exponent;
    }
    totals.retain(|_, exponent| *exponent != 0.0);
    totals
}

fn commensurable(a: &UnitTerm, b: &UnitTerm) -> bool {
    exponents(a) == exponents(b)
}

fn zero_scale(term: &UnitTerm) -> bool {
    term.scale_num == 0.0 || term.scale_den == 0.0
}

fn base_magnitude(magnitude: &Magnitude, term: &UnitTerm) -> f64 {
    let m = match magnitude {
        Magnitude::Integer(n) => *n as f64,
        Magnitude::BigInteger(n) => n.to_f64(),
        Magnitude::Rational(q) => q.to_f64(),
        Magnitude::Real(r) => *r,
    };
    m * term.scale_num / term.scale_den
}

// The base magnitude as an exact rational (numerator, denominator), while an
// integer or rational magnitude scales by whole factors that fit.
fn exact_base_magnitude(q: &Quantity) -> Option<ExactRational> {
    let (n, d): (i128, i128) = match &q.magnitude {
        Magnitude::Integer(n) => (i128::from(*n), 1),
        Magnitude::Rational(r) => (r.numerator().parse().ok()?, r.denominator().parse().ok()?),
        _ => return None,
    };
    let term = q.unit_term.as_ref()?;
    let num = i128::from(whole(term.scale_num)?);
    let den = i128::from(whole(term.scale_den)?);
    Some(ExactRational::new(n.checked_mul(num)?, d.checked_mul(den)?))
}

fn whole(scale: f64) -> Option<i64> {
    (scale.fract() == 0.0
        && (-9_223_372_036_854_775_808.0..9_223_372_036_854_775_808.0).contains(&scale))
    .then_some(scale as i64)
}

#[derive(Clone, Copy, Debug, PartialEq)]
struct ExactRational {
    num: i128,
    den: i128,
}

impl ExactRational {
    fn new(num: i128, den: i128) -> Self {
        let g = gcd(num.unsigned_abs(), den.unsigned_abs()) as i128;
        let sign = if den < 0 { -1 } else { 1 };
        Self {
            num: sign * num / g,
            den: sign * den / g,
        }
    }
}

fn gcd(mut a: u128, mut b: u128) -> u128 {
    while b != 0 {
        (a, b) = (b, a % b);
    }
    a.max(1)
}

fn components_equal(a: &[Quantity], b: &[Quantity]) -> bool {
    a.len() == b.len() && a.iter().zip(b).all(|(x, y)| quantities_equal(x, y))
}

impl TryFrom<wire::Value> for Value {
    type Error = Error;

    fn try_from(value: wire::Value) -> Result<Self, Error> {
        value_from_wire(value)
    }
}

pub(crate) fn value_from_wire(value: wire::Value) -> Result<Value, Error> {
    let Some(kind) = value.kind else {
        return Err(Error::Decode("Value has no kind".to_owned()));
    };
    match kind {
        wire::value::Kind::IntValue(v) => Ok(Value::Integer(v)),
        wire::value::Kind::BigIntValue(v) => Ok(Value::BigInteger(BigInteger::parse(&v)?)),
        wire::value::Kind::RationalValue(v) => Ok(Value::Rational(rational_from_wire(&v)?)),
        wire::value::Kind::RealValue(v) => Ok(Value::Real(v)),
        wire::value::Kind::Complex(v) => Ok(Value::Complex(Complex {
            real: v.real,
            imaginary: v.imaginary,
        })),
        wire::value::Kind::BoolValue(v) => Ok(Value::Boolean(v)),
        wire::value::Kind::StringValue(v) => Ok(Value::Text(v)),
        wire::value::Kind::InstanceId(v) => Ok(Value::InstanceRef(v)),
        wire::value::Kind::Sequence(v) => Ok(Value::Sequence(
            v.elements
                .into_iter()
                .map(value_from_wire)
                .collect::<Result<_, _>>()?,
        )),
        wire::value::Kind::Null(reason) if !reason.is_empty() => {
            Err(Error::UnsupportedValue(reason))
        }
        wire::value::Kind::Null(_) => Ok(Value::Null),
        wire::value::Kind::Quantity(v) => Ok(Value::Quantity(quantity_from_wire(v)?)),
        wire::value::Kind::Array(v) => Ok(Value::Array(Array::new(
            v.dimensions,
            v.elements
                .into_iter()
                .map(value_from_wire)
                .collect::<Result<_, _>>()?,
        )?)),
        wire::value::Kind::Vector(v) => Ok(Value::Vector(Vector {
            components: v
                .components
                .into_iter()
                .map(|component| match component.kind {
                    Some(wire::value::Kind::IntValue(value)) => Ok(Magnitude::Integer(value)),
                    Some(wire::value::Kind::BigIntValue(value)) => {
                        Ok(Magnitude::BigInteger(BigInteger::parse(&value)?))
                    }
                    Some(wire::value::Kind::RationalValue(value)) => {
                        Ok(Magnitude::Rational(rational_from_wire(&value)?))
                    }
                    Some(wire::value::Kind::RealValue(value)) => Ok(Magnitude::Real(value)),
                    other => Err(Error::Decode(format!(
                        "vector component is not a number: {}",
                        other.as_ref().map_or("no kind", kind_name)
                    ))),
                })
                .collect::<Result<_, _>>()?,
        })),
        wire::value::Kind::VectorQuantity(v) => Ok(Value::VectorQuantity(VectorQuantity::new(
            v.components
                .into_iter()
                .map(quantity_from_wire)
                .collect::<Result<_, _>>()?,
        )?)),
        wire::value::Kind::MeasurementRef(v) => {
            Ok(Value::MeasurementRef(measurement_ref_from_wire(v)?))
        }
        wire::value::Kind::Function(v) => {
            if v.calc_id.is_empty() {
                return Err(Error::Decode("a function names no calc".to_owned()));
            }
            Ok(Value::Function(Function {
                calc_id: v.calc_id,
                self_id: (v.self_id != 0).then_some(v.self_id),
            }))
        }
        wire::value::Kind::Set(v) => Ok(Value::Set(Set::new(
            v.elements
                .into_iter()
                .map(value_from_wire)
                .collect::<Result<_, _>>()?,
        )?)),
        wire::value::Kind::TensorQuantity(v) => Ok(Value::TensorQuantity(TensorQuantity::new(
            v.dimensions,
            v.components
                .into_iter()
                .map(quantity_from_wire)
                .collect::<Result<_, _>>()?,
        )?)),
        wire::value::Kind::Metaobject(v) => {
            if v.element_id.is_empty() {
                return Err(Error::Decode("a metaobject names no element".to_owned()));
            }
            Ok(Value::Metaobject(Metaobject {
                element_id: v.element_id,
                metaclass_id: v.metaclass_id,
            }))
        }
        wire::value::Kind::EnumLiteral(v) => Ok(Value::EnumLiteral(EnumLiteral {
            literal_id: v.literal_id,
            enumeration_id: v.enumeration_id,
            name: v.name,
            value: match v.value {
                Some(scalar) => Some(Box::new(value_from_wire(*scalar)?)),
                None => None,
            },
        })),
        wire::value::Kind::Unset(_) => Ok(Value::Unset),
        wire::value::Kind::Undetermined(v) => {
            let (count_lower, count_upper) =
                v.count.map(|c| (c.lower, c.upper)).unwrap_or_default();
            Ok(Value::Undetermined(Undetermined {
                reason: v.reason,
                count_lower,
                count_upper,
            }))
        }
        wire::value::Kind::CoordinateFrame(v) => {
            Ok(Value::CoordinateFrame(Box::new(frame_from_wire(*v)?)))
        }
        wire::value::Kind::CoordinateTransformation(v) => Ok(Value::CoordinateTransformation(
            Box::new(transformation_from_wire(*v)?),
        )),
        // Only an asserted arm carries the unbounded value.
        wire::value::Kind::Infinity(asserted) => {
            if !asserted {
                return Err(Error::Decode(
                    "the infinity arm states no value unless it is true".to_owned(),
                ));
            }
            Ok(Value::Infinity)
        }
    }
}

/// The wire field name of a `Value` arm, for messages about a misplaced one.
fn kind_name(kind: &wire::value::Kind) -> &'static str {
    match kind {
        wire::value::Kind::IntValue(_) => "int_value",
        wire::value::Kind::BigIntValue(_) => "big_int_value",
        wire::value::Kind::RationalValue(_) => "rational_value",
        wire::value::Kind::RealValue(_) => "real_value",
        wire::value::Kind::BoolValue(_) => "bool_value",
        wire::value::Kind::StringValue(_) => "string_value",
        wire::value::Kind::InstanceId(_) => "instance_id",
        wire::value::Kind::Sequence(_) => "sequence",
        wire::value::Kind::Null(_) => "null",
        wire::value::Kind::Quantity(_) => "quantity",
        wire::value::Kind::EnumLiteral(_) => "enum_literal",
        wire::value::Kind::Unset(_) => "unset",
        wire::value::Kind::Undetermined(_) => "undetermined",
        wire::value::Kind::Infinity(_) => "infinity",
        wire::value::Kind::Complex(_) => "complex",
        wire::value::Kind::Array(_) => "array",
        wire::value::Kind::Vector(_) => "vector",
        wire::value::Kind::VectorQuantity(_) => "vector_quantity",
        wire::value::Kind::MeasurementRef(_) => "measurement_ref",
        wire::value::Kind::Function(_) => "function",
        wire::value::Kind::Set(_) => "set",
        wire::value::Kind::TensorQuantity(_) => "tensor_quantity",
        wire::value::Kind::Metaobject(_) => "metaobject",
        wire::value::Kind::CoordinateFrame(_) => "coordinate_frame",
        wire::value::Kind::CoordinateTransformation(_) => "coordinate_transformation",
    }
}

pub(crate) fn measurement_ref_from_wire(v: wire::MeasurementRef) -> Result<MeasurementRef, Error> {
    let Some(term) = v.unit_term else {
        if v.unit.is_empty() && v.unit_id.is_empty() {
            return Err(Error::Decode(
                "a measurement reference names no unit".to_owned(),
            ));
        }
        let named = if v.unit.is_empty() {
            &v.unit_id
        } else {
            &v.unit
        };
        return Err(Error::Decode(format!(
            "a measurement reference {named} has no reduction to base units"
        )));
    };
    Ok(MeasurementRef {
        unit: v.unit,
        unit_term: unit_term_from_wire(term),
        unit_id: (!v.unit_id.is_empty()).then_some(v.unit_id),
    })
}

fn unit_term_from_wire(term: wire::UnitTerm) -> UnitTerm {
    UnitTerm {
        scale_num: term.scale_num,
        scale_den: term.scale_den,
        factors: term
            .factors
            .into_iter()
            .map(|factor| UnitFactor {
                unit_id: factor.unit_id,
                exponent: factor.exponent,
            })
            .collect(),
    }
}

pub(crate) fn rational_from_wire(v: &wire::Rational) -> Result<Rational, Error> {
    Rational::parse_canonical(&v.numerator, &v.denominator)
}

pub(crate) fn rational_to_wire(q: &Rational) -> wire::Rational {
    wire::Rational {
        numerator: q.numerator().to_owned(),
        denominator: q.denominator().to_owned(),
    }
}

pub(crate) fn quantity_from_wire(v: wire::Quantity) -> Result<Quantity, Error> {
    let magnitude = match v.magnitude {
        Some(wire::quantity::Magnitude::IntMagnitude(value)) => Magnitude::Integer(value),
        Some(wire::quantity::Magnitude::BigIntMagnitude(value)) => {
            Magnitude::BigInteger(BigInteger::parse(&value)?)
        }
        Some(wire::quantity::Magnitude::RationalMagnitude(value)) => {
            Magnitude::Rational(rational_from_wire(&value)?)
        }
        Some(wire::quantity::Magnitude::RealMagnitude(value)) => Magnitude::Real(value),
        None => return Err(Error::Decode("Quantity has no magnitude".to_owned())),
    };
    Ok(Quantity {
        magnitude,
        unit: v.unit,
        unit_term: v.unit_term.map(unit_term_from_wire),
        value_type: v.value_type,
    })
}

/// Options for looking a symbol up.
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct SymbolOptions {
    /// List the members inherited from standard-library content too, which are
    /// otherwise only counted by [`Symbol::withheld_library_members`]. Needs the
    /// `symbol_members` capability.
    pub include_library_members: bool,
    /// With [`Lookup::Either`] only: take the string as one the service reported rather than
    /// resolving it from the root namespace; a declared name still comes first.
    pub by_reported_id: bool,
    /// What the string names. [`Lookup::Either`], the default, is the legacy form.
    pub lookup: Lookup,
    /// The metamodel properties to derive on the symbol, by specification name (`ownedElement`),
    /// read back with [`Symbol::properties`]. None is derived when this is empty, which keeps a
    /// plain lookup cheap. Needs the `symbol_derived_reads` capability.
    pub properties: Vec<String>,
    /// Include the relationships the metamodel implies in the derived properties. Needs the
    /// `symbol_derived_reads` capability and, with `properties` named, `element_properties_implied`.
    pub include_implied: bool,
    /// Report every direct and indirect supertype in [`Symbol::all_supertypes`]. Needs the
    /// `symbol_derived_reads` capability.
    pub all_supertypes: bool,
    /// The id of the type the symbol is read as a member of; empty asks for none. A feature
    /// then states its direction ([`Symbol::direction`]) relative to that
    /// type, as KerML `Type::directionOf` gives it: reversed where a conjugated port typing
    /// lies between. Needs the `symbol_member_direction` capability.
    pub member_of: String,
}

impl SymbolOptions {
    /// Options looking a symbol up by an id the service reported, and by nothing else.
    pub(crate) fn element_id() -> Self {
        Self {
            lookup: Lookup::ElementId,
            ..Self::default()
        }
    }
}

/// What the one string of a lookup names: a qualified name and an id can be spelled alike
/// (a member `'@3'` beside the unnamed member `Owner::@3`), so a lookup states which it is.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum Lookup {
    /// The legacy form, one string for either kind: a declared name first, then an id, so
    /// a declaration shadows the element an id of its spelling was reported for.
    #[default]
    Either,
    /// A qualified name, resolved from the root namespace; never read as an id.
    QualifiedName,
    /// An id the service reported for an element, whatever its visibility; never read as
    /// a name.
    ElementId,
}

impl Lookup {
    /// The kind as the request states it.
    pub(crate) fn wire(self) -> wire::LookupKind {
        match self {
            Self::Either => wire::LookupKind::Unspecified,
            Self::QualifiedName => wire::LookupKind::QualifiedName,
            Self::ElementId => wire::LookupKind::ElementId,
        }
    }
}

/// How an element's properties are read: what the string names, and over which model.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub struct ElementRead {
    /// What the element string names.
    pub lookup: Lookup,
    /// Read the model with its implied relationships included as elements; needs
    /// `element_properties_implied`.
    pub include_implied: bool,
}

/// One member of a symbol, own or inherited.
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct Member {
    /// Fully qualified identifier.
    pub id: String,
    /// Short name.
    pub name: String,
    /// Service symbol kind.
    pub kind: String,
    /// Whether the member is inherited rather than declared by the symbol.
    pub inherited: bool,
    /// The type the member is inherited from, when it is.
    pub inherited_from: Option<String>,
    /// Whether the member is declared in standard-library content.
    pub library: bool,
}

impl Member {
    fn from_wire(wire: &wire::MemberInfo) -> Self {
        Self {
            id: wire.id.clone(),
            name: wire.name.clone(),
            kind: wire.kind.clone(),
            inherited: wire.inherited,
            inherited_from: (!wire.inherited_from.is_empty()).then(|| wire.inherited_from.clone()),
            library: wire.library,
        }
    }
}

/// The value part of a feature's declaration (KerML `FeatureValue`).
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct DeclaredValue {
    /// Whether the value is written with `default`; otherwise it is bound.
    pub is_default: bool,
    /// Whether the value is written with `:=`.
    pub is_initial: bool,
    /// The value expression's element id.
    pub expression_id: String,
}

/// One comment, documentation or textual representation an element owns about itself.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct Annotation {
    /// The annotating element's id.
    pub id: String,
    /// The body text.
    pub body: String,
    /// The locale of a comment or documentation; empty when none is written.
    pub locale: String,
    /// The language of a textual representation; empty otherwise.
    pub language: String,
}

impl Annotation {
    fn from_wire(annotation: &wire::AnnotationInfo) -> Self {
        Self {
            id: annotation.id.clone(),
            body: annotation.body.clone(),
            locale: annotation.locale.clone(),
            language: annotation.language.clone(),
        }
    }
}

/// A symbol in a parsed model.
#[derive(Clone, Debug)]
pub struct Symbol {
    wire: wire::SymbolInfo,
    excluded_documents: Vec<ExcludedDocument>,
    connection: Arc<crate::connection::ConnectionInner>,
    model_hash: String,
}

impl Symbol {
    pub(crate) fn new(
        wire: wire::SymbolInfo,
        connection: Arc<crate::connection::ConnectionInner>,
        model_hash: String,
    ) -> Self {
        Self {
            wire,
            excluded_documents: Vec::new(),
            connection,
            model_hash,
        }
    }
    pub(crate) fn with_excluded_documents(mut self, excluded: Vec<wire::ExcludedDocument>) -> Self {
        self.excluded_documents = excluded
            .into_iter()
            .map(|d| ExcludedDocument {
                document: d.document,
                error: d.error,
            })
            .collect();
        self
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::SymbolInfo {
        &self.wire
    }
    /// Fully qualified identifier.
    pub fn id(&self) -> &str {
        &self.wire.id
    }
    /// Short name.
    pub fn name(&self) -> &str {
        &self.wire.name
    }
    /// Service symbol kind.
    pub fn kind(&self) -> &str {
        &self.wire.kind
    }
    /// Hash of the model the symbol belongs to.
    pub fn model_hash(&self) -> &str {
        &self.model_hash
    }
    /// The direction a feature states (`in`, `out`, `inout`); empty when it states none. It is
    /// the direction as written, unless the symbol was read as a member of a type
    /// ([`SymbolOptions::member_of`], [`Self::member_symbols`]), which gives it relative to
    /// that type.
    pub fn direction(&self) -> &str {
        self.wire
            .metadata
            .get("direction")
            .map_or("", String::as_str)
    }
    pub(crate) fn connection(&self) -> Connection {
        Connection {
            inner: self.connection.clone(),
        }
    }
    /// Every member, own then inherited, as the service enumerated them; standard-library
    /// members appear only when the symbol was looked up with `include_library_members`.
    pub fn members(&self) -> Vec<Member> {
        self.wire.members.iter().map(Member::from_wire).collect()
    }
    /// The members declared by the symbol itself.
    pub fn own_members(&self) -> Vec<Member> {
        self.members()
            .into_iter()
            .filter(|m| !m.inherited)
            .collect()
    }
    /// The members inherited from the symbol's supertypes.
    pub fn inherited_members(&self) -> Vec<Member> {
        self.members().into_iter().filter(|m| m.inherited).collect()
    }
    /// How many standard-library members were left out of [`Self::members`].
    pub fn withheld_library_members(&self) -> i32 {
        self.wire.withheld_library_members
    }
    /// The short name the declaration writes; empty when it writes none. This and the other
    /// written facts are filled under the `symbol_written_facts` capability.
    pub fn short_name(&self) -> &str {
        &self.wire.short_name
    }
    /// The id of the owning element; empty for a document's top-level element.
    pub fn owner_id(&self) -> &str {
        &self.wire.owner_id
    }
    /// The element's metaclass, as `PartUsage`.
    pub fn metaclass(&self) -> &str {
        &self.wire.metaclass
    }
    /// Whether the element is an individual; `None` where its metaclass has no such feature.
    pub fn is_individual(&self) -> Option<bool> {
        self.wire.is_individual
    }
    /// Whether the feature is composite; `None` where the metaclass has no such feature.
    pub fn is_composite(&self) -> Option<bool> {
        self.wire.is_composite
    }
    /// Whether the usage is referential; `None` where the metaclass has no such feature.
    pub fn is_reference(&self) -> Option<bool> {
        self.wire.is_reference
    }
    /// Whether the feature is an end; `None` where the metaclass has no such feature.
    pub fn is_end(&self) -> Option<bool> {
        self.wire.is_end
    }
    /// The value the feature's declaration writes, when it writes one.
    pub fn declared_value(&self) -> Option<DeclaredValue> {
        self.wire.value.as_ref().map(|v| DeclaredValue {
            is_default: v.is_default,
            is_initial: v.is_initial,
            expression_id: v.expression_id.clone(),
        })
    }
    /// The documentation the element owns, in declaration order.
    pub fn documentation(&self) -> Vec<Annotation> {
        self.wire
            .documentation
            .iter()
            .map(Annotation::from_wire)
            .collect()
    }
    /// The comments the element owns about itself, in declaration order.
    pub fn comments(&self) -> Vec<Annotation> {
        self.wire
            .comments
            .iter()
            .map(Annotation::from_wire)
            .collect()
    }
    /// The textual representations the element owns, in declaration order.
    pub fn textual_representations(&self) -> Vec<Annotation> {
        self.wire
            .textual_representations
            .iter()
            .map(Annotation::from_wire)
            .collect()
    }
    /// What a comment, documentation, textual representation or metadata usage annotates.
    pub fn annotated_element_ids(&self) -> &[String] {
        &self.wire.annotated_element_ids
    }
    /// Whether the element is an annotating element.
    pub fn annotating(&self) -> bool {
        self.wire.annotating
    }
    /// The metamodel properties [`SymbolOptions::properties`] named, in the order asked;
    /// empty when the lookup named none.
    pub fn properties(&self) -> Vec<ElementProperty> {
        self.wire
            .properties
            .iter()
            .cloned()
            .map(element_property_of)
            .collect()
    }
    /// The entry for the named property, when the lookup asked for it.
    pub fn property(&self, name: &str) -> Option<ElementProperty> {
        self.wire
            .properties
            .iter()
            .find(|p| p.name == name)
            .cloned()
            .map(element_property_of)
    }
    /// Every direct and indirect supertype, when [`SymbolOptions::all_supertypes`] asked.
    pub fn all_supertypes(&self) -> Vec<TypeRef> {
        self.wire
            .all_supertypes
            .iter()
            .cloned()
            .map(TypeRef::from)
            .collect()
    }
    /// The documents [`Self::properties`] were derived without, each with why.
    pub fn excluded_documents(&self) -> &[ExcludedDocument] {
        &self.excluded_documents
    }
    /// Child symbols, fetched lazily from the service; one it cannot resolve is left out.
    /// Each is read as this symbol's member, as [`Self::member_symbols`] describes.
    pub fn children(&self) -> Result<Vec<Symbol>, Error> {
        self.fetch_symbols(&self.wire.child_ids)
    }
    /// Every member the service listed, own then inherited, fetched lazily; the children where
    /// it lists none: a service without `symbol_members`, or the root of a document, whose
    /// declarations are its children. One it cannot resolve is
    /// left out. Each is read as this symbol's member, so a feature states its direction
    /// relative to this symbol: reversed where a conjugated port typing lies between
    /// (`port p : ~P` reads `P`'s `out` feature as `in`). A service without
    /// `symbol_member_direction` states the declared direction.
    pub fn member_symbols(&self) -> Result<Vec<Symbol>, Error> {
        if self.wire.members.is_empty()
            || !self
                .connection()
                .capabilities()
                .has(CAPABILITY_SYMBOL_MEMBERS)
        {
            return self.children();
        }
        let ids: Vec<String> = self
            .wire
            .members
            .iter()
            .map(|member| member.id.clone())
            .collect();
        self.fetch_symbols(&ids)
    }
    /// Ids of the metadata usages annotating the symbol: its own prefix and body ones, then
    /// the `about` ones written elsewhere, which [`Self::children`] leaves out.
    pub fn annotating_metadata_ids(&self) -> &[String] {
        &self.wire.annotating_metadata_ids
    }
    /// The metadata usages annotating the symbol, fetched lazily; one it cannot resolve is
    /// left out. Needs the `symbol_annotating_metadata` capability.
    pub fn annotating_metadata(&self) -> Result<Vec<Symbol>, Error> {
        self.connection().capabilities().require(
            CAPABILITY_SYMBOL_ANNOTATING_METADATA,
            upgrade_remedy(CAPABILITY_SYMBOL_ANNOTATING_METADATA),
        )?;
        self.fetch_symbols(&self.wire.annotating_metadata_ids)
    }
    fn fetch_symbols(&self, ids: &[String]) -> Result<Vec<Symbol>, Error> {
        let mut options = SymbolOptions::element_id();
        if self
            .connection()
            .capabilities()
            .has(CAPABILITY_SYMBOL_MEMBER_DIRECTION)
        {
            options.member_of = self.wire.id.clone();
        }
        let mut children = Vec::with_capacity(ids.len());
        for id in ids {
            match self.connection().get_symbol(&self.model_hash, id, &options) {
                Ok(child) => children.push(child),
                Err(Error::Model(_)) => {}
                Err(error) => return Err(error),
            }
        }
        Ok(children)
    }
}

/// An instantiated model object.
/// How one instance in a graph was first reached from the graph's root (`instance_paths`).
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct InstanceReach {
    /// Runtime identity of the owning/parent instance.
    pub instance_id: i64,
    /// Feature name walked from `instance_id` to reach this object.
    pub feature_name: String,
    /// Qualified symbol id of that feature.
    pub feature_symbol_id: String,
    /// Zero-based index within a multi-valued feature.
    pub index: i32,
    /// Root-relative path to this instance (for example `powertrain.engine`).
    pub path: String,
}

impl From<wire::InstanceReach> for InstanceReach {
    fn from(wire: wire::InstanceReach) -> Self {
        Self {
            instance_id: wire.instance_id,
            feature_name: wire.feature_name,
            feature_symbol_id: wire.feature_symbol_id,
            index: wire.index,
            path: wire.path,
        }
    }
}

/// An object held on its own in the model's population (created by `Instantiate`).
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct InstanceRoot {
    /// Runtime identity of the root object.
    pub instance_id: i64,
    /// Symbol identifier it was instantiated under.
    pub symbol_id: String,
}

impl From<wire::InstanceRoot> for InstanceRoot {
    fn from(wire: wire::InstanceRoot) -> Self {
        Self {
            instance_id: wire.instance_id,
            symbol_id: wire.symbol_id,
        }
    }
}

/// One feature step along a root-relative [`InstancePath`].
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct InstancePathStep {
    /// Feature name walked at this step.
    pub feature_name: String,
    /// Qualified symbol id of that feature.
    pub feature_symbol_id: String,
    /// Zero-based index within a multi-valued feature.
    pub index: i32,
    /// Runtime identity of the object reached by this step.
    pub instance_id: i64,
}

impl From<wire::InstancePathStep> for InstancePathStep {
    fn from(wire: wire::InstancePathStep) -> Self {
        Self {
            feature_name: wire.feature_name,
            feature_symbol_id: wire.feature_symbol_id,
            index: wire.index,
            instance_id: wire.instance_id,
        }
    }
}

/// One root-relative usage path reaching an object in the model's population.
#[derive(Clone, Debug, Eq, PartialEq)]
pub struct InstancePath {
    /// The population root this path starts from.
    pub root: Option<InstanceRoot>,
    /// The steps joined as an object path; empty when the object is the root itself.
    pub path: String,
    /// Each feature walked from `root` to the target object.
    pub steps: Vec<InstancePathStep>,
}

impl From<wire::InstancePath> for InstancePath {
    fn from(wire: wire::InstancePath) -> Self {
        Self {
            root: wire.root.map(InstanceRoot::from),
            path: wire.path,
            steps: wire.steps.into_iter().map(InstancePathStep::from).collect(),
        }
    }
}

/// Every root-relative path reaching one object (`InstancePaths` RPC).
#[derive(Clone, Debug)]
pub struct InstancePaths {
    /// Root-relative paths in the service's traversal order.
    pub paths: Vec<InstancePath>,
    /// True when the service cut the search short (path limit or depth bound).
    pub truncated: bool,
    /// Diagnostics reported alongside the answer.
    pub diagnostics: Vec<Diagnostic>,
    wire: wire::InstancePathsResponse,
}

impl InstancePaths {
    pub(crate) fn from_wire(wire: wire::InstancePathsResponse) -> Self {
        let paths = wire.paths.iter().cloned().map(InstancePath::from).collect();
        let diagnostics = wire
            .diagnostics
            .iter()
            .cloned()
            .map(Diagnostic::from)
            .collect();
        Self {
            paths,
            truncated: wire.truncated,
            diagnostics,
            wire,
        }
    }

    /// The `InstancePathsResponse` this was built from.
    pub fn wire(&self) -> &wire::InstancePathsResponse {
        &self.wire
    }
}

/// Diagnostic codes indicating that an instantiated object graph was cut short.
pub const GRAPH_CUTOFF_CODES: &[&str] = &[
    "graph-object-bound",
    "graph-depth-bound",
    "graph-recursive-type",
];

/// One instantiated object in a model's object graph.
#[derive(Clone, Debug)]
pub struct Instance {
    wire: wire::Instance,
    features: HashMap<String, FeatureValue>,
    reached_by: Option<InstanceReach>,
}

impl Instance {
    pub(crate) fn from_wire(wire: wire::Instance) -> Result<Self, Error> {
        let features = wire
            .feature_values
            .iter()
            .map(|(name, value)| {
                FeatureValue::from_wire(value.clone()).map(|item| (name.clone(), item))
            })
            .collect::<Result<_, _>>()?;
        let reached_by = wire.reached_by.clone().map(InstanceReach::from);
        Ok(Self {
            wire,
            features,
            reached_by,
        })
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::Instance {
        &self.wire
    }
    /// Runtime identity.
    pub fn id(&self) -> i64 {
        self.wire.id
    }
    /// Fully qualified type identifier.
    pub fn type_symbol_id(&self) -> &str {
        &self.wire.type_symbol_id
    }
    /// Feature values keyed by feature name.
    pub fn feature_values(&self) -> &HashMap<String, FeatureValue> {
        &self.features
    }
    /// One feature value, if present.
    pub fn feature(&self, name: &str) -> Option<&FeatureValue> {
        self.features.get(name)
    }
    /// How this instance was first reached from the graph's root; `None` for the root itself
    /// or from a service without `instance_paths`.
    pub fn reached_by(&self) -> Option<&InstanceReach> {
        self.reached_by.as_ref()
    }
    /// Runtime identity of the instance that owns/reached this one, if any.
    pub fn owner_id(&self) -> Option<i64> {
        self.reached_by.as_ref().map(|reach| reach.instance_id)
    }
    /// Root-relative path to this instance, if reported.
    pub fn path(&self) -> Option<&str> {
        self.reached_by.as_ref().map(|reach| reach.path.as_str())
    }
}

/// A value held by one instance feature.
#[derive(Clone, Debug)]
pub struct FeatureValue {
    wire: wire::FeatureValue,
    value: Option<Value>,
    values: Vec<Value>,
    unsupported: Option<String>,
}

impl FeatureValue {
    fn from_wire(wire: wire::FeatureValue) -> Result<Self, Error> {
        let decoded = wire
            .value
            .clone()
            .map(value_from_wire)
            .transpose()
            .and_then(|value| {
                let values = wire
                    .values
                    .iter()
                    .cloned()
                    .map(value_from_wire)
                    .collect::<Result<Vec<_>, _>>()?;
                Ok((value, values))
            });
        let ((value, values), unsupported) = match decoded {
            Ok(decoded) => (decoded, None),
            Err(Error::UnsupportedValue(reason)) => ((None, Vec::new()), Some(reason)),
            Err(error) => return Err(error),
        };
        Ok(Self {
            wire,
            value,
            values,
            unsupported,
        })
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::FeatureValue {
        &self.wire
    }
    /// Feature name.
    pub fn name(&self) -> &str {
        &self.wire.feature_name
    }
    /// Single-valued feature value.
    pub fn value(&self) -> Option<&Value> {
        self.value.as_ref()
    }
    /// Multi-valued feature values.
    pub fn values(&self) -> &[Value] {
        &self.values
    }
    /// Whether the feature was materialized.
    pub fn materialized(&self) -> bool {
        self.wire.materialized
    }
    /// In-band evaluation error for this feature, or why its value could not be sent.
    pub fn error(&self) -> Option<&str> {
        (!self.wire.error.is_empty())
            .then_some(self.wire.error.as_str())
            .or(self.unsupported.as_deref())
    }
    /// Number of order-dependent writes contributing to this feature value (`order_dependence`);
    /// 0 when nothing order-dependent wrote it.
    pub fn order_dependent(&self) -> i32 {
        self.wire.order_dependent
    }
    /// Whether this feature value was written by an order-dependent choice (`order_dependence`).
    pub fn is_order_dependent(&self) -> bool {
        self.wire.order_dependent > 0
    }
}

/// Options for evaluating an expression.
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct EvalOptions {
    /// Optional context symbol identifier.
    pub context: Option<String>,
    /// Optional subject symbol identifier.
    pub subject: Option<String>,
    /// The unit system computed quantities are reported in (`sysml -unit-system`): `si` or
    /// `us-customary`; `None` reports them as computed. Needs the `unit_system` capability.
    pub unit_system: Option<String>,
}

/// An evaluated expression and its wire response.
#[derive(Clone, Debug)]
pub struct Evaluation {
    /// Decoded expression result.
    pub result: Value,
    wire: wire::EvaluateResponse,
}

impl Evaluation {
    pub(crate) fn new(result: Value, wire: wire::EvaluateResponse) -> Self {
        Self { result, wire }
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::EvaluateResponse {
        &self.wire
    }
}

/// What the service answered a model was parsed with; for conformance tooling and debugging.
#[derive(Clone, Debug)]
pub enum ModelResponse {
    /// A single file or inline content, parsed by `ParseFile`.
    File(Box<wire::ParseFileResponse>),
    /// Several documents, parsed by `ParseSources`.
    Sources(wire::ParseSourcesResponse),
    /// A handle for a hash obtained elsewhere; nothing was parsed.
    Hash,
}

/// A parsed model.
#[derive(Clone, Debug)]
pub struct Model {
    response: ModelResponse,
    hash: String,
    roots: Vec<Symbol>,
    documents: Vec<String>,
    affected: Vec<String>,
    source_path: Option<PathBuf>,
    diagnostics: Vec<Diagnostic>,
    pub(crate) connection: Connection,
}

impl Model {
    pub(crate) fn from_wire(
        wire: wire::ParseFileResponse,
        source_path: Option<PathBuf>,
        connection: Connection,
    ) -> Result<Self, Error> {
        let roots = wire
            .root
            .clone()
            .map(|root| Symbol::new(root, connection.inner.clone(), wire.model_hash.clone()))
            .into_iter()
            .collect();
        let documents = source_path
            .iter()
            .map(|path| path.to_string_lossy().into_owned())
            .collect();
        Ok(Self {
            hash: wire.model_hash.clone(),
            diagnostics: wire
                .diagnostics
                .iter()
                .cloned()
                .map(Diagnostic::from)
                .collect(),
            response: ModelResponse::File(Box::new(wire)),
            roots,
            documents,
            affected: Vec::new(),
            source_path,
            connection,
        })
    }

    pub(crate) fn from_sources(
        wire: wire::ParseSourcesResponse,
        documents: Vec<String>,
        connection: Connection,
    ) -> Self {
        let roots = wire
            .roots
            .iter()
            .cloned()
            .map(|root| Symbol::new(root, connection.inner.clone(), wire.model_hash.clone()))
            .collect();
        Self {
            hash: wire.model_hash.clone(),
            diagnostics: wire
                .diagnostics
                .iter()
                .cloned()
                .map(Diagnostic::from)
                .collect(),
            affected: wire.affected.clone(),
            response: ModelResponse::Sources(wire),
            roots,
            documents,
            source_path: None,
            connection,
        }
    }

    pub(crate) fn from_hash(hash: &str, connection: Connection) -> Self {
        Self {
            response: ModelResponse::Hash,
            hash: hash.to_owned(),
            roots: Vec::new(),
            documents: Vec::new(),
            affected: Vec::new(),
            source_path: None,
            diagnostics: Vec::new(),
            connection,
        }
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &ModelResponse {
        &self.response
    }
    /// Content hash used by subsequent service requests.
    pub fn hash(&self) -> &str {
        &self.hash
    }
    /// The connection the model is held by.
    pub fn connection(&self) -> &Connection {
        &self.connection
    }
    /// Diagnostics in service order.
    pub fn diagnostics(&self) -> &[Diagnostic] {
        &self.diagnostics
    }
    /// The diagnostics of `error` severity.
    pub fn errors(&self) -> Vec<&Diagnostic> {
        self.diagnostics
            .iter()
            .filter(|d| d.severity.eq_ignore_ascii_case("error"))
            .collect()
    }
    /// Whether the service reported no error for the model.
    pub fn ok(&self) -> bool {
        self.errors().is_empty()
    }
    /// The model itself when it has no error, else [`Error::ModelErrors`] carrying them.
    pub fn require_ok(&self) -> Result<&Self, Error> {
        let errors = self.errors();
        if errors.is_empty() {
            return Ok(self);
        }
        let mut summary = errors
            .iter()
            .take(3)
            .map(ToString::to_string)
            .collect::<Vec<_>>()
            .join("; ");
        if errors.len() > 3 {
            summary.push_str(&format!("; ... and {} more", errors.len() - 3));
        }
        let place = self
            .source_path
            .as_ref()
            .map_or_else(|| "the model".to_owned(), |p| p.display().to_string());
        Err(Error::ModelErrors {
            message: format!("{place} has {} error(s): {summary}", errors.len()),
            diagnostics: errors.into_iter().cloned().collect(),
        })
    }
    /// The first root namespace symbol, if this handle includes one.
    pub fn root(&self) -> Option<&Symbol> {
        self.roots.first()
    }
    /// One root namespace per document parsed, in document order.
    pub fn roots(&self) -> &[Symbol] {
        &self.roots
    }
    /// The names of the documents the model was parsed from, in order.
    pub fn documents(&self) -> &[String] {
        &self.documents
    }
    /// The documents whose analysis, diagnostics or conversion may differ from the base model's,
    /// in document order and named as [`Model::documents`] names them, when `parse_sources` was
    /// given a [`SourcesOptions::base_model_hash`](crate::SourcesOptions::base_model_hash): a
    /// caller keeps what it computed for the others. Every document when the service could not
    /// compare the two, such as for a set it had not seen before; empty for a parse without a base.
    pub fn affected(&self) -> &[String] {
        &self.affected
    }
    /// The file the model was parsed from, when it was one file.
    pub fn source_path(&self) -> Option<&Path> {
        self.source_path.as_deref()
    }
    /// Evaluate an expression and return its domain value.
    pub fn eval(&self, expr: &str) -> Result<Value, Error> {
        Ok(self.evaluate(expr, &EvalOptions::default())?.result)
    }
    /// Evaluate an expression with optional context and subject.
    pub fn evaluate(&self, expr: &str, options: &EvalOptions) -> Result<Evaluation, Error> {
        self.connection.evaluate(self.hash(), expr, options)
    }
    /// Look up a fully qualified symbol, resolved from the root namespace as the notation
    /// resolves one: through imports and aliases, a non-visible member not found.
    pub fn symbol(&self, fqn: &str) -> Result<Symbol, Error> {
        self.symbol_with(fqn, &SymbolOptions::default())
    }
    /// Look up a fully qualified symbol, choosing what the service lists for it.
    pub fn symbol_with(&self, fqn: &str, options: &SymbolOptions) -> Result<Symbol, Error> {
        self.connection.get_symbol(self.hash(), fqn, options)
    }
    /// Look a symbol up by its qualified name and nothing else, resolved from the root
    /// namespace. A service without `symbol_lookup_kind` falls back to reading an id.
    pub fn symbol_by_name(&self, name: &str) -> Result<Symbol, Error> {
        let options = SymbolOptions {
            lookup: Lookup::QualifiedName,
            ..SymbolOptions::default()
        };
        self.symbol_with(name, &options)
    }
    /// Look a symbol up by an id the service reported ([`Symbol::id`], a child's, a member's)
    /// and nothing else. A service without `symbol_lookup_kind` reads a declared name first.
    pub fn symbol_by_element_id(&self, id: &str) -> Result<Symbol, Error> {
        self.symbol_with(id, &SymbolOptions::element_id())
    }
    /// Instantiate a part or usage.
    pub fn instantiate(&self, fqn: &str) -> Result<Instantiation, Error> {
        self.connection.instantiate(self.hash(), fqn)
    }
}

/// An instantiation (or fetched instance graph) and its primary instance.
#[derive(Clone, Debug)]
pub struct Instantiation {
    /// Primary instantiated object.
    pub instance: Instance,
    instances: Vec<Instance>,
    diagnostics: Vec<Diagnostic>,
    cutoffs_reported: bool,
    wire: wire::InstantiateResponse,
    get_instance_wire: Option<wire::GetInstanceResponse>,
}

impl Instantiation {
    pub(crate) fn from_wire(
        wire: wire::InstantiateResponse,
        cutoffs_reported: bool,
    ) -> Result<Self, Error> {
        let instance_wire = wire
            .instance
            .clone()
            .ok_or_else(|| Error::Decode("instantiate response has no instance".to_owned()))?;
        let instance = Instance::from_wire(instance_wire)?;
        let instances = wire
            .instances
            .iter()
            .cloned()
            .map(Instance::from_wire)
            .collect::<Result<_, _>>()?;
        let diagnostics = wire
            .diagnostics
            .iter()
            .cloned()
            .map(Diagnostic::from)
            .collect();
        Ok(Self {
            instance,
            instances,
            diagnostics,
            cutoffs_reported,
            wire,
            get_instance_wire: None,
        })
    }

    pub(crate) fn from_get_instance_wire(
        wire: wire::GetInstanceResponse,
        cutoffs_reported: bool,
    ) -> Result<Self, Error> {
        let instance_wire = wire
            .instance
            .clone()
            .ok_or_else(|| Error::Decode("get_instance response has no instance".to_owned()))?;
        let instance = Instance::from_wire(instance_wire)?;
        let instances = wire
            .instances
            .iter()
            .cloned()
            .map(Instance::from_wire)
            .collect::<Result<_, _>>()?;
        let diagnostics = wire
            .diagnostics
            .iter()
            .cloned()
            .map(Diagnostic::from)
            .collect();
        let compat_wire = wire::InstantiateResponse {
            instance: wire.instance.clone(),
            error: wire.error.clone(),
            diagnostics: wire.diagnostics.clone(),
            instances: wire.instances.clone(),
        };
        Ok(Self {
            instance,
            instances,
            diagnostics,
            cutoffs_reported,
            wire: compat_wire,
            get_instance_wire: Some(wire),
        })
    }

    /// The response this was built from; for conformance tooling and debugging.
    pub fn wire(&self) -> &wire::InstantiateResponse {
        &self.wire
    }
    /// The `GetInstanceResponse` when this graph came from `GetInstance`.
    pub fn get_instance_wire(&self) -> Option<&wire::GetInstanceResponse> {
        self.get_instance_wire.as_ref()
    }
    /// All reachable instances included by the service.
    pub fn instances(&self) -> &[Instance] {
        &self.instances
    }
    /// Look up one reachable instance in this graph by runtime id.
    pub fn get(&self, id: i64) -> Option<&Instance> {
        self.instances.iter().find(|item| item.id() == id)
    }
    /// The instance that owns/reached `instance` within this graph, if any.
    pub fn owner(&self, instance: &Instance) -> Option<&Instance> {
        instance.owner_id().and_then(|id| self.get(id))
    }
    /// Diagnostics reported alongside the graph (including `graph-*` cutoff warnings).
    pub fn diagnostics(&self) -> &[Diagnostic] {
        &self.diagnostics
    }
    /// Cutoff warnings (`graph-object-bound`, `graph-depth-bound`, `graph-recursive-type`)
    /// naming where the graph was cut short.
    pub fn cutoffs(&self) -> Vec<&Diagnostic> {
        self.diagnostics
            .iter()
            .filter(|diagnostic| GRAPH_CUTOFF_CODES.contains(&diagnostic.code.as_str()))
            .collect()
    }
    /// Whether the graph is whole: `Some(false)` on cutoffs, `Some(true)` when
    /// `graph_cutoff_warnings` reported none, or `None` when the service does not report them.
    pub fn complete(&self) -> Option<bool> {
        if !self.cutoffs().is_empty() {
            return Some(false);
        }
        self.cutoffs_reported.then_some(true)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn a_diagnostic_carries_its_code() {
        let coded = Diagnostic::from(wire::Diagnostic {
            severity: "info".to_owned(),
            message: "choice point: 2 steppable tokens".to_owned(),
            code: "choice-point".to_owned(),
            span: None,
            order_dependent: vec![],
            independent: false,
            fixes: vec![],
        });
        assert_eq!(coded.code, "choice-point");
        assert_eq!(coded.wire().code, "choice-point");

        let uncoded = Diagnostic::from(wire::Diagnostic {
            severity: "error".to_owned(),
            message: "expected '}'".to_owned(),
            ..Default::default()
        });
        assert_eq!(uncoded.code, "");
    }

    #[test]
    fn a_diagnostic_carries_its_quick_fixes() {
        let diagnostic = Diagnostic::from(wire::Diagnostic {
            fixes: vec![
                wire::DiagnosticFix {
                    title: "Declare a type".to_owned(),
                    preferred: true,
                    edits: vec![
                        wire::DiagnosticEdit {
                            span: Some(wire::Span {
                                file: "a.sysml".to_owned(),
                                start_line: 2,
                                start_col: 5,
                                end_line: 2,
                                end_col: 5,
                            }),
                            new_text: " : Vehicle".to_owned(),
                        },
                        wire::DiagnosticEdit {
                            span: None,
                            new_text: ";".to_owned(),
                        },
                    ],
                },
                wire::DiagnosticFix {
                    title: "Alternative".to_owned(),
                    ..Default::default()
                },
            ],
            ..Default::default()
        });
        let [first, second] = diagnostic.fixes.as_slice() else {
            panic!("expected two fixes")
        };
        assert_eq!(first.title, "Declare a type");
        assert!(first.preferred);
        let [located, unlocated] = first.edits.as_slice() else {
            panic!("expected two edits")
        };
        let span = located.span.as_ref().unwrap();
        assert_eq!(span.file, "a.sysml");
        assert_eq!(
            (span.start_line, span.start_col, span.end_line, span.end_col),
            (2, 5, 2, 5)
        );
        assert_eq!(located.new_text, " : Vehicle");
        assert!(unlocated.span.is_none());
        assert_eq!(unlocated.new_text, ";");
        assert_eq!(second.title, "Alternative");
        assert!(!second.preferred);
        assert!(second.edits.is_empty());
        assert!(Diagnostic::from(wire::Diagnostic::default())
            .fixes
            .is_empty());
    }

    #[test]
    fn value_arms_are_decoded_without_loss() {
        let sequence = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![
                    wire::Value {
                        kind: Some(wire::value::Kind::IntValue(7)),
                    },
                    wire::Value {
                        kind: Some(wire::value::Kind::RealValue(2.5)),
                    },
                ],
            })),
        };
        let result = value_from_wire(sequence);
        assert_eq!(
            result.ok(),
            Some(Value::Sequence(vec![Value::Integer(7), Value::Real(2.5)]))
        );
    }

    #[test]
    fn a_complex_number_is_one_value_with_both_parts() {
        let complex = |real, imaginary| wire::Value {
            kind: Some(wire::value::Kind::Complex(wire::Complex {
                real,
                imaginary,
            })),
        };
        assert_eq!(
            value_from_wire(complex(1.5, -2.0)).ok(),
            Some(Value::Complex(Complex {
                real: 1.5,
                imaginary: -2.0
            }))
        );
        // Proto3 defaults are zero, so an empty Complex message is 0 + 0i.
        assert_eq!(
            value_from_wire(wire::Value {
                kind: Some(wire::value::Kind::Complex(wire::Complex::default())),
            })
            .ok(),
            Some(Value::Complex(Complex {
                real: 0.0,
                imaginary: 0.0
            }))
        );
        let sequence = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![complex(1.0, 2.0), complex(3.0, 4.0)],
            })),
        };
        assert_eq!(
            value_from_wire(sequence).ok(),
            Some(Value::Sequence(vec![
                Value::Complex(Complex {
                    real: 1.0,
                    imaginary: 2.0
                }),
                Value::Complex(Complex {
                    real: 3.0,
                    imaginary: 4.0
                }),
            ]))
        );
        assert_ne!(
            Value::Complex(Complex {
                real: 1.5,
                imaginary: 0.0
            }),
            Value::Real(1.5)
        );
    }

    #[test]
    fn a_null_naming_a_reason_is_an_unsupported_value_not_null() {
        let null = |reason: &str| wire::Value {
            kind: Some(wire::value::Kind::Null(reason.to_owned())),
        };
        assert_eq!(value_from_wire(null("")).ok(), Some(Value::Null));
        assert!(matches!(
            value_from_wire(null("coordinate frame datum")),
            Err(Error::UnsupportedValue(reason)) if reason == "coordinate frame datum"
        ));

        let feature = |value| wire::FeatureValue {
            value: Some(value),
            materialized: true,
            ..Default::default()
        };
        let instance = Instance::from_wire(wire::Instance {
            id: 1,
            feature_values: [
                ("datum".to_owned(), feature(null("coordinate frame datum"))),
                (
                    "mass".to_owned(),
                    feature(wire::Value {
                        kind: Some(wire::value::Kind::IntValue(3)),
                    }),
                ),
            ]
            .into(),
            ..Default::default()
        })
        .expect("one unsendable feature leaves the instance readable");
        let datum = instance.feature("datum").expect("datum is reported");
        assert_eq!(datum.value(), None);
        assert_eq!(datum.error(), Some("coordinate frame datum"));
        assert_eq!(
            instance.feature("mass").and_then(FeatureValue::value),
            Some(&Value::Integer(3))
        );
    }

    #[test]
    fn only_an_asserted_infinity_arm_is_the_unbounded_value() {
        let arm = |asserted| wire::Value {
            kind: Some(wire::value::Kind::Infinity(asserted)),
        };
        assert_eq!(value_from_wire(arm(true)).ok(), Some(Value::Infinity));
        assert!(matches!(value_from_wire(arm(false)), Err(Error::Decode(_))));
        let nested = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![arm(false)],
            })),
        };
        assert!(matches!(value_from_wire(nested), Err(Error::Decode(_))));
    }

    #[test]
    fn an_integer_beyond_i64_decodes_exactly() {
        let big = |digits: &str| wire::Value {
            kind: Some(wire::value::Kind::BigIntValue(digits.to_owned())),
        };
        let two_to_70 = value_from_wire(big("1180591620717411303424")).expect("2^70");
        assert_eq!(
            two_to_70,
            Value::BigInteger(BigInteger::parse("1180591620717411303424").expect("canonical"))
        );
        assert!(two_to_70.same_value(&Value::Real(2f64.powi(70))));
        assert!(!two_to_70.same_value(&Value::Real(2f64.powi(70) + 262144.0 * 2.0)));
        assert!(!two_to_70.same_value(&Value::Integer(i64::MAX)));
        let least = value_from_wire(big("-9223372036854775809")).expect("below i64");
        assert!(matches!(&least, Value::BigInteger(n) if n.as_str() == "-9223372036854775809"));
        for wrong in [
            "",
            "-",
            "+5",
            "007",
            "12a",
            "9223372036854775807",
            "-9223372036854775808",
        ] {
            assert!(
                matches!(value_from_wire(big(wrong)), Err(Error::Decode(_))),
                "{wrong:?} must not decode as a BigInteger"
            );
        }
        let quantity = quantity_from_wire(wire::Quantity {
            magnitude: Some(wire::quantity::Magnitude::BigIntMagnitude(
                "9223372036854775808".to_owned(),
            )),
            ..metres(0.0)
        })
        .expect("a quantity beyond i64");
        assert_eq!(
            quantity.magnitude,
            Magnitude::BigInteger(BigInteger::parse("9223372036854775808").expect("2^63"))
        );
        assert!(Value::Quantity(quantity).same_value(&Value::Quantity(
            quantity_from_wire(metres(9_223_372_036_854_775_808.0)).expect("metres")
        )));
    }

    #[test]
    fn a_complex_number_prints_in_rectangular_form() {
        let print = |real, imaginary| Complex { real, imaginary }.to_string();
        assert_eq!(print(1.5, -2.0), "1.5 - 2.0i");
        assert_eq!(print(1.0, 2.0), "1.0 + 2.0i");
        assert_eq!(print(0.0, 0.0), "0.0 + 0.0i");
        assert_eq!(print(-3.25, -0.0), "-3.25 - 0.0i");
    }

    fn int(value: i64) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::IntValue(value)),
        }
    }

    fn real(value: f64) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::RealValue(value)),
        }
    }

    fn metres(magnitude: f64) -> wire::Quantity {
        wire::Quantity {
            value_type: String::new(),
            magnitude: Some(wire::quantity::Magnitude::RealMagnitude(magnitude)),
            unit: "m".to_owned(),
            unit_term: Some(wire::UnitTerm {
                scale_num: 1.0,
                scale_den: 1.0,
                factors: vec![wire::UnitFactor {
                    unit_id: "SI::metre".to_owned(),
                    exponent: 1.0,
                }],
            }),
        }
    }

    fn metre_term() -> UnitTerm {
        UnitTerm {
            scale_num: 1.0,
            scale_den: 1.0,
            factors: vec![UnitFactor {
                unit_id: "SI::metre".to_owned(),
                exponent: 1.0,
            }],
        }
    }

    fn array(dimensions: Vec<i64>, elements: Vec<wire::Value>) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Array(wire::Array {
                dimensions,
                elements,
            })),
        }
    }

    fn vector(components: Vec<wire::Value>) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Vector(wire::Vector { components })),
        }
    }

    fn vector_quantity(components: Vec<wire::Quantity>) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::VectorQuantity(wire::VectorQuantity {
                components,
            })),
        }
    }

    #[test]
    fn an_array_keeps_its_shape_and_row_major_elements() {
        let Ok(Value::Array(grid)) = value_from_wire(array(
            vec![2, 3],
            vec![int(1), int(2), int(3), int(4), int(5), int(6)],
        )) else {
            panic!("a (2, 3) array should decode");
        };
        assert_eq!(grid.dimensions(), [2, 3]);
        assert_eq!(grid.rank(), 2);
        assert_eq!(grid.get(&[1, 2]), Some(&Value::Integer(6)));
        assert_eq!(grid.get(&[0, 1]), Some(&Value::Integer(2)));
        assert_eq!(grid.get(&[2, 0]), None);
        assert_eq!(grid.get(&[0]), None);
        assert_eq!(grid.elements().len(), 6);

        // Rank 0 holds exactly one element; rank 1 and 3 keep every extent.
        let Ok(Value::Array(scalar)) = value_from_wire(array(vec![], vec![real(7.0)])) else {
            panic!("a rank-0 array should decode");
        };
        assert_eq!(scalar.rank(), 0);
        assert_eq!(scalar.get(&[]), Some(&Value::Real(7.0)));
        let Ok(Value::Array(cube)) =
            value_from_wire(array(vec![2, 2, 2], (0..8).map(int).collect()))
        else {
            panic!("a (2, 2, 2) array should decode");
        };
        assert_eq!(cube.get(&[1, 0, 1]), Some(&Value::Integer(5)));

        // An element is any value: a nested array of a quantity, or a vector.
        let nested = value_from_wire(array(
            vec![2],
            vec![
                array(
                    vec![1],
                    vec![wire::Value {
                        kind: Some(wire::value::Kind::Quantity(metres(3.0))),
                    }],
                ),
                vector(vec![real(1.0), real(2.0)]),
            ],
        ));
        let inner = Array::new(
            vec![1],
            vec![Value::Quantity(Quantity {
                value_type: String::new(),
                magnitude: Magnitude::Real(3.0),
                unit: "m".to_owned(),
                unit_term: Some(metre_term()),
            })],
        )
        .ok();
        assert_eq!(
            nested.ok(),
            Some(Value::Array(
                Array::new(
                    vec![2],
                    vec![
                        Value::Array(inner.expect("inner array is well formed")),
                        Value::Vector(Vector {
                            components: vec![Magnitude::Real(1.0), Magnitude::Real(2.0)],
                        }),
                    ],
                )
                .expect("outer array is well formed")
            ))
        );
    }

    #[test]
    fn a_malformed_array_is_refused() {
        let short = value_from_wire(array(vec![2, 3], vec![int(1), int(2)]));
        assert!(
            matches!(&short, Err(Error::Decode(message)) if message.contains("want 6")),
            "{short:?}"
        );
        assert!(matches!(
            value_from_wire(array(vec![0], vec![])),
            Err(Error::Decode(message)) if message.contains("not positive")
        ));
        assert!(matches!(
            value_from_wire(array(vec![-1], vec![int(1)])),
            Err(Error::Decode(_))
        ));
        assert!(matches!(
            value_from_wire(array(vec![i64::MAX, 2], vec![])),
            Err(Error::Decode(message)) if message.contains("overflow")
        ));
    }

    #[test]
    fn a_vector_keeps_integer_and_real_components_apart() {
        assert_eq!(
            value_from_wire(vector(vec![real(3.0), real(4.0)])).ok(),
            Some(Value::Vector(Vector {
                components: vec![Magnitude::Real(3.0), Magnitude::Real(4.0)],
            }))
        );
        assert_eq!(
            value_from_wire(vector(vec![int(1), real(2.5)])).ok(),
            Some(Value::Vector(Vector {
                components: vec![Magnitude::Integer(1), Magnitude::Real(2.5)],
            }))
        );
        assert_eq!(
            value_from_wire(vector(vec![])).ok(),
            Some(Value::Vector(Vector { components: vec![] }))
        );
        assert_ne!(
            value_from_wire(vector(vec![real(3.0)])).ok(),
            Some(Value::Sequence(vec![Value::Real(3.0)]))
        );

        let text = value_from_wire(vector(vec![
            real(1.0),
            wire::Value {
                kind: Some(wire::value::Kind::StringValue("two".to_owned())),
            },
        ]));
        assert!(
            matches!(&text, Err(Error::Decode(message)) if message.contains("string_value")),
            "{text:?}"
        );
        assert!(matches!(
            value_from_wire(vector(vec![wire::Value { kind: None }])),
            Err(Error::Decode(message)) if message.contains("no kind")
        ));
    }

    #[test]
    fn a_vector_quantity_keeps_one_quantity_per_component() {
        let Ok(Value::VectorQuantity(position)) =
            value_from_wire(vector_quantity(vec![metres(3.0), metres(4.0)]))
        else {
            panic!("a vector quantity should decode");
        };
        assert_eq!(position.dimension(), 2);
        assert_eq!(position.unit(), Some("m"));
        assert_eq!(
            position.components(),
            [
                Quantity {
                    value_type: String::new(),
                    magnitude: Magnitude::Real(3.0),
                    unit: "m".to_owned(),
                    unit_term: Some(metre_term()),
                },
                Quantity {
                    value_type: String::new(),
                    magnitude: Magnitude::Real(4.0),
                    unit: "m".to_owned(),
                    unit_term: Some(metre_term()),
                },
            ]
        );

        // Units may differ per component; a composed unit keeps its reduction.
        let speed = wire::Quantity {
            value_type: String::new(),
            magnitude: Some(wire::quantity::Magnitude::RealMagnitude(5.0)),
            unit: "m/s".to_owned(),
            unit_term: Some(wire::UnitTerm {
                scale_num: 1.0,
                scale_den: 1.0,
                factors: vec![
                    wire::UnitFactor {
                        unit_id: "SI::metre".to_owned(),
                        exponent: 1.0,
                    },
                    wire::UnitFactor {
                        unit_id: "SI::second".to_owned(),
                        exponent: -1.0,
                    },
                ],
            }),
        };
        let Ok(Value::VectorQuantity(mixed)) =
            value_from_wire(vector_quantity(vec![metres(1.0), speed]))
        else {
            panic!("a mixed vector quantity should decode");
        };
        assert_eq!(mixed.unit(), None);
        assert_eq!(mixed.components()[1].unit, "m/s");
        assert_eq!(
            mixed.components()[1]
                .unit_term
                .as_ref()
                .map(|term| term.factors.len()),
            Some(2)
        );

        assert!(matches!(
            value_from_wire(vector_quantity(vec![])),
            Err(Error::Decode(message)) if message.contains("no components")
        ));
        assert!(matches!(
            value_from_wire(vector_quantity(vec![wire::Quantity::default()])),
            Err(Error::Decode(message)) if message.contains("no magnitude")
        ));
    }

    fn set(elements: Vec<wire::Value>) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Set(wire::ValueSet { elements })),
        }
    }

    fn tensor(dimensions: Vec<i64>, components: Vec<wire::Quantity>) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::TensorQuantity(wire::TensorQuantity {
                dimensions,
                components,
            })),
        }
    }

    #[test]
    fn a_set_holds_each_member_once_and_compares_in_any_order() {
        let Ok(Value::Set(members)) = value_from_wire(set(vec![int(1), int(2), int(3)])) else {
            panic!("a set should decode");
        };
        assert_eq!(members.len(), 3);
        assert!(!members.is_empty());
        assert_eq!(
            members.elements(),
            [Value::Integer(1), Value::Integer(2), Value::Integer(3)]
        );
        assert!(members.contains(&Value::Integer(2)));
        assert!(!members.contains(&Value::Integer(4)));
        assert!(members.contains(&Value::Real(2.0)));
        assert!(!members.contains(&Value::Real(2.5)));

        // The same members in another order are the same set; a sequence is not.
        let reordered = Set::new(vec![
            Value::Integer(3),
            Value::Integer(1),
            Value::Integer(2),
        ])
        .expect("three distinct members");
        assert_eq!(members, reordered);
        assert_ne!(
            Value::Set(members.clone()),
            Value::Sequence(vec![
                Value::Integer(1),
                Value::Integer(2),
                Value::Integer(3)
            ])
        );
        assert_ne!(
            members,
            Set::new(vec![Value::Integer(1), Value::Integer(2)]).expect("two members")
        );

        // An empty set is a set; a set nests.
        let Ok(Value::Set(empty)) = value_from_wire(set(vec![])) else {
            panic!("an empty set should decode");
        };
        assert!(empty.is_empty());
        let Ok(Value::Set(nested)) = value_from_wire(set(vec![set(vec![int(1)]), set(vec![])]))
        else {
            panic!("a set of sets should decode");
        };
        assert_eq!(nested.len(), 2);
        assert!(nested.contains(&Value::Set(empty)));
        let Ok(Value::Sequence(holding)) = value_from_wire(wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![set(vec![int(1)]), int(2)],
            })),
        }) else {
            panic!("a sequence holding a set should decode");
        };
        assert!(matches!(holding[0], Value::Set(_)));

        // A member listed twice is not a set, judged as the model does: an
        // Integer and the whole Real of its value are one member.
        for twice in [
            set(vec![int(1), int(1)]),
            set(vec![int(1), real(1.0)]),
            set(vec![real(1.5), complex(1.5, 0.0)]),
            set(vec![int(2), complex(2.0, 0.0)]),
        ] {
            let twice = value_from_wire(twice);
            assert!(
                matches!(&twice, Err(Error::Decode(message)) if message.contains("twice")),
                "{twice:?}"
            );
        }
        for alike in [
            set(vec![int(1), real(1.5)]),
            set(vec![int((1 << 53) + 1), real(9_007_199_254_740_992.0)]),
            set(vec![real(1.0), complex(1.0, 1.0)]),
            set(vec![int(1), bool(true)]),
        ] {
            let Ok(Value::Set(two)) = value_from_wire(alike) else {
                panic!("members that only look alike should decode");
            };
            assert_eq!(two.len(), 2);
        }
        assert!(matches!(
            value_from_wire(set(vec![wire::Value { kind: None }])),
            Err(Error::Decode(message)) if message.contains("no kind")
        ));
    }

    /// A null and the empty collections are one member: the absent value
    /// however spelt, on the wire and when a set is built locally.
    #[test]
    fn empty_members_are_one_value() {
        let null = || wire::Value {
            kind: Some(wire::value::Kind::Null(String::new())),
        };
        let sequence = |elements| wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements,
            })),
        };
        for twice in [
            set(vec![null(), sequence(vec![])]),
            set(vec![int(1), null(), set(vec![])]),
            set(vec![sequence(vec![]), set(vec![])]),
            set(vec![
                set(vec![null(), int(1)]),
                set(vec![int(1), sequence(vec![])]),
            ]),
        ] {
            let twice = value_from_wire(twice);
            assert!(
                matches!(&twice, Err(Error::Decode(message)) if message.contains("twice")),
                "{twice:?}"
            );
        }
        for alike in [
            set(vec![null(), sequence(vec![int(1)])]),
            set(vec![null(), int(0)]),
            set(vec![set(vec![]), set(vec![set(vec![])])]),
        ] {
            let Ok(Value::Set(two)) = value_from_wire(alike) else {
                panic!("members that only look alike should decode");
            };
            assert_eq!(two.len(), 2);
        }

        let empties = [
            Value::Null,
            Value::Sequence(vec![]),
            Value::Set(Set::new(vec![]).expect("empty set")),
        ];
        for x in &empties {
            for y in &empties {
                assert!(x.same_value(y), "{x:?} vs {y:?}");
                assert!(
                    Set::new(vec![Value::Integer(1), x.clone(), y.clone()]).is_err(),
                    "{x:?} {y:?}"
                );
            }
            assert!(!x.same_value(&Value::Unset));
            assert!(!x.same_value(&Value::Boolean(false)));
            assert!(!x.same_value(&Value::Sequence(vec![Value::Integer(1)])));
            assert!(!x.same_value(&Value::Set(
                Set::new(vec![Value::Sequence(vec![])]).expect("one member")
            )));
        }
        let holding_null = Set::new(vec![Value::Integer(1), Value::Null]).expect("two members");
        assert!(holding_null.contains(&Value::Sequence(vec![])));
        assert_eq!(
            holding_null,
            Set::new(vec![
                Value::Set(Set::new(vec![]).expect("empty set")),
                Value::Integer(1),
            ])
            .expect("two members")
        );
        assert!(
            Value::Sequence(vec![Value::Integer(1), Value::Null]).same_value(&Value::Sequence(
                vec![Value::Integer(1), Value::Sequence(vec![])]
            ))
        );
    }

    fn complex(real: f64, imaginary: f64) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Complex(wire::Complex {
                real,
                imaginary,
            })),
        }
    }

    fn bool(value: bool) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::BoolValue(value)),
        }
    }

    /// `same_value` judges numbers as the service does: by value across
    /// Integer, Real and a Complex on the real axis, exactly, inside
    /// quantities, vectors and sets; `==` stays structural.
    #[test]
    fn same_value_judges_numbers_by_value() {
        let z = |real, imaginary| Value::Complex(Complex { real, imaginary });
        let rational = |n, d| Value::Rational(Rational::parse(n, d).unwrap());
        let metre = |magnitude| {
            Value::Quantity(Quantity {
                value_type: String::new(),
                magnitude,
                unit: "m".to_owned(),
                unit_term: None,
            })
        };
        let cases = [
            (Value::Integer(1), Value::Real(1.0), true),
            (Value::Integer(1), Value::Real(1.5), false),
            (
                Value::Integer((1 << 53) + 1),
                Value::Real(9_007_199_254_740_992.0),
                false,
            ),
            (
                Value::Integer(1 << 53),
                Value::Real(9_007_199_254_740_992.0),
                true,
            ),
            (
                Value::Integer(i64::MAX),
                Value::Real(9_223_372_036_854_775_808.0),
                false,
            ),
            (
                Value::Integer(i64::MIN),
                Value::Real(-9_223_372_036_854_775_808.0),
                true,
            ),
            (Value::Integer(0), Value::Real(f64::INFINITY), false),
            (Value::Integer(0), Value::Real(-0.0), true),
            (Value::Real(2.5), z(2.5, 0.0), true),
            (Value::Integer(2), z(2.0, 0.0), true),
            (Value::Integer(2), z(2.0, 1.0), false),
            (z(2.0, 1.0), z(2.0, 1.0), true),
            (rational("1", "3"), Value::Real(1.0 / 3.0), true),
            (rational("1", "3"), Value::Real(0.3333), false),
            (
                rational("1", "3"),
                rational("6004799503160661", "18014398509481984"),
                false,
            ),
            (
                metre(Magnitude::Rational(Rational::parse("1", "3").unwrap())),
                metre(Magnitude::Real(1.0 / 3.0)),
                true,
            ),
            (Value::Integer(1), Value::Boolean(true), false),
            (Value::Integer(1), Value::Text("1".to_owned()), false),
            (
                metre(Magnitude::Integer(1)),
                metre(Magnitude::Real(1.0)),
                true,
            ),
            (
                metre(Magnitude::Integer(1)),
                metre(Magnitude::Real(2.0)),
                false,
            ),
            (
                Value::Vector(Vector {
                    components: vec![Magnitude::Integer(1), Magnitude::Real(2.0)],
                }),
                Value::Vector(Vector {
                    components: vec![Magnitude::Real(1.0), Magnitude::Integer(2)],
                }),
                true,
            ),
            (
                Value::Sequence(vec![Value::Integer(1), Value::Integer(2)]),
                Value::Sequence(vec![Value::Real(1.0), Value::Real(2.0)]),
                true,
            ),
            (
                Value::Sequence(vec![Value::Integer(1), Value::Integer(2)]),
                Value::Sequence(vec![Value::Integer(2), Value::Integer(1)]),
                false,
            ),
            (
                Value::Set(Set::new(vec![Value::Integer(1), Value::Real(2.5)]).unwrap()),
                Value::Set(Set::new(vec![Value::Real(2.5), Value::Real(1.0)]).unwrap()),
                true,
            ),
            (
                Value::Set(Set::new(vec![Value::Integer((1 << 53) + 1)]).unwrap()),
                Value::Set(Set::new(vec![Value::Real(9_007_199_254_740_992.0)]).unwrap()),
                false,
            ),
            (
                Value::Set(Set::new(vec![Value::Integer(1), Value::Integer(2)]).unwrap()),
                Value::Sequence(vec![Value::Integer(1), Value::Integer(2)]),
                false,
            ),
        ];
        for (a, b, want) in cases {
            assert_eq!(a.same_value(&b), want, "{a:?} vs {b:?}");
            assert_eq!(b.same_value(&a), want, "{b:?} vs {a:?}");
        }
        assert_ne!(Value::Integer(1), Value::Real(1.0));
        assert_eq!(
            Set::new(vec![Value::Integer(1)]).unwrap(),
            Set::new(vec![Value::Real(1.0)]).unwrap()
        );
    }

    /// `same_value` judges quantities over their base units, as the service
    /// does, so equivalent quantities are one set member however written.
    #[test]
    fn same_value_judges_quantities_across_units() {
        let term = |scale_num, scale_den, factors: &[(&str, f64)]| {
            Some(UnitTerm {
                scale_num,
                scale_den,
                factors: factors
                    .iter()
                    .map(|(unit_id, exponent)| UnitFactor {
                        unit_id: (*unit_id).to_owned(),
                        exponent: *exponent,
                    })
                    .collect(),
            })
        };
        let quantity = |magnitude, unit: &str, unit_term| {
            Value::Quantity(Quantity {
                value_type: String::new(),
                magnitude,
                unit: unit.to_owned(),
                unit_term,
            })
        };
        let metre = &[("SI::metre", 1.0)][..];
        let speed = &[("SI::metre", 1.0), ("SI::second", -1.0)][..];
        let m = |n| quantity(Magnitude::Integer(n), "m", term(1.0, 1.0, metre));
        let cm = |n| quantity(Magnitude::Integer(n), "cm", term(1.0, 100.0, metre));
        let km = |n| quantity(Magnitude::Integer(n), "km", term(1000.0, 1.0, metre));
        let huge = (1 << 53) + 1;
        let cases = [
            (m(1), cm(100), true),
            (
                m(1),
                quantity(Magnitude::Real(100.0), "cm", term(0.01, 1.0, metre)),
                true,
            ),
            (
                quantity(Magnitude::Real(1.0), "m", term(1.0, 1.0, metre)),
                cm(100),
                true,
            ),
            (m(1), cm(1), false),
            // A library unit named by element id is not the model's unit of its name.
            (
                m(1),
                quantity(
                    Magnitude::Integer(1),
                    "m",
                    term(1.0, 1.0, &[("9b6ca5f3-2a51-5f0c-9d0e-6f4a6d2e8a11", 1.0)]),
                ),
                false,
            ),
            (m(1000), km(1), true),
            (m(1001), km(1), false),
            (m(1000 * huge), km(huge), true),
            (m(1000 * huge + 1), km(huge), false),
            (
                m(1),
                quantity(
                    Magnitude::Integer(1),
                    "s",
                    term(1.0, 1.0, &[("SI::second", 1.0)]),
                ),
                false,
            ),
            (
                quantity(Magnitude::Real(5.4), "km/h", term(1000.0, 3600.0, speed)),
                quantity(
                    Magnitude::Real(1.5),
                    "m/s",
                    term(1.0, 1.0, &[("SI::second", -1.0), ("SI::metre", 1.0)]),
                ),
                true,
            ),
            (
                quantity(Magnitude::Integer(36), "km/h", term(1000.0, 3600.0, speed)),
                quantity(Magnitude::Integer(10), "m/s", term(1.0, 1.0, speed)),
                true,
            ),
            (
                quantity(Magnitude::Integer(36), "km/h", term(1000.0, 3600.0, speed)),
                quantity(Magnitude::Integer(11), "m/s", term(1.0, 1.0, speed)),
                false,
            ),
            (
                m(1),
                quantity(
                    Magnitude::Integer(1),
                    "m·s/s",
                    term(
                        1.0,
                        1.0,
                        &[
                            ("SI::metre", 1.0),
                            ("SI::second", -1.0),
                            ("SI::second", 1.0),
                        ],
                    ),
                ),
                true,
            ),
            (
                m(0),
                quantity(Magnitude::Integer(0), "x", term(0.0, 1.0, metre)),
                false,
            ),
            (
                quantity(Magnitude::Integer(0), "x", term(0.0, 1.0, metre)),
                quantity(Magnitude::Integer(0), "x", term(0.0, 1.0, metre)),
                false,
            ),
            // Without a reduction, the unit as written is all there is to compare.
            (
                quantity(Magnitude::Integer(1), "m", None),
                quantity(Magnitude::Real(1.0), "m", None),
                true,
            ),
            (
                quantity(Magnitude::Integer(1), "m", None),
                quantity(Magnitude::Integer(100), "cm", None),
                false,
            ),
            (
                quantity(Magnitude::Integer(1), "m", None),
                quantity(Magnitude::Integer(1), "s", None),
                false,
            ),
            (quantity(Magnitude::Integer(1), "m", None), m(1), false),
            (
                Value::Set(Set::new(vec![m(1), km(2)]).unwrap()),
                Value::Set(Set::new(vec![m(2000), cm(100)]).unwrap()),
                true,
            ),
            (
                Value::Set(Set::new(vec![m(1), km(2)]).unwrap()),
                Value::Set(Set::new(vec![m(2000), cm(1)]).unwrap()),
                false,
            ),
        ];
        for (a, b, want) in cases {
            assert_eq!(a.same_value(&b), want, "{a:?} vs {b:?}");
            assert_eq!(b.same_value(&a), want, "{b:?} vs {a:?}");
        }

        let component = |v| match v {
            Value::Quantity(q) => q,
            other => panic!("not a quantity: {other:?}"),
        };
        let lengths = Set::new(vec![m(1), m(2)]).unwrap();
        assert!(lengths.contains(&cm(100)));
        assert!(!lengths.contains(&cm(1)));
        assert!(Set::new(vec![m(1), cm(100)]).is_err());
        assert_eq!(Set::new(vec![m(1), cm(1)]).unwrap().len(), 2);
        assert!(Value::VectorQuantity(
            VectorQuantity::new(vec![component(m(1)), component(km(1))]).unwrap()
        )
        .same_value(&Value::VectorQuantity(
            VectorQuantity::new(vec![component(cm(100)), component(m(1000))]).unwrap()
        )));
        assert!(Value::TensorQuantity(
            TensorQuantity::new(vec![1, 1], vec![component(m(1))]).unwrap()
        )
        .same_value(&Value::TensorQuantity(
            TensorQuantity::new(vec![1, 1], vec![component(cm(100))]).unwrap()
        )));
    }

    #[test]
    fn same_value_judges_measurement_refs_by_reduction() {
        let reference =
            |unit: &str, unit_id: Option<&str>, scale_num, scale_den, factors: &[(&str, f64)]| {
                Value::MeasurementRef(MeasurementRef {
                    unit: unit.to_owned(),
                    unit_id: unit_id.map(str::to_owned),
                    unit_term: UnitTerm {
                        scale_num,
                        scale_den,
                        factors: factors
                            .iter()
                            .map(|(unit_id, exponent)| UnitFactor {
                                unit_id: (*unit_id).to_owned(),
                                exponent: *exponent,
                            })
                            .collect(),
                    },
                })
            };
        let metre = &[("SI::metre", 1.0)][..];
        let ratio_factors = &[("SI::metre", 1.0), ("SI::metre", -1.0)][..];
        let named_speed = || {
            reference(
                "SI::'m/s'",
                Some("SI::'m/s'"),
                1.0,
                1.0,
                &[("SI::metre", 1.0), ("SI::second", -1.0)],
            )
        };
        let composed_speed = || {
            reference(
                "m / s",
                None,
                1.0,
                1.0,
                &[("SI::second", -1.0), ("SI::metre", 1.0)],
            )
        };
        let km = || reference("km", Some("SI::kilometre"), 1000.0, 1.0, metre);
        let km_alias = || reference("km", Some("SI::km"), 2000.0, 2.0, metre);
        let rad = || reference("rad", Some("SI::radian"), 1.0, 1.0, &[]);
        let sr = || reference("sr", Some("SI::steradian"), 1.0, 1.0, &[]);
        let ratio = || reference("m / m", None, 1.0, 1.0, ratio_factors);
        let set = |members| Value::Set(Set::new(members).unwrap());
        let cases = [
            (named_speed(), composed_speed(), true),
            (km(), km_alias(), true),
            (
                reference("km/m", None, 1000.0, 1.0, &[]),
                reference("m/mm", None, 1.0, 0.001, &[]),
                true,
            ),
            (
                km(),
                reference("m", Some("SI::metre"), 1.0, 1.0, metre),
                false,
            ),
            (
                reference("m", Some("SI::metre"), 1.0, 1.0, metre),
                reference("s", Some("SI::second"), 1.0, 1.0, &[("SI::second", 1.0)]),
                false,
            ),
            (
                reference("x", None, 0.0, 1.0, metre),
                reference("x", None, 0.0, 1.0, metre),
                false,
            ),
            (rad(), sr(), false),
            (
                rad(),
                reference("SI::rad", Some("SI::radian"), 1.0, 1.0, ratio_factors),
                true,
            ),
            (rad(), ratio(), false),
            (ratio(), reference("", None, 1.0, 1.0, &[]), true),
            (
                set(vec![named_speed(), rad()]),
                set(vec![rad(), composed_speed()]),
                true,
            ),
            (
                set(vec![named_speed(), rad()]),
                set(vec![sr(), composed_speed()]),
                false,
            ),
        ];
        for (a, b, want) in cases {
            assert_eq!(a.same_value(&b), want, "{a:?} vs {b:?}");
            assert_eq!(b.same_value(&a), want, "{b:?} vs {a:?}");
        }

        assert!(Set::new(vec![named_speed()])
            .unwrap()
            .contains(&composed_speed()));
        assert!(!Set::new(vec![rad()]).unwrap().contains(&sr()));
        assert!(Set::new(vec![named_speed(), composed_speed()]).is_err());
        assert!(Set::new(vec![km(), km_alias()]).is_err());
        assert_eq!(Set::new(vec![rad(), sr()]).unwrap().len(), 2);
    }

    #[test]
    fn same_value_judges_enum_literals_by_literal_id() {
        let literal = |literal_id: &str, enumeration_id: &str, name: &str| {
            Value::EnumLiteral(EnumLiteral {
                literal_id: literal_id.to_owned(),
                enumeration_id: enumeration_id.to_owned(),
                name: name.to_owned(),
                value: None,
            })
        };
        let red = || literal("D::Color::red", "D::Color", "Color::red");
        let same = || literal("D::Color::red", "E::Palette", "red");
        let green = || literal("D::Color::green", "D::Color", "Color::red");
        assert!(red().same_value(&same()));
        assert!(!red().same_value(&green()));
        assert!(Set::new(vec![red()])
            .unwrap()
            .contains(&literal("D::Color::red", "", "")));
        assert!(
            Value::Set(Set::new(vec![red(), green()]).unwrap()).same_value(&Value::Set(
                Set::new(vec![literal("D::Color::green", "", ""), same()]).unwrap()
            ))
        );
        assert!(Set::new(vec![red(), same()]).is_err());
        assert_eq!(Set::new(vec![red(), green()]).unwrap().len(), 2);
    }

    #[test]
    fn a_tensor_quantity_keeps_its_rank_shape_and_row_major_components() {
        let Ok(Value::TensorQuantity(cube)) = value_from_wire(tensor(
            vec![2, 2, 2],
            (1..=8).map(|i| metres(f64::from(i))).collect(),
        )) else {
            panic!("a (2, 2, 2) tensor should decode");
        };
        assert_eq!(cube.rank(), 3);
        assert_eq!(cube.dimensions(), [2, 2, 2]);
        assert_eq!(cube.components().len(), 8);
        assert_eq!(cube.unit(), Some("m"));
        assert_eq!(
            cube.get(&[1, 0, 1]).map(|q| q.magnitude.clone()),
            Some(Magnitude::Real(6.0))
        );
        assert_eq!(
            cube.get(&[0, 0, 0]).map(|q| q.magnitude.clone()),
            Some(Magnitude::Real(1.0))
        );
        assert_eq!(
            cube.get(&[1, 1, 1]).map(|q| q.magnitude.clone()),
            Some(Magnitude::Real(8.0))
        );
        assert_eq!(cube.get(&[1, 1]), None);
        assert_eq!(cube.get(&[1, 1, 1, 0]), None);
        assert_eq!(cube.get(&[2, 0, 0]), None);
        assert_eq!(cube.get(&[0, -1, 0]), None);

        // A rank-one tensor stays a tensor, never a vector quantity.
        let Ok(Value::TensorQuantity(line)) =
            value_from_wire(tensor(vec![2], vec![metres(1.0), metres(2.0)]))
        else {
            panic!("a rank-1 tensor should decode");
        };
        assert_eq!(line.rank(), 1);
        assert_ne!(
            Value::TensorQuantity(line),
            Value::VectorQuantity(
                VectorQuantity::new(vec![
                    Quantity {
                        value_type: String::new(),
                        magnitude: Magnitude::Real(1.0),
                        unit: "m".to_owned(),
                        unit_term: Some(metre_term()),
                    },
                    Quantity {
                        value_type: String::new(),
                        magnitude: Magnitude::Real(2.0),
                        unit: "m".to_owned(),
                        unit_term: Some(metre_term()),
                    },
                ])
                .expect("two components")
            )
        );

        // Components with differing units report no shared one.
        let speed = wire::Quantity {
            value_type: String::new(),
            magnitude: Some(wire::quantity::Magnitude::IntMagnitude(5)),
            unit: "m/s".to_owned(),
            unit_term: None,
        };
        let Ok(Value::TensorQuantity(mixed)) =
            value_from_wire(tensor(vec![1, 2], vec![metres(1.0), speed]))
        else {
            panic!("a mixed tensor should decode");
        };
        assert_eq!(mixed.unit(), None);
        assert_eq!(
            mixed.get(&[0, 1]).map(|q| q.magnitude.clone()),
            Some(Magnitude::Integer(5))
        );
    }

    #[test]
    fn a_malformed_tensor_quantity_is_refused() {
        let short = value_from_wire(tensor(
            vec![2, 2],
            vec![metres(1.0), metres(2.0), metres(3.0)],
        ));
        assert!(
            matches!(&short, Err(Error::Decode(message)) if message.contains("want 4")),
            "{short:?}"
        );
        assert!(matches!(
            value_from_wire(tensor(vec![], vec![metres(1.0), metres(2.0)])),
            Err(Error::Decode(message)) if message.contains("want 1")
        ));
        assert!(matches!(
            value_from_wire(tensor(vec![0], vec![])),
            Err(Error::Decode(message)) if message.contains("not positive")
        ));
        assert!(matches!(
            value_from_wire(tensor(vec![-1], vec![metres(1.0)])),
            Err(Error::Decode(message)) if message.contains("not positive")
        ));
        assert!(matches!(
            value_from_wire(tensor(vec![i64::MAX, 2], vec![])),
            Err(Error::Decode(message)) if message.contains("overflow")
        ));
        assert!(matches!(
            value_from_wire(tensor(vec![1], vec![wire::Quantity::default()])),
            Err(Error::Decode(message)) if message.contains("no magnitude")
        ));
    }

    fn measurement_ref(
        unit: &str,
        unit_id: &str,
        unit_term: Option<wire::UnitTerm>,
    ) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::MeasurementRef(wire::MeasurementRef {
                unit: unit.to_owned(),
                unit_term,
                unit_id: unit_id.to_owned(),
            })),
        }
    }

    fn wire_term(scale_num: f64, factors: &[(&str, f64)]) -> wire::UnitTerm {
        wire::UnitTerm {
            scale_num,
            scale_den: 1.0,
            factors: factors
                .iter()
                .map(|(unit_id, exponent)| wire::UnitFactor {
                    unit_id: (*unit_id).to_owned(),
                    exponent: *exponent,
                })
                .collect(),
        }
    }

    fn function(calc_id: &str, self_id: i64) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Function(wire::Function {
                calc_id: calc_id.to_owned(),
                self_id,
            })),
        }
    }

    #[test]
    fn a_function_is_the_calc_it_names_read_against_an_object_or_none() {
        assert_eq!(
            value_from_wire(function("Demo::Sq", 0)).ok(),
            Some(Value::Function(Function {
                calc_id: "Demo::Sq".to_owned(),
                self_id: None,
            }))
        );
        assert_eq!(
            value_from_wire(function("Demo::Scaler::scale", 7)).ok(),
            Some(Value::Function(Function {
                calc_id: "Demo::Scaler::scale".to_owned(),
                self_id: Some(7),
            }))
        );

        // Naming no calc is malformed at any depth.
        assert!(matches!(
            value_from_wire(function("", 0)),
            Err(Error::Decode(message)) if message.contains("names no calc")
        ));
        let nested = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![function("", 3)],
            })),
        };
        assert!(matches!(
            value_from_wire(nested),
            Err(Error::Decode(message)) if message.contains("names no calc")
        ));
    }

    fn metaobject(element_id: &str, metaclass_id: &str) -> wire::Value {
        wire::Value {
            kind: Some(wire::value::Kind::Metaobject(wire::Metaobject {
                element_id: element_id.to_owned(),
                metaclass_id: metaclass_id.to_owned(),
            })),
        }
    }

    #[test]
    fn a_metaobject_is_the_element_it_reflects_on_under_its_own_metaclass() {
        let seat_belt = value_from_wire(metaobject("Demo::seatBelt", "SysML::Systems::PartUsage"))
            .expect("a metaobject should decode");
        assert_eq!(
            seat_belt,
            Value::Metaobject(Metaobject {
                element_id: "Demo::seatBelt".to_owned(),
                metaclass_id: "SysML::Systems::PartUsage".to_owned(),
            })
        );
        let Value::Metaobject(inner) = &seat_belt else {
            panic!("a metaobject should decode as one");
        };
        assert_eq!(inner.metaclass_id, "SysML::Systems::PartUsage");

        // The element is the identity: the type it was cast to does not distinguish two reads.
        let as_feature = value_from_wire(metaobject("Demo::seatBelt", "KerML::Feature")).unwrap();
        assert_eq!(seat_belt, as_feature);
        assert!(seat_belt.same_value(&as_feature));
        let other =
            value_from_wire(metaobject("Demo::Vehicle", "SysML::Systems::PartUsage")).unwrap();
        assert_ne!(seat_belt, other);
        assert!(!seat_belt.same_value(&Value::Text("Demo::seatBelt".to_owned())));
        assert!(matches!(
            value_from_wire(set(vec![
                metaobject("Demo::seatBelt", "KerML::Feature"),
                metaobject("Demo::seatBelt", "KerML::Type"),
            ])),
            Err(Error::Decode(message)) if message.contains("twice")
        ));

        // Naming no element is malformed at any depth.
        assert!(matches!(
            value_from_wire(metaobject("", "KerML::Feature")),
            Err(Error::Decode(message)) if message.contains("names no element")
        ));
        let nested = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![metaobject("", "")],
            })),
        };
        assert!(matches!(
            value_from_wire(nested),
            Err(Error::Decode(message)) if message.contains("names no element")
        ));
    }

    #[test]
    fn a_measurement_reference_keeps_its_unit_reduction_and_declaration() {
        let km = wire_term(1000.0, &[("SI::metre", 1.0)]);
        assert_eq!(
            value_from_wire(measurement_ref("km", "SI::kilometre", Some(km))).ok(),
            Some(Value::MeasurementRef(MeasurementRef {
                unit: "km".to_owned(),
                unit_term: UnitTerm {
                    scale_num: 1000.0,
                    scale_den: 1.0,
                    factors: vec![UnitFactor {
                        unit_id: "SI::metre".to_owned(),
                        exponent: 1.0,
                    }],
                },
                unit_id: Some("SI::kilometre".to_owned()),
            }))
        );

        // A unit an operation composed names no declaration, and none is invented.
        let speed = wire_term(1.0, &[("SI::metre", 1.0), ("SI::second", -1.0)]);
        let Ok(Value::MeasurementRef(composed)) =
            value_from_wire(measurement_ref("m/s", "", Some(speed)))
        else {
            panic!("a composed unit should decode");
        };
        assert_eq!(composed.unit_id, None);
        assert_eq!(composed.unit_term.factors.len(), 2);

        // Naming no unit, or a unit without its reduction, is malformed at any depth.
        assert!(matches!(
            value_from_wire(measurement_ref("", "", None)),
            Err(Error::Decode(message)) if message.contains("names no unit")
        ));
        assert!(matches!(
            value_from_wire(measurement_ref("km", "", None)),
            Err(Error::Decode(message)) if message.contains("km has no reduction")
        ));
        let nested = wire::Value {
            kind: Some(wire::value::Kind::Sequence(wire::ValueSequence {
                elements: vec![measurement_ref("", "SI::kilometre", None)],
            })),
        };
        assert!(matches!(
            value_from_wire(nested),
            Err(Error::Decode(message)) if message.contains("SI::kilometre has no reduction")
        ));
    }

    #[test]
    fn a_structured_value_survives_the_wire_bytes() {
        use prost::Message;
        for value in [
            array(
                vec![2, 3],
                vec![int(1), int(2), int(3), int(4), int(5), int(6)],
            ),
            vector(vec![real(3.0), int(4)]),
            vector_quantity(vec![metres(3.0), metres(4.0)]),
            measurement_ref(
                "km",
                "SI::kilometre",
                Some(wire_term(1000.0, &[("SI::metre", 1.0)])),
            ),
        ] {
            let again = wire::Value::decode(value.encode_to_vec().as_slice())
                .expect("a value encodes to decodable bytes");
            assert_eq!(
                value_from_wire(value.clone()).ok(),
                value_from_wire(again).ok()
            );
        }
    }

    #[test]
    fn a_scalar_valued_enum_literal_keeps_the_scalar_it_equals() {
        let literal = |value| wire::Value {
            kind: Some(wire::value::Kind::EnumLiteral(Box::new(
                wire::EnumLiteral {
                    literal_id: "D::Level::high".to_owned(),
                    enumeration_id: "D::Level".to_owned(),
                    name: "Level::high".to_owned(),
                    value,
                },
            ))),
        };
        let high = value_from_wire(literal(Some(Box::new(wire::Value {
            kind: Some(wire::value::Kind::IntValue(3)),
        }))))
        .unwrap();
        match &high {
            Value::EnumLiteral(lit) => {
                assert_eq!(lit.value.as_deref(), Some(&Value::Integer(3)))
            }
            other => panic!("decoded {other:?}"),
        }
        assert!(!high.same_value(&Value::Integer(3)));
        match value_from_wire(literal(None)).unwrap() {
            Value::EnumLiteral(lit) => assert_eq!(lit.value, None),
            other => panic!("decoded {other:?}"),
        }
    }

    #[test]
    fn value_arms_are_decoded_without_capability_gates() {
        let result = value_from_wire(wire::Value {
            kind: Some(wire::value::Kind::Unset(true)),
        });
        assert_eq!(result.ok(), Some(Value::Unset));
    }

    #[test]
    fn an_undetermined_result_keeps_its_reason_and_count_and_is_not_unset() {
        let result = value_from_wire(wire::Value {
            kind: Some(wire::value::Kind::Undetermined(wire::Undetermined {
                reason: "u has no value in the model".to_owned(),
                count: Some(wire::MultiplicityInfo {
                    lower: "1".to_owned(),
                    upper: "*".to_owned(),
                }),
            })),
        })
        .expect("an undetermined result decodes");
        let want = Value::Undetermined(Undetermined {
            reason: "u has no value in the model".to_owned(),
            count_lower: "1".to_owned(),
            count_upper: "*".to_owned(),
        });
        assert_eq!(result, want);
        assert!(result.same_value(&want));
        assert!(!result.same_value(&Value::Unset));
        assert!(!result.same_value(&Value::Null));

        let unbounded = value_from_wire(wire::Value {
            kind: Some(wire::value::Kind::Undetermined(wire::Undetermined {
                reason: "x".to_owned(),
                count: None,
            })),
        })
        .expect("an undetermined result with no count decodes");
        let Value::Undetermined(u) = unbounded else {
            panic!("decoded {unbounded:?}, want an undetermined result");
        };
        assert_eq!((u.count_lower.as_str(), u.count_upper.as_str()), ("", ""));
    }
}
