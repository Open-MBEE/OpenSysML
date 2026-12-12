// The custom methods the OpenSysML language server adds for diagrams, and the
// payloads they carry. They mirror internal/frontend/lsp/render.go.

import type { DiagramStyle, Routing } from "./style";

export const RENDER_METHOD = "opensysml/render";
export const VIEWS_METHOD = "opensysml/views";
export const RENDER_CHANGED_METHOD = "opensysml/renderChanged";
export const DOCUMENTS_METHOD = "opensysml/documents";
export const RENDER_DOCUMENT_METHOD = "opensysml/renderDocument";

/** The capability the server advertises when it serves the render methods. */
export const RENDER_CAPABILITY = "openSysmlRender";

/** The capability whose value lists the forms `opensysml/render` writes; a server without it writes the documented five. */
export const RENDER_FORMS_CAPABILITY = "openSysmlRenderForms";

/** The capability the server advertises when it serves document rendering. */
export const RENDER_DOCUMENT_CAPABILITY = "openSysmlRenderDocument";

/** Turns diagram actions into a WorkspaceEdit; mirrors internal/frontend/lsp/modeledit.go. */
export const APPLY_MODEL_EDIT_METHOD = "opensysml/applyModelEdit";

/** The capability the server advertises when it serves model edits. */
export const APPLY_MODEL_EDIT_CAPABILITY = "openSysmlApplyModelEdit";

/** The capability each side advertises when it speaks the cross-document diagram contract: renderings naming other documents' declarations, `declaredHere`, and layouts pinned with `declaredIn`. */
export const CROSS_DOCUMENT_CAPABILITY = "openSysmlCrossDocumentLayout";

/** The capability the extension advertises because it watches the model files itself, so the server registers no watcher of its own. */
export const WATCHES_FILES_CAPABILITY = "openSysmlWatchesFiles";

/** The capability the server advertises when a render request's `palette` colours each node with `fill` and `border`. */
export const RENDER_PALETTE_CAPABILITY = "openSysmlRenderPalette";

/** The capability whose value lists the drawing styles a render request's `style` draws the DOT form in, the first the default. */
export const RENDER_STYLES_CAPABILITY = "openSysmlRenderStyles";

/** The capability whose value lists the optional notation elements a render request's `show` draws, then `all`. */
export const RENDER_ELEMENTS_CAPABILITY = "openSysmlRenderElements";

/** The capability the server advertises when a render request's `depth` bounds how many levels are drawn below each exposed element. */
export const RENDER_DEPTH_CAPABILITY = "openSysmlRenderDepth";

/** The capability the server advertises when a render request's `include` draws elements besides the view's own content, each node drawn that way marked `included`. */
export const RENDER_INCLUDE_CAPABILITY = "openSysmlRenderInclude";

/** Answers what relates to an element and how, grouped by relationship kind; mirrors internal/frontend/lsp/related.go. */
export const RELATED_ELEMENTS_METHOD = "opensysml/relatedElements";

/** The capability the server advertises when it serves the related-elements request; its value lists the relationship kinds in listing order. */
export const RELATED_ELEMENTS_CAPABILITY = "openSysmlRelatedElements";

/** Places a drawing's boxes with the server's Graphviz layered layout; mirrors internal/frontend/lsp/layout.go. */
export const LAYOUT_METHOD = "opensysml/layout";

/** The capability the server advertises when it serves the layout request. */
export const LAYOUT_CAPABILITY = "openSysmlLayout";

/** The drawing to place: a rendering's nodes at the sizes the panel draws them, and its edges. */
export interface LayoutParams {
  /** The flow direction, TB, BT, LR or RL; absent is top to bottom. */
  direction?: string;
  /** A node others name as `parent` is a container, `width` by `height` its header; `beside` is the room it keeps clear to its left and its right; `rank` is the rendering node's. */
  nodes: Array<{ id: string; parent?: string; width: number; height: number; beside?: number; rank?: number }>;
  edges: Array<{ from: string; to: string }>;
  /** The room between neighbouring nodes and ranks, in pixels. */
  gap: number;
  /** The room between ranks where it differs from `gap`; absent is `gap`. */
  rankGap?: number;
  /** The room a container keeps round its members, in pixels. */
  pad: number;
}

/** A placed node: its top-left corner and size in pixels. */
export interface LayoutBox {
  x: number;
  y: number;
  width: number;
  height: number;
}

/** Every node's box by id; where no Graphviz runs, no boxes and `unavailable` saying why. */
export interface LayoutResult {
  boxes?: Record<string, LayoutBox>;
  unavailable?: string;
}

/** The URI scheme the server locates standard-library declarations in. */
export const STDLIB_SCHEME = "sysml-stdlib";

/** Serves the text of a `sysml-stdlib:` document; mirrors internal/frontend/lsp/stdlib.go. */
export const STDLIB_CONTENT_METHOD = "opensysml/stdlibContent";

/** The capability the server advertises when it serves the content request. */
export const STDLIB_CONTENT_CAPABILITY = "openSysmlStdlibContent";

export interface StdlibContentParams {
  uri: string;
}

export interface StdlibContentResult {
  text: string;
}

export interface Position {
  line: number;
  character: number;
}

export interface Range {
  start: Position;
  end: Position;
}

/**
 * Where an element was declared: `range` is the whole declaration, `selectionRange`
 * the declared identifier alone, which is where clicking a node goes. `digest`
 * fingerprints the text the ranges are of; an operation naming a range of another
 * document hands it back, and is answered stale once that text has changed.
 */
export interface RenderOrigin {
  uri: string;
  range: Range;
  selectionRange?: Range;
  digest: string;
}

export interface RenderNode {
  id: string;
  /** The declared element's EffectiveID, the id a written form's `{id}` link anchor carries; absent for one drawn from no element. */
  elementId?: string;
  kind: string;
  name: string;
  type: string;
  detail: string;
  /** Heads a node whose name is not shown — a value specification's literal, an accept's event, an item box's payload, what an unnamed statement does (`count := count + 1`) under its «keyword» — with its escapes decoded. */
  text?: string;
  /** Set on an item box drawn on a connection line: `right` when the item goes toward the line's second end, `left` toward its first. */
  arrow?: string;
  parent?: string;
  /** The owner the node is drawn or listed under has the usage through typing, subclassification or subsetting rather than declares it; the label prefixes `name` with `^`. */
  inherited?: boolean;
  /** The state's substates run in parallel; the label writes «parallel» under the name. */
  parallel?: boolean;
  /** The notation outline derived from the node's metaclass, when the server reports it. */
  shape?: string;
  /** The qualified name a model edit targets the declaration by, in whichever workspace document declares it; absent for a node with none, and for a library's. */
  fqn?: string;
  /** The requested document declares the node, so every edit reaches it; absent, only a layout does. */
  declaredHere?: boolean;
  /** `private` or `protected` when the declaration is so; a path from another namespace cannot chain to such a node. */
  visibility?: Visibility;
  /** True when the request's `include` drew the node rather than the view; a node the view's own content draws is never marked. */
  included?: boolean;
  /** The node's place among the siblings a Rank annotation of the view orders, from 1; absent for a node it does not rank. */
  rank?: number;
  /** The keyword the declaration was written with (`part def`, `port`); with `fqn`. A move asks its new owner to admit it. */
  notation?: string;
  /** The namespaces declaring the node, nearest first, drawn or not; absent with `fqn`, and for a top-level declaration. */
  owners?: RenderOwner[];
  /** The range of the node's declaration, in the document `origin` names, when no qualified name reaches it; a layout edit targets that instead of `fqn`. */
  declaration?: Range;
  /** Where the node was declared; absent for one drawn from no workspace document. */
  origin?: RenderOrigin;
  /** On an inherited node drawn for the owner inheriting it (a case's role, a state or step of a general's body): the name a layout edit targets instead of `fqn`, so that the drag moves that owner's node alone, and where the owner is declared. */
  placedAs?: { target: string; origin?: RenderOrigin };
  /** Where a `DiagramLayout::Layout` puts the node, in pixels, y down; absent when the model does not place it. */
  x?: number;
  y?: number;
  /** The stated size, both or neither. */
  width?: number;
  height?: number;
  /** On a swimlane the `Layout` about its performer does not place: the first of the performer's lanes in the view, drawn or folded away, has that `Layout`. */
  fitted?: boolean;
  /** The model folds the node: the server sends only its boundary ports and pins beneath it, and the panel draws it closed with a `+` mark. */
  collapsed?: boolean;
  /** The node's `Layout` hides its keyword line (`showKeyword = false`): its name heads its box. */
  keywordHidden?: boolean;
  /** The colours the requested palette gives the node, `#RRGGBB`, the same its DOT and PlantUML forms take; each absent where the palette leaves it black and white (a sequence participant's border), both under no palette. */
  fill?: string;
  border?: string;
  /** The node's own Style annotation, which wins over the palette and the drawing style; `fill` and `border` already carry its colours. */
  style?: RenderStyle;
  ports?: RenderPort[];
}

export interface RenderPort {
  id: string;
  /** The declared feature's EffectiveID; absent when no element declares the port. */
  elementId?: string;
  name: string;
  type?: string;
  direction?: string;
  /** The node's owner has the port from its type rather than declares it; the label prefixes `name` with `^`. */
  inherited?: boolean;
}

/** How a Style annotation draws a node or edge: `#RRGGBB` colours, the thickness of its outline or line in points and the face, size in points and weight of its text, each absent when unstated. */
export interface RenderStyle {
  fill?: string;
  line?: string;
  text?: string;
  font?: string;
  fontSize?: number;
  bold?: boolean;
  italic?: boolean;
  lineWidth?: number;
}

/** One waypoint or corner, in the canvas's pixels, y down. */
export interface RenderPoint {
  x: number;
  y: number;
}

/** The drawing surface a view states with a `DiagramLayout::Canvas`. */
export interface RenderCanvas {
  unit?: string;
  width?: number;
  height?: number;
}

/** RenderFrame is the view frame drawn round a diagram: its name compartment and the info compartments at its corners. */
export interface RenderFrame {
  name: string;
  /** The view definition the view is typed by; absent for an untyped view. */
  type?: string;
  /** The view's expose statements, the top-right info compartment. */
  exposes?: string[];
  /** The view's element filters, the bottom-left info compartment. */
  filters?: string[];
  /** The comments and documentation annotating the view, the bottom-right info compartment. */
  annotations?: string[];
}

/** RenderOwner is a namespace declaring a node: its qualified name, whether it is a feature an end path chains through with `.`, and its visibility as a node's. */
export interface RenderOwner {
  fqn: string;
  feature: boolean;
  visibility?: Visibility;
}

/** Visibility of a declaration only its own namespace names; a public one has none. */
export type Visibility = "private" | "protected";

export interface RenderEdge {
  /** The connection's EffectiveID; absent when no element declares the edge. */
  elementId?: string;
  from: string;
  to: string;
  label: string;
  kind: string;
  fromPort?: string;
  toPort?: string;
  /** The edge's own Style annotation. */
  style?: RenderStyle;
  /** The qualified name a model edit targets the declaring connection by, in whichever workspace document declares it; absent for one with none. */
  fqn?: string;
  /** The range of the connection's declaration, in the document `origin` names, when no qualified name reaches it, as on a node. */
  declaration?: Range;
  /** Where the connection was declared; absent for one drawn from no workspace document. */
  origin?: RenderOrigin;
  /** On the edge of an inherited member drawn for the owner inheriting it (a case's role): the name a route edit targets instead of `fqn`, as on a node. */
  placedAs?: { target: string; origin?: RenderOrigin };
  /** The waypoints a `DiagramLayout::Route` steers the edge through, source to target. */
  route?: RenderPoint[];
}

export interface RenderRow {
  cells: string[];
  origin?: RenderOrigin;
}

export interface RenderParams {
  textDocument: { uri: string };
  view?: string;
  form?: string;
  /** The palette the nodes are coloured from, by keyword family; absent draws in black and white. */
  palette?: string;
  /** The drawing style the DOT form is drawn in, one the server lists under `openSysmlRenderStyles`; absent is its default, `pilot`. */
  style?: string;
  /** The optional notation elements drawn besides the ones the view's rendering shows, each one the server lists under `openSysmlRenderElements`, or `all`. */
  show?: string[];
  /** How many levels of nested elements are drawn below each exposed element, overriding the view's own depth, on a server advertising `openSysmlRenderDepth`; absent or 0 draws every level. */
  depth?: number;
  /** Qualified names of elements drawn besides what the view exposes, as if it exposed them, on a server advertising `openSysmlRenderInclude`; nothing is written to the model. */
  include?: string[];
  /** The link template each diagram element is written with. */
  linkTemplate?: string;
}

export interface RenderResult {
  view: string;
  kind: string;
  /** The drawing style the artifact was drawn in; absent from a server predating drawing styles. */
  style?: string;
  stated: string;
  /** The flow direction the view's Arrangement states (`TB`, `BT`, `LR`, `RL`); absent when it states none. */
  direction?: string;
  /** The optional notation elements the artifact draws; absent from a server predating them. */
  shown?: string[];
  form: string;
  artifact: string;
  nodes: RenderNode[];
  edges: RenderEdge[];
  rows?: RenderRow[];
  columns?: string[];
  notices: string[];
  canvas?: RenderCanvas;
  /** The view frame drawn round the diagram; absent from a frameless rendering or a server predating frames. */
  frame?: RenderFrame;
  /** What the server lets a diagram of this kind add and edit; absent when the rendering is not editable. */
  palette?: EditPalette;
  version: number;
}

/** The geometry a `setLayout` writes; `width` and `height` go together. */
export interface LayoutGeometry {
  x: number;
  y: number;
  width?: number;
  height?: number;
  collapsed?: boolean;
}

/** What a `setLayout` writes: a place, or a Layout that only folds and places nothing. */
export type SetLayoutGeometry = LayoutGeometry | { collapsed: true };

/** Sent with every editable rendering: the member and connection kinds a diagram of its kind may add, in the document's language. */
export interface EditPalette {
  members?: string[];
  connections?: string[];
  /** The members that take a type. */
  typed?: string[];
  /** For each member only some bodies declare (`subject`), and each drawn notation that is one, the ids of the nodes that open one. */
  owners?: Record<string, string[]>;
}

/** normalizeRender fills in what an older server omits (a node's `type`, empty lists), so no label spells a missing value. */
export function normalizeRender(result: RenderResult): RenderResult {
  return {
    ...result,
    nodes: (result.nodes ?? []).map((node) => ({
      ...node,
      name: node.name ?? "",
      type: node.type ?? "",
      detail: node.detail ?? "",
    })),
    edges: (result.edges ?? []).map((edge) => ({ ...edge, label: edge.label ?? "" })),
    notices: result.notices ?? [],
  };
}

/** nothingToDraw reports whether a rendering has no node, edge or row: a panel shows why instead of an empty drawing. */
export function nothingToDraw(result: RenderResult): boolean {
  return (result.nodes ?? []).length === 0 && (result.edges ?? []).length === 0 && (result.rows ?? []).length === 0;
}

/** admits: whether a member may go into node — any node, unless the palette confines the kind to some. */
export function admits(palette: EditPalette | undefined, memberKind: string, node: RenderNode): boolean {
  const owners = palette?.owners?.[memberKind];
  return owners ? owners.includes(node.id) : true;
}

const CLASSIFIER_NOTATIONS = new Set([
  "class", "classifier", "subclassifier", "datatype", "struct", "assoc",
  "assoc struct", "behavior", "function", "predicate", "interaction", "metaclass", "type",
]);

/** isFeature: whether a node's declaration is a usage or feature, which a path chains through with `.` and a connection may end at; a definition, classifier, package or namespace is not. */
export function isFeature(node: RenderNode): boolean {
  const notation = node.notation ?? node.kind;
  return (
    !notation.endsWith(" def") &&
    !notation.endsWith("package") &&
    notation !== "namespace" &&
    !CLASSIFIER_NOTATIONS.has(notation)
  );
}

/** REFERENCE_MEMBERS are the member kinds whose name is a reference to an existing feature (`perform t.heat`), not a new identifier. */
export const REFERENCE_MEMBERS: ReadonlySet<string> = new Set(["perform", "exhibit", "assert", "assert not"]);

/** declaredHere: whether the requested document declares a node, which every edit reaches; another document's takes a layout alone. */
export function declaredHere(node: RenderNode): node is RenderNode & { fqn: string } {
  return node.declaredHere === true && node.fqn !== undefined;
}

/** ownDeclarations: nodes as a server predating `declaredHere` means them — every named one is the requested document's own. */
export function ownDeclarations(nodes: RenderNode[]): RenderNode[] {
  return nodes.map((node) => (node.fqn === undefined ? node : { ...node, declaredHere: true }));
}

/** reachable: whether a layout edit can reach a node or edge — by qualified name, or by declaration when none reaches it. */
export function reachable(element: RenderNode | RenderEdge): boolean {
  return element.fqn !== undefined || element.declaration !== undefined;
}

/** SWIMLANE_KIND is the kind of a perform-actions swimlane (§8.2.3.17). */
export const SWIMLANE_KIND = "swimlane";

/** One edit.Operation on the wire; `kind` selects which of the other fields are read. */
export type ModelEditOperation =
  | { kind: "setValue"; target: string; value: string }
  | { kind: "rename"; target: string; newName: string }
  | { kind: "delete"; target: string; cascade?: boolean }
  | { kind: "move"; target: string; owner: string }
  /** Declares a member in `owner`, the document itself by the empty owner. */
  | { kind: "addMember"; owner: string; memberKind: string; name: string; type?: string }
  /** Declares a connection in `owner` between two features spelled from its scope. */
  | { kind: "addConnection"; owner: string; memberKind: string; from: string; to: string; name?: string }
  /** Places `target` in `view`'s body, or inline in its own declaration without a view; no `layout` clears the annotation. `declaredIn` names the document declaring `target`, whose text `digest` fingerprints as its origin reported, so that a namesake declared since is answered stale rather than placed. `within` names the action a dragged swimlane is drawn in, `target` being its performer: of several lanes of one performer in `view`, the server places the one the `Layout` is about and refuses any other. Without a view, `rendering` names the pseudo-view the lane was dragged in, which the server reads the lanes of. */
  | { kind: "setLayout"; target: string; declaredIn?: string; digest?: string; view?: string; within?: string[]; rendering?: string; layout?: SetLayoutGeometry }
  /** Places the node declared at `declaration`, which no qualified name reaches, inline: a view body cannot name it. The range is one of the document `declaredIn` names — whose text `digest` fingerprints, as its origin reported — or of the edited document without it. */
  | { kind: "setLayout"; declaration: Range; declaredIn?: string; digest?: string; within?: string[]; rendering?: string; layout?: SetLayoutGeometry }
  /** Steers the connection `target` through `route`, per view or inline as above; an empty or absent route clears it. */
  | { kind: "setRoute"; target: string; declaredIn?: string; digest?: string; view?: string; route?: RenderPoint[] }
  /** Steers the connection declared at `declaration` inline, as `setLayout` by declaration places a node. */
  | { kind: "setRoute"; declaration: Range; declaredIn?: string; digest?: string; route?: RenderPoint[] }
  /** Sizes the drawing surface of the view `target`; no `canvas` clears it. */
  | { kind: "setCanvas"; target: string; canvas?: RenderCanvas };

export interface ApplyModelEditParams {
  textDocument: { uri: string };
  version: number;
  operations: ModelEditOperation[];
}

/**
 * Why an operation was refused; `operation` is its index, or -1 for the request as a whole.
 * `referring` names the declarations referring to a refused target, qualified by document
 * when that is another; `referrers` tells each from the document declaring it.
 */
export interface ModelEditRefusal {
  operation: number;
  failure: string;
  message: string;
  diagnostics?: { range: Range; message: string; severity?: number; code?: string | number; source?: string }[];
  referring?: string[];
  referrers?: ModelEditReferrer[];
}

export interface ModelEditReferrer {
  name: string;
  uri: string;
}

/**
 * A WorkspaceEdit as the protocol writes it; the language client converts it. Each document
 * change is pinned to the version the server computed it against, null for a document the
 * server read from disk.
 */
export interface WorkspaceEdit {
  changes?: Record<string, TextEdit[]>;
  documentChanges?: { textDocument: { uri: string; version: number | null }; edits: TextEdit[] }[];
}

export interface TextEdit {
  range: Range;
  newText: string;
}

/** Exactly one of `edit`, `refused` or `stale`; `version` is the document version answered at. */
export interface ApplyModelEditResult {
  edit?: WorkspaceEdit;
  refused?: ModelEditRefusal[];
  stale?: boolean;
  version: number;
}

export interface ViewsParams {
  textDocument: { uri: string };
}

export interface ViewInfo {
  name: string;
  kind: string;
  supported: boolean;
  reason?: string;
  /** The declaration and its name; absent from servers that do not locate views. */
  range?: Range;
  selectionRange?: Range;
}

export interface ViewsResult {
  views: ViewInfo[];
  pseudoViews?: string[];
}

/** One document definition of the workspace, by qualified name. */
export interface DocumentInfo {
  name: string;
  uri: string;
}

export interface DocumentsResult {
  documents: DocumentInfo[];
}

export interface RenderDocumentParams {
  name: string;
}

export interface RenderDocumentResult {
  name: string;
  markdown: string;
}

export interface RenderChangedParams {
  textDocument: { uri: string };
  version: number;
}

/** One entry of the panel's view picker. */
export interface PickerEntry {
  /** What is sent as the render request's `view`. */
  value: string;
  label: string;
  /** False for a view whose rendering kind the server does not produce. */
  supported: boolean;
  reason?: string;
}

export interface RelatedElementsParams {
  textDocument: { uri: string };
  /** The qualified name of the element, as a rendering's node carries it in `fqn`. */
  element: string;
}

/** An element a rendering can include, named as `include` takes it. */
export interface RelatedElement {
  fqn: string;
  name: string;
  /** The keyword the notation declares it with. */
  kind: string;
  declaredHere?: boolean;
  origin?: RenderOrigin;
}

/** The elements one kind of relationship relates an element to. */
export interface RelatedGroup {
  kind: string;
  label: string;
  elements: RelatedElement[];
}

/** What relates to an element, one group per relationship kind relating anything, in the server's listing order. */
export interface RelatedElementsResult {
  element: RelatedElement;
  groups: RelatedGroup[];
}

/** A message the extension sends the webview; `drawn` counts the panel's drawings and names this one. */
export type ToWebview =
  | {
    type: "render";
    result: RenderResult;
    selected: string;
    drawn: number;
    style: DiagramStyle;
    routing: Routing;
    hint?: string;
    /** The relationship kinds the workspace hides by default; the panel's own filter, once set, takes precedence. */
    hideRelations?: string[];
    /** `related` says whether the server answers what relates to a node, so its menu offers to show related elements. */
    related?: boolean;
    /** What the panel draws besides the view, kept in the webview's state so a reload restores it. */
    include?: string[];
  }
  | { type: "views"; views: PickerEntry[]; selected: string }
  /** The look to redraw the diagram on screen in, ahead of the rendering coloured for it. */
  | { type: "style"; style: DiagramStyle }
  /** Whose routes to lay the edges on screen along: the model's stated ones, or the panel's router's. */
  | { type: "routing"; routing: Routing }
  | { type: "error"; message: string }
  | { type: "highlight"; id: string | undefined }
  /** A drop the model did not take: the canvas goes back to the model's layout, the status line says why. */
  | { type: "revert"; message?: string }
  /** The answer to the `layout` message numbered `id`: the boxes Graphviz placed, absent when the server has none to give. */
  | { type: "laidOut"; id: number; boxes?: Record<string, LayoutBox> };

/** A diagram action naming nodes by rendering id; the extension asks for the rest. */
export type EditAction =
  | { kind: "rename"; id: string }
  | { kind: "delete"; id: string }
  | { kind: "move"; id: string }
  /** Adds a member to the node `owner`, or where the extension finds for a click on no node; without a kind the extension offers a search of them. */
  | { kind: "addMember"; memberKind?: string; owner?: string }
  /** Joins the node `from` to one the extension asks for. */
  | { kind: "addConnection"; from: string };

/** Where a gesture left a node. */
export interface NodePlacement {
  id: string;
  layout: LayoutGeometry;
}

/** Where a gesture left an edge, by its index in the rendering's edges: its waypoints, or none for a straight edge. */
export interface EdgePlacement {
  index: number;
  route?: RenderPoint[];
}

/** A message the webview sends the extension; `drawn` is the drawing a message's ids name. */
export type FromWebview =
  /** `include` is what the webview's saved state says the panel drew besides the view, restored after a reload. */
  | { type: "ready"; include?: string[] }
  | { type: "reveal"; id: string; drawn: number }
  /** A located table row opens its element; `row` indexes the drawing's rows. */
  | { type: "revealRow"; row: number; drawn: number }
  | { type: "pick"; view: string }
  /** The user chose a look in the panel's toolbar; the extension keeps it as the setting. */
  | { type: "style"; style: DiagramStyle }
  | { type: "edit"; action: EditAction; drawn: number }
  /** The user asked for a node's related elements; the extension lists them and includes the ones chosen. */
  | { type: "related"; id: string; drawn: number }
  /** The user asked to leave an included node out of the drawing again. */
  | { type: "hide"; id: string; drawn: number }
  /** One completed gesture: everything it moved, applied as one edit. */
  | { type: "place"; nodes: NodePlacement[]; edges: EdgePlacement[]; drawn: number }
  /** A node dropped on another: moved into it as a declaration, and placed where it was released. */
  | { type: "reparent"; id: string; owner: string; nodes: NodePlacement[]; edges: EdgePlacement[]; drawn: number }
  /** A drawing for the server's Graphviz layout to place; answered by the `laidOut` message of the same `id`. */
  | { type: "layout"; id: number; graph: LayoutParams }
  | { type: "failed"; message: string };

export const IMPORT_DIAGRAM_METHOD = "opensysml/importDiagram";

export interface ImportDiagramParams {
  textDocument: { uri: string };
  path?: string;
  content?: string;
  view?: string;
  inline?: boolean;
  dryRun?: boolean;
  /** Let the file author the model: drawn shapes and lines are declared, deleted cells' elements deleted. */
  structure?: boolean;
  /** The text a document holding nothing is imported into as if it held it; the edit writes it too. */
  seed?: string;
}

export interface ImportDiagramEdit {
  kind: string;
  target?: string;
  label?: string;
  cell: string;
}

export interface ImportDiagramResult {
  view: string;
  dryRun: boolean;
  edits: ImportDiagramEdit[];
  unmatched?: string[];
  unknown?: string[];
  deleted?: string[];
  notices?: string[];
  refused?: { operation: number; failure: string; message: string }[];
  version: number;
  edit?: unknown;
}
