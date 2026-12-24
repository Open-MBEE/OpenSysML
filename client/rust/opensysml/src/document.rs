//! Document queries and their typed rows, and the forms a document renders to.

use std::fmt;

use crate::domain::{
    quantity_from_wire, rational_from_wire, rational_to_wire, value_from_wire, BigInteger,
    Capabilities, Quantity, Value,
};
use crate::encode::{quantity_rational_as_real, quantity_to_wire, value_to_wire, wire_exact_f64};
use crate::error::Error;
use crate::rational::Rational;
use crate::wire;

/// A model element a document query names: its qualified name and the standard's type.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ElementRef {
    /// Qualified name; empty for an element the query could not name.
    pub id: String,
    /// The standard's element type; empty when the service gave none.
    pub element_type: String,
}

impl ElementRef {
    /// A reference to the element named `id`.
    pub fn new(id: impl Into<String>) -> Self {
        Self {
            id: id.into(),
            element_type: String::new(),
        }
    }
}

impl fmt::Display for ElementRef {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.element_type.is_empty() {
            f.write_str(&self.id)
        } else {
            write!(f, "{} ({})", self.id, self.element_type)
        }
    }
}

/// An object of an instantiated subject, by runtime id or by path.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct ObjectRef {
    /// Runtime identity; 0 when bound by path.
    pub id: i64,
    /// Feature path from the subject, such as `vehicle.engine`.
    pub path: String,
    /// The element the object instantiates, when the service names it.
    pub element: Option<ElementRef>,
    /// The held population the object belongs to; 0 when the service names none. A
    /// binding carrying it is refused once that population is gone.
    pub generation: i64,
}

impl ObjectRef {
    /// The object at `path` from the subject.
    pub fn at(path: impl Into<String>) -> Self {
        Self {
            path: path.into(),
            ..Self::default()
        }
    }

    /// The object identified by runtime `id`.
    pub fn by_id(id: i64) -> Self {
        Self {
            id,
            ..Self::default()
        }
    }
}

impl fmt::Display for ObjectRef {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        if self.path.is_empty() {
            write!(f, "#{}", self.id)
        } else {
            f.write_str(&self.path)
        }
    }
}

/// A verdict row: one assertion and how it stands on one object.
#[derive(Clone, Debug, PartialEq)]
pub struct DocumentVerdict {
    /// The assertion judged.
    pub assertion: ElementRef,
    /// What kind of assertion it is, such as `requirement`.
    pub kind: String,
    /// Its text.
    pub text: String,
    /// The object it was judged on.
    pub path: String,
    /// `pass`, `fail`, `inconclusive` or `error`.
    pub status: String,
    /// The condition evaluated.
    pub condition: String,
    /// Why it stands so.
    pub reason: String,
    /// The verification cases that verify it.
    pub verification: Vec<String>,
}

impl fmt::Display for DocumentVerdict {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.text)?;
        if !self.path.is_empty() {
            write!(f, " on {}", self.path)?;
        }
        write!(f, ": {}", self.status)
    }
}

/// A state row: the state one machine of one object rests in.
#[derive(Clone, Debug, PartialEq)]
pub struct DocumentState {
    /// The object whose machine it is.
    pub object: ObjectRef,
    /// The machine.
    pub machine: String,
    /// The state's short name.
    pub name: String,
    /// The state's path within the machine.
    pub path: String,
    /// The state's element, when the service names it.
    pub state: Option<ElementRef>,
    /// The region it is in; empty for a machine without regions.
    pub region: String,
    /// The states enclosing it, outermost first.
    pub enclosing: Vec<String>,
}

impl fmt::Display for DocumentState {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}.{} in {}", self.object, self.machine, self.path)
    }
}

/// An event row: one thing a run did, at one simulated time.
#[derive(Clone, Debug, PartialEq)]
pub struct DocumentEvent {
    /// What happened, such as `transition` or `send`.
    pub kind: String,
    /// When, as a quantity or number.
    pub time: Box<DocumentValue>,
    /// What the run printed for it.
    pub text: String,
    /// The object it happened on.
    pub object: Option<ObjectRef>,
    /// The machine involved.
    pub machine: String,
    /// The state involved.
    pub state: String,
    /// The state a transition left.
    pub from_state: String,
    /// The state a transition entered.
    pub to_state: String,
    /// The object a send addressed.
    pub target: Option<ObjectRef>,
    /// The event's name.
    pub event: String,
    /// What a send carried.
    pub payload: Vec<String>,
    /// The choices a choice point offered.
    pub alternatives: Vec<String>,
    /// The choice it took, or the branch a decide took.
    pub taken: String,
    /// The action token a step, wait, assign, decide or accept record is about; 0 for none.
    pub token: i64,
    /// The executor step that made the record; 0 for none.
    pub step: i32,
    /// The feature an assign record wrote.
    pub feature: String,
    /// What that feature holds since; `None` for every other kind.
    pub value: Option<Box<Value>>,
}

pub(crate) fn document_event_from_wire(event: wire::DocumentEvent) -> Result<DocumentEvent, Error> {
    let time = match event.time {
        Some(time) => value_of(*time)?,
        None => return Err(Error::Decode("document event carries no time".to_owned())),
    };
    Ok(DocumentEvent {
        kind: event.kind,
        time: Box::new(time),
        text: event.text,
        object: event.object.map(|o| object_of(*o)),
        machine: event.machine,
        state: event.state,
        from_state: event.from,
        to_state: event.to,
        target: event.target.map(|o| object_of(*o)),
        event: event.event,
        payload: event.payload,
        alternatives: event.alternatives,
        taken: event.taken,
        token: event.token,
        step: event.step,
        feature: event.feature,
        value: event
            .value
            .map(|value| value_from_wire(value).map(Box::new))
            .transpose()?,
    })
}

/// Encode a typed run event for a service response, its assigned value as `capabilities` allow.
pub fn document_event_to_wire(
    event: &DocumentEvent,
    capabilities: &Capabilities,
) -> Result<wire::DocumentEvent, Error> {
    Ok(wire::DocumentEvent {
        kind: event.kind.clone(),
        time: Some(Box::new(bound_value("trace time", &event.time)?)),
        text: event.text.clone(),
        object: event
            .object
            .as_ref()
            .map(|object| Box::new(object_to_wire(object))),
        machine: event.machine.clone(),
        state: event.state.clone(),
        from: event.from_state.clone(),
        to: event.to_state.clone(),
        target: event
            .target
            .as_ref()
            .map(|target| Box::new(object_to_wire(target))),
        event: event.event.clone(),
        payload: event.payload.clone(),
        alternatives: event.alternatives.clone(),
        taken: event.taken.clone(),
        token: event.token,
        step: event.step,
        feature: event.feature.clone(),
        value: event
            .value
            .as_ref()
            .map(|value| value_to_wire(value, capabilities))
            .transpose()?,
    })
}

fn object_to_wire(object: &ObjectRef) -> wire::DocumentObject {
    use wire::document_value::Kind;
    wire::DocumentObject {
        instance_id: object.id,
        path: object.path.clone(),
        element: object.element.as_ref().map(|element| {
            Box::new(wire::DocumentValue {
                element_type: element.element_type.clone(),
                kind: Some(Kind::ElementId(element.id.clone())),
            })
        }),
        generation: object.generation,
    }
}

impl fmt::Display for DocumentEvent {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}", self.time, self.text)
    }
}

/// One value a document query answers or is bound to.
#[derive(Clone, Debug, PartialEq)]
pub enum DocumentValue {
    /// A model element.
    Element(ElementRef),
    /// An object of the subject.
    Object(ObjectRef),
    /// Text.
    Text(String),
    /// An integer.
    Integer(i64),
    /// An Integer beyond `i64`.
    BigInteger(BigInteger),
    /// An exact Rational; a service answers one an `f64` holds as a `Real`.
    Rational(Rational),
    /// A real number.
    Real(f64),
    /// A boolean.
    Boolean(bool),
    /// A quantity with its unit.
    Quantity(Quantity),
    /// The unbounded value `*`; answered, never bound.
    Infinity,
    /// A verdict; answered, never bound.
    Verdict(DocumentVerdict),
    /// A state; answered, never bound.
    State(DocumentState),
    /// An event; answered, never bound.
    Event(Box<DocumentEvent>),
}

impl fmt::Display for DocumentValue {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Element(v) => v.fmt(f),
            Self::Object(v) => v.fmt(f),
            Self::Text(v) => f.write_str(v),
            Self::Integer(v) => v.fmt(f),
            Self::BigInteger(v) => v.fmt(f),
            Self::Rational(v) => v.fmt(f),
            Self::Real(v) => v.fmt(f),
            Self::Boolean(v) => v.fmt(f),
            Self::Quantity(v) => v.fmt(f),
            Self::Infinity => f.write_str("*"),
            Self::Verdict(v) => v.fmt(f),
            Self::State(v) => v.fmt(f),
            Self::Event(v) => v.fmt(f),
        }
    }
}

/// One row of a document query: the element it is about and one cell per column.
#[derive(Clone, Debug, PartialEq)]
pub struct DocumentRow {
    /// The element the row is about.
    pub element: ElementRef,
    /// The cells, each holding the values of one column.
    pub cells: Vec<Vec<DocumentValue>>,
    /// The verdict a verdict row is.
    pub verdict: Option<DocumentVerdict>,
    /// The object an object, state or event row is about.
    pub object: Option<ObjectRef>,
    /// The state a state row is.
    pub state: Option<DocumentState>,
    /// The event an event row is.
    pub event: Option<DocumentEvent>,
}

/// What a document query answered: its columns and rows, in the service's order.
#[derive(Clone, Debug, PartialEq)]
pub struct DocumentQueryResult {
    /// Column names.
    pub columns: Vec<String>,
    /// Rows.
    pub rows: Vec<DocumentRow>,
    /// The answer as a `QVTSView::QueryResult` view when `as_view` was requested
    /// (`query_result_view` capability); empty otherwise.
    pub result_view: String,
    wire: wire::RunDocumentQueryResponse,
}

impl DocumentQueryResult {
    /// The RunDocumentQuery response this was read from.
    pub fn wire(&self) -> &wire::RunDocumentQueryResponse {
        &self.wire
    }
}

/// The form a document renders to.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum DocumentForm {
    /// Markdown.
    #[default]
    Markdown,
    /// A self-contained HTML page.
    Html,
    /// AsciiDoc.
    AsciiDoc,
}

/// Which ports a rendered view includes.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum RenderViewPorts {
    /// Ports used by rendered edges.
    #[default]
    Minimal,
    /// All declared ports.
    Full,
}

/// How a tree rendering folds a node's owned members into compartment rows.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum RenderViewCompartments {
    /// Only the layout-less members of a tree some Layout positions.
    #[default]
    Positioned,
    /// Every owned usage no Layout, nested definition or package keeps a node.
    Most,
    /// The port usages, with the ports nested under them.
    Ports,
}

impl RenderViewCompartments {
    /// The name the service reads the folding by; empty for the default.
    pub fn as_wire(self) -> &'static str {
        match self {
            RenderViewCompartments::Positioned => "",
            RenderViewCompartments::Most => "most",
            RenderViewCompartments::Ports => "ports",
        }
    }
}

/// How the actors and subjects of cases are drawn.
#[derive(Clone, Copy, Debug, Default, Eq, PartialEq)]
pub enum RenderViewRoles {
    /// Each role of each case as a node of its own, as the notation draws them.
    #[default]
    Separate,
    /// The actors, and the subjects, that have the same name and type in
    /// several cases as one node associated with each of them.
    Shared,
}

impl RenderViewRoles {
    /// The name the service reads the drawing by; empty for the default.
    pub fn as_wire(self) -> &'static str {
        match self {
            RenderViewRoles::Separate => "",
            RenderViewRoles::Shared => "shared",
        }
    }
}

/// Options for [`crate::Connection::render_view_with`] and [`crate::Model::render_view_with`].
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct RenderViewOptions {
    /// Port selection.
    pub ports: RenderViewPorts,
    /// Optional notation elements to draw (`"edge-labels"`, `"all"`, ...).
    pub show: Vec<String>,
    /// Nesting depth below exposed elements; 0 uses the view's own depth.
    pub depth: u32,
    /// Compartment folding mode.
    pub compartments: RenderViewCompartments,
    /// Case actor/subject role mode.
    pub roles: RenderViewRoles,
    /// Written form (`"dot"`, `"svg"`, `"mermaid"`, `"markdown"`, `"html"`, `"asciidoc"`, ...);
    /// empty returns structured data only.
    pub form: String,
    /// Writer color palette.
    pub palette: String,
    /// Writer style name.
    pub style: String,
    /// Edge routing style.
    pub lines: String,
    /// Layout direction.
    pub direction: String,
    /// Element link template.
    pub link: String,
    /// Unplaced-element policy.
    pub unplaced: String,
}

impl RenderViewOptions {
    /// Whether any written-form or writer option is set (requiring `render_view_form`).
    pub fn has_written_options(&self) -> bool {
        !self.form.is_empty()
            || !self.palette.is_empty()
            || !self.style.is_empty()
            || !self.lines.is_empty()
            || !self.direction.is_empty()
            || !self.link.is_empty()
            || !self.unplaced.is_empty()
    }
}

/// One attribute bound on a `QVTSView::QueryResult` view header.
#[derive(Clone, Debug, Default, Eq, PartialEq)]
pub struct RenderHeaderField {
    /// Attribute name (for example `query`, `source`, `outcome`, `provenance`).
    pub name: String,
    /// Attribute value.
    pub value: String,
}

/// A source location carried by a rendered node, edge, or row.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct RenderSpan {
    /// Source file path or name.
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

/// One feature rendered on a node boundary.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct RenderPort {
    /// Stable identifier within the rendered view.
    pub id: String,
    /// The declared feature's EffectiveID, carried by a written form's `{id}` anchor.
    pub element_id: String,
    /// Port name.
    pub name: String,
    /// Port type name.
    pub port_type: String,
    /// Port direction.
    pub direction: String,
    /// The node's owner has the port from its type rather than declares it; the
    /// notation draws `^` before `name`.
    pub inherited: bool,
}

/// Node position and size, when stated.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct RenderGeometry {
    /// Horizontal position.
    pub x: f64,
    /// Vertical position.
    pub y: f64,
    /// Width when size is stated.
    pub width: f64,
    /// Height when size is stated.
    pub height: f64,
    /// Whether width and height are present.
    pub has_size: bool,
    /// Whether the node is collapsed.
    pub collapsed: bool,
    /// Whether the layout only folds or hides the node, so x and y carry no position.
    pub unplaced: bool,
    /// Whether the node's layout hides its keyword line.
    pub keyword_hidden: bool,
}

/// Visual properties shared by nodes and edges.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderStyle {
    /// Fill color or pattern.
    pub fill: String,
    /// Line color or pattern.
    pub line: String,
    /// Text color or pattern.
    pub text: String,
    /// Font family.
    pub font: String,
    /// Font size.
    pub font_size: f64,
    /// Whether text is bold.
    pub bold: bool,
    /// Whether text is italic.
    pub italic: bool,
    /// Thickness of the outline, or of an edge's line, in points; 0 when unstated.
    pub line_width: f64,
}

/// A routed edge point.
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct RenderPoint {
    /// Horizontal coordinate.
    pub x: f64,
    /// Vertical coordinate.
    pub y: f64,
}

/// One flattened rendered node; parents precede children.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderNode {
    /// Stable identifier within the rendered view.
    pub id: String,
    /// The declared element's EffectiveID, carried by a written form's `{id}` anchor.
    pub element_id: String,
    /// Rendered node kind.
    pub kind: String,
    /// Display name.
    pub name: String,
    /// Whether the name was synthesized.
    pub name_synthesized: bool,
    /// Type name.
    pub node_type: String,
    /// Additional node detail.
    pub detail: String,
    /// Rendered node text.
    pub text: String,
    /// Whether this node stands in for an omitted element.
    pub stand_in: bool,
    /// The owner the node is drawn or listed under has the usage through typing,
    /// subclassification or subsetting rather than declares it; the notation
    /// draws `^` before `name`.
    pub inherited: bool,
    /// The state's substates run in parallel; the notation writes «parallel»
    /// under the name.
    pub parallel: bool,
    /// Parent node identifier.
    pub parent: String,
    /// The compartment of the parent this node is a row of ("attributes",
    /// "parts", "ports", ...); empty for a node drawn as a box.
    pub compartment: String,
    /// The notation outline derived from the node's metaclass; empty when the
    /// server withholds the render_node_shape capability.
    pub shape: String,
    /// Ports included for this node.
    pub ports: Vec<RenderPort>,
    /// Source location, when available.
    pub origin: Option<RenderSpan>,
    /// Position and size, when stated.
    pub geometry: Option<RenderGeometry>,
    /// Visual properties, when stated.
    pub style: Option<RenderStyle>,
}

/// A rendered edge between two nodes.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderEdge {
    /// The connection's EffectiveID, carried by a written form's `{id}` anchor.
    pub element_id: String,
    /// Source node identifier.
    pub from: String,
    /// Target node identifier.
    pub to: String,
    /// Source port identifier.
    pub from_port: String,
    /// Target port identifier.
    pub to_port: String,
    /// Display label.
    pub label: String,
    /// Edge name.
    pub name: String,
    /// Rendered edge kind.
    pub kind: String,
    /// Source location, when available.
    pub origin: Option<RenderSpan>,
    /// Routed edge points.
    pub route: Vec<RenderPoint>,
    /// Visual properties, when stated.
    pub style: Option<RenderStyle>,
}

/// The drawing surface, when stated by the view.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderCanvas {
    /// Coordinate unit.
    pub unit: String,
    /// Canvas width.
    pub width: f64,
    /// Canvas height.
    pub height: f64,
    /// Whether width and height are present.
    pub has_size: bool,
}

/// A rendered table row.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderRow {
    /// Rendered cell values.
    pub cells: Vec<String>,
    /// Source location, when available.
    pub origin: Option<RenderSpan>,
}

/// The view frame of SysML v2 §8.2.3.26 round a graph-shaped rendering.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderFrame {
    /// The view's name, in the name compartment.
    pub name: String,
    /// The view definition named after the name, when typed.
    pub type_name: String,
    /// The lines of the top-right compartment: the exposes.
    pub exposes: Vec<String>,
    /// The lines of the bottom-left compartment: the filters.
    pub filters: Vec<String>,
    /// The lines of the bottom-right compartment: the view's annotations.
    pub annotations: Vec<String>,
}

/// A rendered note and its optional node or edge anchor.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderNote {
    /// Note text.
    pub text: String,
    /// Node identifier this note is anchored to.
    pub anchor: String,
    /// Source node identifier for an edge anchor.
    pub edge_from: String,
    /// Target node identifier for an edge anchor.
    pub edge_to: String,
    /// Horizontal position.
    pub x: f64,
    /// Vertical position.
    pub y: f64,
    /// Width when size is stated.
    pub width: f64,
    /// Height when size is stated.
    pub height: f64,
    /// Whether width and height are present.
    pub has_size: bool,
    /// Source location, when available.
    pub origin: Option<RenderSpan>,
}

/// The complete machine-readable rendering of a named or targeted pseudo-view.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct RenderedView {
    /// Qualified view name or pseudo-view name.
    pub view: String,
    /// Rendered view kind.
    pub kind: String,
    /// Declared rendering statement.
    pub stated: String,
    /// Rendered nodes in parent-before-child order.
    pub nodes: Vec<RenderNode>,
    /// Rendered edges.
    pub edges: Vec<RenderEdge>,
    /// Table column names.
    pub columns: Vec<String>,
    /// Rendered table rows.
    pub rows: Vec<RenderRow>,
    /// Header attributes of a `QVTSView::QueryResult` view.
    pub header: Vec<RenderHeaderField>,
    /// Canvas, when stated.
    pub canvas: Option<RenderCanvas>,
    /// Rendered notes.
    pub notes: Vec<RenderNote>,
    /// Renderer notices.
    pub notices: Vec<String>,
    /// The optional notation elements the rendering drew.
    pub shown: Vec<String>,
    /// The view frame; `None` for a frameless rendering.
    pub frame: Option<RenderFrame>,
    /// The written rendering when `RenderViewOptions::form` was set; empty otherwise.
    pub text: String,
    wire: wire::RenderViewResponse,
}

impl RenderedView {
    /// The RenderView response this value was decoded from.
    pub fn wire(&self) -> &wire::RenderViewResponse {
        &self.wire
    }
}

pub(crate) fn rendered_view_of(response: wire::RenderViewResponse) -> RenderedView {
    let wire = response.clone();
    let span = |span: wire::Span| RenderSpan {
        file: span.file,
        start_line: span.start_line,
        start_col: span.start_col,
        end_line: span.end_line,
        end_col: span.end_col,
    };
    let style = |style: wire::RenderStyle| RenderStyle {
        fill: style.fill,
        line: style.line,
        text: style.text,
        font: style.font,
        font_size: style.font_size,
        bold: style.bold,
        italic: style.italic,
        line_width: style.line_width,
    };
    RenderedView {
        view: response.view,
        kind: response.kind,
        stated: response.stated,
        nodes: response
            .nodes
            .into_iter()
            .map(|node| RenderNode {
                id: node.id,
                element_id: node.element_id,
                kind: node.kind,
                name: node.name,
                name_synthesized: node.name_synthesized,
                node_type: node.r#type,
                detail: node.detail,
                text: node.text,
                stand_in: node.stand_in,
                inherited: node.inherited,
                parallel: node.parallel,
                parent: node.parent,
                compartment: node.compartment,
                shape: node.shape,
                ports: node
                    .ports
                    .into_iter()
                    .map(|port| RenderPort {
                        id: port.id,
                        element_id: port.element_id,
                        name: port.name,
                        port_type: port.r#type,
                        direction: port.direction,
                        inherited: port.inherited,
                    })
                    .collect(),
                origin: node.origin.map(span),
                geometry: node.geometry.map(|geometry| RenderGeometry {
                    x: geometry.x,
                    y: geometry.y,
                    width: geometry.width,
                    height: geometry.height,
                    has_size: geometry.has_size,
                    collapsed: geometry.collapsed,
                    unplaced: geometry.unplaced,
                    keyword_hidden: geometry.keyword_hidden,
                }),
                style: node.style.map(style),
            })
            .collect(),
        edges: response
            .edges
            .into_iter()
            .map(|edge| RenderEdge {
                element_id: edge.element_id,
                from: edge.from,
                to: edge.to,
                from_port: edge.from_port,
                to_port: edge.to_port,
                label: edge.label,
                name: edge.name,
                kind: edge.kind,
                origin: edge.origin.map(span),
                route: edge
                    .route
                    .into_iter()
                    .map(|point| RenderPoint {
                        x: point.x,
                        y: point.y,
                    })
                    .collect(),
                style: edge.style.map(style),
            })
            .collect(),
        columns: response.columns,
        rows: response
            .rows
            .into_iter()
            .map(|row| RenderRow {
                cells: row.cells,
                origin: row.origin.map(span),
            })
            .collect(),
        header: response
            .header
            .into_iter()
            .map(|field| RenderHeaderField {
                name: field.name,
                value: field.value,
            })
            .collect(),
        canvas: response.canvas.map(|canvas| RenderCanvas {
            unit: canvas.unit,
            width: canvas.width,
            height: canvas.height,
            has_size: canvas.has_size,
        }),
        notes: response
            .notes
            .into_iter()
            .map(|note| RenderNote {
                text: note.text,
                anchor: note.anchor,
                edge_from: note.edge_from,
                edge_to: note.edge_to,
                x: note.x,
                y: note.y,
                width: note.width,
                height: note.height,
                has_size: note.has_size,
                origin: note.origin.map(span),
            })
            .collect(),
        notices: response.notices,
        shown: response.shown,
        frame: response.frame.map(|frame| RenderFrame {
            name: frame.name,
            type_name: frame.r#type,
            exposes: frame.exposes,
            filters: frame.filters,
            annotations: frame.annotations,
        }),
        text: response.text,
        wire,
    }
}

#[cfg(test)]
mod render_view_tests {
    use super::*;

    #[test]
    fn rendered_view_decoder_preserves_fields_and_optional_messages() {
        let response = wire::RenderViewResponse {
            view: "Demo::view".to_owned(),
            kind: "interconnection".to_owned(),
            stated: "rendered".to_owned(),
            nodes: vec![
                wire::RenderNode {
                    id: "n0".to_owned(),
                    element_id: "Demo__root".to_owned(),
                    kind: "part".to_owned(),
                    name: "root".to_owned(),
                    name_synthesized: true,
                    r#type: "Demo::Part".to_owned(),
                    detail: "detail".to_owned(),
                    text: "text".to_owned(),
                    stand_in: true,
                    parallel: true,
                    shape: "stadium".to_owned(),
                    ports: vec![wire::RenderPort {
                        id: "n0.0".to_owned(),
                        element_id: "Demo__API__api".to_owned(),
                        name: "api".to_owned(),
                        r#type: "Demo::API".to_owned(),
                        direction: "inout".to_owned(),
                        inherited: true,
                    }],
                    origin: Some(wire::Span {
                        file: "views.sysml".to_owned(),
                        start_line: 4,
                        ..Default::default()
                    }),
                    geometry: Some(wire::RenderGeometry {
                        x: 1.0,
                        y: 2.0,
                        width: 3.0,
                        height: 4.0,
                        has_size: true,
                        collapsed: true,
                        unplaced: true,
                        keyword_hidden: true,
                    }),
                    style: Some(wire::RenderStyle {
                        fill: "#fff".to_owned(),
                        font_size: 12.0,
                        bold: true,
                        italic: true,
                        line_width: 2.5,
                        ..Default::default()
                    }),
                    ..Default::default()
                },
                wire::RenderNode::default(),
            ],
            edges: vec![wire::RenderEdge {
                element_id: "Demo__link".to_owned(),
                from: "n0".to_owned(),
                to: "n1".to_owned(),
                from_port: "n0.0".to_owned(),
                to_port: "n1.0".to_owned(),
                label: "wire".to_owned(),
                name: "wire".to_owned(),
                kind: "connection".to_owned(),
                route: vec![wire::RenderPoint { x: 2.0, y: 3.0 }],
                ..Default::default()
            }],
            columns: vec!["a".to_owned()],
            rows: vec![wire::RenderRow {
                cells: vec!["x".to_owned()],
                ..Default::default()
            }],
            canvas: Some(wire::RenderCanvas {
                unit: "px".to_owned(),
                width: 800.0,
                height: 400.0,
                has_size: true,
            }),
            notes: vec![wire::RenderNote {
                text: "note".to_owned(),
                anchor: "n0".to_owned(),
                edge_from: "n0".to_owned(),
                edge_to: "n1".to_owned(),
                has_size: true,
                ..Default::default()
            }],
            notices: vec!["notice".to_owned()],
            shown: vec!["port-symbols".to_owned(), "compartments".to_owned()],
            frame: Some(wire::RenderFrame {
                name: "Demo::view".to_owned(),
                r#type: "ViewDef".to_owned(),
                exposes: vec!["expose Demo::car".to_owned()],
                ..Default::default()
            }),
            ..Default::default()
        };

        let rendered = rendered_view_of(response);
        assert_eq!(rendered.view, "Demo::view");
        assert_eq!(rendered.nodes[0].element_id, "Demo__root");
        assert_eq!(rendered.nodes[0].ports[0].element_id, "Demo__API__api");
        assert_eq!(rendered.edges[0].element_id, "Demo__link");
        assert!(rendered.nodes[0].name_synthesized);
        assert_eq!(rendered.nodes[0].ports[0].direction, "inout");
        assert!(rendered.nodes[0].ports[0].inherited);
        assert!(!rendered.nodes[0].inherited);
        assert!(rendered.nodes[0].parallel);
        assert_eq!(rendered.nodes[0].shape, "stadium");
        assert_eq!(rendered.nodes[0].origin.as_ref().unwrap().start_line, 4);
        assert!(rendered.nodes[0].geometry.as_ref().unwrap().collapsed);
        assert!(rendered.nodes[0].geometry.as_ref().unwrap().unplaced);
        assert_eq!(rendered.nodes[0].style.as_ref().unwrap().font_size, 12.0);
        assert!(rendered.nodes[1].origin.is_none());
        assert!(rendered.nodes[1].geometry.is_none());
        assert!(rendered.nodes[1].style.is_none());
        assert_eq!(rendered.edges[0].from_port, "n0.0");
        assert!(rendered.edges[0].origin.is_none());
        assert!(rendered.edges[0].style.is_none());
        assert_eq!(rendered.edges[0].route[0].x, 2.0);
        assert_eq!(rendered.rows[0].cells, vec!["x".to_owned()]);
        assert!(rendered.rows[0].origin.is_none());
        assert!(rendered.canvas.as_ref().unwrap().has_size);
        assert_eq!(rendered.notes[0].edge_to, "n1");
        assert!(rendered.notes[0].origin.is_none());
        assert_eq!(rendered.notices, vec!["notice".to_owned()]);
        assert_eq!(
            rendered.shown,
            vec!["port-symbols".to_owned(), "compartments".to_owned()]
        );

        let frame = rendered.frame.as_ref().unwrap();
        assert_eq!(
            (frame.name.as_str(), frame.type_name.as_str()),
            ("Demo::view", "ViewDef")
        );
        assert_eq!(frame.exposes, vec!["expose Demo::car".to_owned()]);
        assert!(frame.filters.is_empty());

        let empty = rendered_view_of(wire::RenderViewResponse::default());
        assert!(empty.canvas.is_none());
        assert!(empty.frame.is_none());
        assert!(empty.nodes.is_empty());
    }
}

pub(crate) fn bindings_to_wire<K: AsRef<str>>(
    bindings: &[(K, Vec<DocumentValue>)],
) -> Result<Vec<wire::DocumentQueryBinding>, Error> {
    bindings
        .iter()
        .map(|(parameter, values)| {
            let parameter = parameter.as_ref();
            Ok(wire::DocumentQueryBinding {
                parameter: parameter.to_owned(),
                values: values
                    .iter()
                    .map(|value| bound_value(parameter, value))
                    .collect::<Result<_, _>>()?,
            })
        })
        .collect()
}

/// Whether a wire binding sends an exact Rational, which needs `rational_values`.
pub(crate) fn binding_holds_rational(binding: &wire::DocumentQueryBinding) -> bool {
    use wire::document_value::Kind;
    binding.values.iter().any(|value| match &value.kind {
        Some(Kind::RationalValue(_)) => true,
        Some(Kind::Quantity(quantity)) => matches!(
            quantity.magnitude,
            Some(wire::quantity::Magnitude::RationalMagnitude(_))
        ),
        _ => false,
    })
}

/// Rewrite each Rational a binding sends that an `f64` holds exactly as that `f64`, for a service without `rational_values`.
pub(crate) fn binding_rationals_as_reals(binding: &mut wire::DocumentQueryBinding) {
    use wire::document_value::Kind;
    for value in &mut binding.values {
        match &mut value.kind {
            Some(Kind::RationalValue(terms)) => {
                if let Some(x) = wire_exact_f64(terms) {
                    value.kind = Some(Kind::RealValue(x));
                }
            }
            Some(Kind::Quantity(quantity)) => quantity_rational_as_real(quantity),
            _ => {}
        }
    }
}

/// Whether a wire binding sends an Integer beyond int64, which needs `big_int_values`.
pub(crate) fn binding_holds_big_int(binding: &wire::DocumentQueryBinding) -> bool {
    use wire::document_value::Kind;
    binding.values.iter().any(|value| match &value.kind {
        Some(Kind::BigIntValue(_)) => true,
        Some(Kind::Quantity(quantity)) => matches!(
            quantity.magnitude,
            Some(wire::quantity::Magnitude::BigIntMagnitude(_))
        ),
        _ => false,
    })
}

fn bound_value(parameter: &str, value: &DocumentValue) -> Result<wire::DocumentValue, Error> {
    use wire::document_value::Kind;
    let refuse = |why: &str| {
        Error::InvalidRequest(format!("binding {parameter:?} cannot carry {value}: {why}"))
    };
    let kind = match value {
        DocumentValue::Element(element) => Kind::ElementId(element.id.clone()),
        DocumentValue::Object(object) => {
            if object.id == 0 && object.path.is_empty() {
                return Err(refuse(
                    "an object is bound by id or by path; neither was given",
                ));
            }
            Kind::Object(Box::new(wire::DocumentObject {
                instance_id: object.id,
                path: object.path.clone(),
                element: None,
                generation: object.generation,
            }))
        }
        DocumentValue::Text(text) => Kind::StringValue(text.clone()),
        DocumentValue::Integer(v) => Kind::IntValue(*v),
        DocumentValue::BigInteger(v) => Kind::BigIntValue(v.as_str().to_owned()),
        DocumentValue::Rational(v) => Kind::RationalValue(rational_to_wire(v)),
        DocumentValue::Real(v) => Kind::RealValue(*v),
        DocumentValue::Boolean(v) => Kind::BoolValue(*v),
        DocumentValue::Quantity(quantity) => {
            Kind::Quantity(quantity_to_wire(quantity).map_err(|error| refuse(&error.to_string()))?)
        }
        DocumentValue::Infinity => {
            return Err(refuse(
                "the unbounded value is answered by queries, not bound to them",
            ))
        }
        DocumentValue::Verdict(_) => {
            return Err(refuse(
                "a verdict is answered by queries, not bound to them",
            ))
        }
        DocumentValue::State(_) => {
            return Err(refuse(
                "a state row is answered by queries, not bound to them",
            ))
        }
        DocumentValue::Event(_) => {
            return Err(refuse(
                "an event row is answered by queries, not bound to them",
            ))
        }
    };
    Ok(wire::DocumentValue {
        element_type: String::new(),
        kind: Some(kind),
    })
}

pub(crate) fn result_of(
    response: wire::RunDocumentQueryResponse,
) -> Result<DocumentQueryResult, Error> {
    let wire = response.clone();
    let result_view = response.result_view;
    Ok(DocumentQueryResult {
        columns: response.columns.into_iter().map(|c| c.name).collect(),
        rows: response
            .rows
            .into_iter()
            .map(row_of)
            .collect::<Result<_, _>>()?,
        result_view,
        wire,
    })
}

fn row_of(row: wire::DocumentQueryRow) -> Result<DocumentRow, Error> {
    let cells = row
        .cells
        .into_iter()
        .map(|cell| cell.values.into_iter().map(value_of).collect())
        .collect::<Result<_, Error>>()?;
    let element = row.element.unwrap_or_default();
    let mut out = DocumentRow {
        element: ElementRef::default(),
        cells,
        verdict: None,
        object: None,
        state: None,
        event: None,
    };
    match element.kind {
        Some(wire::document_value::Kind::Verdict(_))
        | Some(wire::document_value::Kind::Object(_))
        | Some(wire::document_value::Kind::State(_))
        | Some(wire::document_value::Kind::Event(_)) => match value_of(element)? {
            DocumentValue::Verdict(verdict) => {
                out.element = verdict.assertion.clone();
                out.verdict = Some(verdict);
            }
            DocumentValue::Object(object) => {
                out.element = object.element.clone().unwrap_or_default();
                out.object = Some(object);
            }
            DocumentValue::State(state) => {
                out.element = state.object.element.clone().unwrap_or_default();
                out.object = Some(state.object.clone());
                out.state = Some(state);
            }
            DocumentValue::Event(event) => {
                out.element = event
                    .object
                    .as_ref()
                    .and_then(|object| object.element.clone())
                    .unwrap_or_default();
                out.object = event.object.clone();
                out.event = Some(*event);
            }
            _ => unreachable!("the arms matched above decode to themselves"),
        },
        _ => out.element = element_of(&element),
    }
    Ok(out)
}

fn element_of(value: &wire::DocumentValue) -> ElementRef {
    match &value.kind {
        Some(wire::document_value::Kind::ElementId(id)) => ElementRef {
            id: id.clone(),
            element_type: value.element_type.clone(),
        },
        _ => ElementRef {
            id: String::new(),
            element_type: value.element_type.clone(),
        },
    }
}

fn boxed_element(value: Option<Box<wire::DocumentValue>>) -> ElementRef {
    value.map(|v| element_of(&v)).unwrap_or_default()
}

fn object_of(object: wire::DocumentObject) -> ObjectRef {
    ObjectRef {
        id: object.instance_id,
        path: object.path,
        element: object.element.map(|v| element_of(&v)),
        generation: object.generation,
    }
}

impl TryFrom<wire::DocumentValue> for DocumentValue {
    type Error = Error;

    fn try_from(value: wire::DocumentValue) -> Result<Self, Error> {
        value_of(value)
    }
}

fn value_of(value: wire::DocumentValue) -> Result<DocumentValue, Error> {
    use wire::document_value::Kind;
    let element_type = value.element_type;
    Ok(match value.kind {
        Some(Kind::ElementId(id)) => DocumentValue::Element(ElementRef { id, element_type }),
        Some(Kind::StringValue(v)) => DocumentValue::Text(v),
        Some(Kind::IntValue(v)) => DocumentValue::Integer(v),
        Some(Kind::BigIntValue(v)) => DocumentValue::BigInteger(BigInteger::parse(&v)?),
        Some(Kind::RationalValue(v)) => DocumentValue::Rational(rational_from_wire(&v)?),
        Some(Kind::RealValue(v)) => DocumentValue::Real(v),
        Some(Kind::BoolValue(v)) => DocumentValue::Boolean(v),
        Some(Kind::Infinity(true)) => DocumentValue::Infinity,
        Some(Kind::Infinity(false)) => {
            return Err(Error::Decode(
                "the infinity arm states no value unless it is true".to_owned(),
            ))
        }
        Some(Kind::Quantity(q)) => DocumentValue::Quantity(quantity_from_wire(q)?),
        Some(Kind::Object(object)) => DocumentValue::Object(object_of(*object)),
        Some(Kind::Verdict(verdict)) => {
            let verdict = *verdict;
            DocumentValue::Verdict(DocumentVerdict {
                assertion: boxed_element(verdict.assertion),
                kind: verdict.kind,
                text: verdict.text,
                path: verdict.path,
                status: verdict.verdict,
                condition: verdict.condition,
                reason: verdict.reason,
                verification: verdict.verification,
            })
        }
        Some(Kind::State(state)) => {
            let state = *state;
            DocumentValue::State(DocumentState {
                object: object_of(state.object.map(|o| *o).unwrap_or_default()),
                machine: state.machine,
                name: state.name,
                path: state.state_path,
                state: state.state.map(|s| element_of(&s)),
                region: state.region,
                enclosing: state.enclosing,
            })
        }
        Some(Kind::Event(event)) => {
            let event = *event;
            let time = match event.time {
                Some(time) => value_of(*time)?,
                None => return Err(Error::Decode("document event carries no time".to_owned())),
            };
            DocumentValue::Event(Box::new(DocumentEvent {
                kind: event.kind,
                time: Box::new(time),
                text: event.text,
                object: event.object.map(|o| object_of(*o)),
                machine: event.machine,
                state: event.state,
                from_state: event.from,
                to_state: event.to,
                target: event.target.map(|o| object_of(*o)),
                event: event.event,
                payload: event.payload,
                alternatives: event.alternatives,
                taken: event.taken,
                token: event.token,
                step: event.step,
                feature: event.feature,
                value: event
                    .value
                    .map(|value| value_from_wire(value).map(Box::new))
                    .transpose()?,
            }))
        }
        None => {
            return Err(Error::Decode(
                "the service answered a document value with no kind".to_owned(),
            ))
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::domain::Magnitude;

    #[test]
    fn bindings_carry_what_queries_read() {
        let bound = bindings_to_wire(&[(
            "x",
            vec![
                DocumentValue::Element(ElementRef::new("P::a")),
                DocumentValue::Object(ObjectRef::at("v.e")),
                DocumentValue::Integer(3),
                DocumentValue::Quantity(Quantity {
                    value_type: String::new(),
                    magnitude: Magnitude::Integer(2),
                    unit: String::new(),
                    unit_term: None,
                }),
            ],
        )])
        .unwrap();
        assert_eq!(bound[0].parameter, "x");
        assert_eq!(bound[0].values.len(), 4);
    }

    #[test]
    fn a_wide_integer_crosses_as_big_int_value() {
        use wire::document_value::Kind;
        let wide = BigInteger::parse("1180591620717411303424").unwrap();
        let bound =
            bindings_to_wire(&[("n", vec![DocumentValue::BigInteger(wide.clone())])]).unwrap();
        assert_eq!(
            bound[0].values[0].kind,
            Some(Kind::BigIntValue("1180591620717411303424".to_owned()))
        );
        assert!(binding_holds_big_int(&bound[0]));
        let read = DocumentValue::try_from(bound[0].values[0].clone()).unwrap();
        assert_eq!(read, DocumentValue::BigInteger(wide.clone()));
        assert_eq!(read.to_string(), "1180591620717411303424");

        let magnitude = bindings_to_wire(&[(
            "m",
            vec![DocumentValue::Quantity(Quantity {
                value_type: String::new(),
                magnitude: Magnitude::BigInteger(wide),
                unit: String::new(),
                unit_term: None,
            })],
        )])
        .unwrap();
        assert!(binding_holds_big_int(&magnitude[0]));
        let narrow = bindings_to_wire(&[("n", vec![DocumentValue::Integer(i64::MAX)])]).unwrap();
        assert!(!binding_holds_big_int(&narrow[0]));
    }

    #[test]
    fn an_exact_rational_crosses_as_rational_value() {
        use wire::document_value::Kind;
        let third = Rational::parse("1", "3").unwrap();
        let bound =
            bindings_to_wire(&[("q", vec![DocumentValue::Rational(third.clone())])]).unwrap();
        assert!(matches!(
            &bound[0].values[0].kind,
            Some(Kind::RationalValue(r)) if r.numerator == "1" && r.denominator == "3"
        ));
        assert!(binding_holds_rational(&bound[0]));
        assert!(!binding_holds_big_int(&bound[0]));
        let read = DocumentValue::try_from(bound[0].values[0].clone()).unwrap();
        assert_eq!(read, DocumentValue::Rational(third.clone()));
        assert_eq!(read.to_string(), "1/3");
        let magnitude = bindings_to_wire(&[(
            "m",
            vec![DocumentValue::Quantity(Quantity {
                value_type: String::new(),
                magnitude: Magnitude::Rational(third),
                unit: String::new(),
                unit_term: None,
            })],
        )])
        .unwrap();
        assert!(binding_holds_rational(&magnitude[0]));
        let real = bindings_to_wire(&[("x", vec![DocumentValue::Real(0.5)])]).unwrap();
        assert!(!binding_holds_rational(&real[0]));
    }

    #[test]
    fn answers_are_refused_as_bindings() {
        for value in [
            DocumentValue::Infinity,
            DocumentValue::Object(ObjectRef::default()),
            DocumentValue::Quantity(Quantity {
                value_type: String::new(),
                magnitude: Magnitude::Real(1.0),
                unit: "kg".to_owned(),
                unit_term: None,
            }),
        ] {
            let error = bindings_to_wire(&[("p", vec![value])]).unwrap_err();
            assert!(matches!(error, Error::InvalidRequest(_)), "{error}");
        }
    }

    #[test]
    fn an_object_naming_no_element_has_none() {
        let value = DocumentValue::try_from(wire::DocumentValue {
            element_type: String::new(),
            kind: Some(wire::document_value::Kind::Object(Box::new(
                wire::DocumentObject {
                    instance_id: 7,
                    path: "car.engine".to_owned(),
                    element: None,
                    generation: 0,
                },
            ))),
        })
        .unwrap();
        match value {
            DocumentValue::Object(object) => assert_eq!(object.element, None),
            other => panic!("expected an object, got {other:?}"),
        }
    }

    #[test]
    fn verdict_rows_name_their_assertion() {
        use wire::document_value::Kind;
        let response = wire::RunDocumentQueryResponse {
            columns: vec![wire::DocumentQueryColumn {
                name: "status".to_owned(),
            }],
            rows: vec![wire::DocumentQueryRow {
                element: Some(wire::DocumentValue {
                    element_type: String::new(),
                    kind: Some(Kind::Verdict(Box::new(wire::DocumentVerdict {
                        assertion: Some(Box::new(wire::DocumentValue {
                            element_type: "RequirementUsage".to_owned(),
                            kind: Some(Kind::ElementId("P::r".to_owned())),
                        })),
                        verdict: "pass".to_owned(),
                        text: "r".to_owned(),
                        ..Default::default()
                    }))),
                }),
                cells: vec![wire::DocumentQueryCell {
                    values: vec![wire::DocumentValue {
                        element_type: String::new(),
                        kind: Some(Kind::StringValue("pass".to_owned())),
                    }],
                }],
            }],
            result_view: String::new(),
        };
        let result = result_of(response).unwrap();
        assert_eq!(result.columns, ["status"]);
        let row = &result.rows[0];
        assert_eq!(row.element.id, "P::r");
        assert_eq!(row.verdict.as_ref().unwrap().status, "pass");
        assert_eq!(row.cells[0], [DocumentValue::Text("pass".to_owned())]);
    }
}
