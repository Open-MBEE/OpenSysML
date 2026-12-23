import { fromJson, type JsonValue } from "@bufbuild/protobuf";
import { RenderViewResponseSchema } from "../generated/sysml_pb.js";
import type {
  RenderCanvas as PbRenderCanvas,
  RenderEdge as PbRenderEdge,
  RenderGeometry as PbRenderGeometry,
  RenderNode as PbRenderNode,
  RenderFrame as PbRenderFrame,
  RenderNote as PbRenderNote,
  RenderPoint as PbRenderPoint,
  RenderPort as PbRenderPort,
  RenderRow as PbRenderRow,
  RenderStyle as PbRenderStyle,
  Span as PbSpan,
  RenderViewResponse,
} from "../generated/sysml_pb.js";

export interface RenderSpan {
  file: string;
  startLine: number;
  startCol: number;
  endLine: number;
  endCol: number;
}

export interface RenderPort {
  id: string;
  /** The declared feature's EffectiveID, the id a written form's `{id}` anchor carries. */
  elementId: string;
  name: string;
  type: string;
  direction: string;
  /** The node's owner has the port from its type rather than declares it; the notation draws `^` before `name`. */
  inherited: boolean;
}

export interface RenderGeometry {
  x: number;
  y: number;
  width: number;
  height: number;
  hasSize: boolean;
  collapsed: boolean;
  /** The layout only folds or hides the node: x and y carry no position. */
  unplaced: boolean;
  /** The node's Layout hides its keyword line: its name heads its box. */
  keywordHidden: boolean;
}

export interface RenderStyle {
  fill: string;
  line: string;
  text: string;
  font: string;
  fontSize: number;
  bold: boolean;
  italic: boolean;
  /** The thickness of the outline, or of an edge's line, in points; 0 when unstated. */
  lineWidth: number;
}

export interface RenderPoint {
  x: number;
  y: number;
}

export interface RenderNode {
  id: string;
  /** The declared element's EffectiveID, the id a written form's `{id}` anchor carries; empty for one drawn from no identified element. */
  elementId: string;
  kind: string;
  name: string;
  nameSynthesized: boolean;
  type: string;
  detail: string;
  text: string;
  /** On an item box drawn on a connection line: `right` toward the line's second end, `left` toward its first; empty otherwise. */
  arrow: string;
  standIn: boolean;
  /** The owner the node is drawn or listed under has the usage through typing, subclassification or subsetting rather than declares it; the notation draws `^` before `name`. */
  inherited: boolean;
  /** The state's substates run in parallel; the notation writes «parallel» under the name. */
  parallel: boolean;
  /** The notation outline derived from the node's metaclass; empty when the server withholds it. */
  shape: string;
  parent: string;
  /** The compartment of the parent this node is a row of ("attributes", "parts", ...); empty for a box. */
  compartment: string;
  ports: readonly RenderPort[];
  origin?: RenderSpan;
  geometry?: RenderGeometry;
  style?: RenderStyle;
}

export interface RenderEdge {
  /** The connection's EffectiveID, the id a written form's `{id}` anchor carries. */
  elementId: string;
  from: string;
  to: string;
  fromPort: string;
  toPort: string;
  label: string;
  name: string;
  kind: string;
  origin?: RenderSpan;
  route: readonly RenderPoint[];
  style?: RenderStyle;
}

export interface RenderCanvas {
  unit: string;
  width: number;
  height: number;
  hasSize: boolean;
}

export interface RenderRow {
  cells: readonly string[];
  origin?: RenderSpan;
}

export interface RenderNote {
  text: string;
  anchor: string;
  edgeFrom: string;
  edgeTo: string;
  x: number;
  y: number;
  width: number;
  height: number;
  hasSize: boolean;
  origin?: RenderSpan;
}

/** The view frame of SysML v2 §8.2.3.26 round a graph-shaped rendering. */
export interface RenderFrame {
  name: string;
  type: string;
  exposes: readonly string[];
  filters: readonly string[];
  annotations: readonly string[];
}

export interface RenderViewOptions {
  ports?: "minimal" | "full";
  show?: readonly string[];
  depth?: number;
  compartments?: "positioned" | "most" | "ports";
  roles?: "separate" | "shared";
  form?: "text" | "mermaid" | "markdown" | "dot" | "plantuml" | "d2" | "drawio" | "csv" | "tsv" | "html" | "asciidoc";
  palette?: string;
  style?: "pilot" | "cameo";
  lines?: "splines" | "ortho" | "polyline";
  direction?: "TB" | "LR" | "RL" | "BT";
  link?: string;
  unplaced?: "omit" | "strip";
}

export interface RenderHeaderField {
  name: string;
  value: string;
}

export interface RenderedView {
  view: string;
  kind: string;
  stated: string;
  nodes: readonly RenderNode[];
  edges: readonly RenderEdge[];
  columns: readonly string[];
  rows: readonly RenderRow[];
  canvas?: RenderCanvas;
  notes: readonly RenderNote[];
  notices: readonly string[];
  /** The optional notation elements the rendering drew. */
  shown: readonly string[];
  /** The view frame; absent for a frameless rendering. */
  frame?: RenderFrame;
  text: string;
  header: readonly RenderHeaderField[];
}

function spanOf(span: PbSpan | undefined): RenderSpan | undefined {
  return span === undefined
    ? undefined
    : {
        file: span.file,
        startLine: span.startLine,
        startCol: span.startCol,
        endLine: span.endLine,
        endCol: span.endCol,
      };
}

function geometryOf(geometry: PbRenderGeometry | undefined): RenderGeometry | undefined {
  return geometry === undefined
    ? undefined
    : {
        x: geometry.x,
        y: geometry.y,
        width: geometry.width,
        height: geometry.height,
        hasSize: geometry.hasSize,
        collapsed: geometry.collapsed,
        unplaced: geometry.unplaced,
        keywordHidden: geometry.keywordHidden,
      };
}

function styleOf(style: PbRenderStyle | undefined): RenderStyle | undefined {
  return style === undefined
    ? undefined
    : {
        fill: style.fill,
        line: style.line,
        text: style.text,
        font: style.font,
        fontSize: style.fontSize,
        bold: style.bold,
        italic: style.italic,
        lineWidth: style.lineWidth,
      };
}

function portOf(port: PbRenderPort): RenderPort {
  return { id: port.id, elementId: port.elementId, name: port.name, type: port.type, direction: port.direction, inherited: port.inherited };
}

function pointOf(point: PbRenderPoint): RenderPoint {
  return { x: point.x, y: point.y };
}

function nodeOf(node: PbRenderNode): RenderNode {
  const origin = spanOf(node.origin);
  const geometry = geometryOf(node.geometry);
  const style = styleOf(node.style);
  return {
    id: node.id,
    elementId: node.elementId,
    kind: node.kind,
    name: node.name,
    nameSynthesized: node.nameSynthesized,
    type: node.type,
    detail: node.detail,
    text: node.text,
    arrow: node.arrow,
    standIn: node.standIn,
    inherited: node.inherited,
    parallel: node.parallel,
    shape: node.shape,
    compartment: node.compartment,
    parent: node.parent,
    ports: node.ports.map(portOf),
    ...(origin === undefined ? {} : { origin }),
    ...(geometry === undefined ? {} : { geometry }),
    ...(style === undefined ? {} : { style }),
  };
}

function edgeOf(edge: PbRenderEdge): RenderEdge {
  const origin = spanOf(edge.origin);
  const style = styleOf(edge.style);
  return {
    elementId: edge.elementId,
    from: edge.from,
    to: edge.to,
    fromPort: edge.fromPort,
    toPort: edge.toPort,
    label: edge.label,
    name: edge.name,
    kind: edge.kind,
    route: edge.route.map(pointOf),
    ...(origin === undefined ? {} : { origin }),
    ...(style === undefined ? {} : { style }),
  };
}

function rowOf(row: PbRenderRow): RenderRow {
  const origin = spanOf(row.origin);
  return {
    cells: [...row.cells],
    ...(origin === undefined ? {} : { origin }),
  };
}

function noteOf(note: PbRenderNote): RenderNote {
  const origin = spanOf(note.origin);
  return {
    text: note.text,
    anchor: note.anchor,
    edgeFrom: note.edgeFrom,
    edgeTo: note.edgeTo,
    x: note.x,
    y: note.y,
    width: note.width,
    height: note.height,
    hasSize: note.hasSize,
    ...(origin === undefined ? {} : { origin }),
  };
}

function canvasOf(canvas: PbRenderCanvas | undefined): RenderCanvas | undefined {
  return canvas === undefined
    ? undefined
    : { unit: canvas.unit, width: canvas.width, height: canvas.height, hasSize: canvas.hasSize };
}

/** Reads a rendering saved as the protojson of a RenderViewResponse (as JSON.parse returns it), as a service or a WASM module answers it. */
export function renderedViewFromJson(json: unknown): RenderedView {
  return renderedViewOf(fromJson(RenderViewResponseSchema, json as JsonValue));
}

function frameOf(frame: PbRenderFrame | undefined): RenderFrame | undefined {
  return frame === undefined
    ? undefined
    : {
        name: frame.name,
        type: frame.type,
        exposes: [...frame.exposes],
        filters: [...frame.filters],
        annotations: [...frame.annotations],
      };
}

export function renderedViewOf(response: RenderViewResponse): RenderedView {
  const canvas = canvasOf(response.canvas);
  const frame = frameOf(response.frame);
  return {
    view: response.view,
    kind: response.kind,
    stated: response.stated,
    nodes: response.nodes.map(nodeOf),
    edges: response.edges.map(edgeOf),
    columns: [...response.columns],
    rows: response.rows.map(rowOf),
    notes: response.notes.map(noteOf),
    notices: [...response.notices],
    shown: [...response.shown],
    text: response.text,
    header: response.header.map(({ name, value }) => ({ name, value })),
    ...(canvas === undefined ? {} : { canvas }),
    ...(frame === undefined ? {} : { frame }),
  };
}
