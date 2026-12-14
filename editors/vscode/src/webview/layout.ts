// Lays a rendering out on the canvas: where the model states a node's place it goes
// exactly there, and where it does not the node takes a slot in a grid under its
// owner; a sequence is lifelines in a row with its messages down them. Pure
// geometry, in the canvas's pixels with y down; the SVG is drawn from it.
import {
  reachable,
  type EdgePlacement,
  type LayoutGeometry,
  type NodePlacement,
  type RenderEdge,
  type RenderNode,
  type RenderPort,
  type RenderPoint,
  type Range,
  type RenderResult, type RenderFrame, STDLIB_SCHEME, SWIMLANE_KIND } from "../protocol";
import type { AutoLayout } from "./autolayout";
import {
  GAP,
  portBox,
  portCenter,
  portFace,
  PORT_SIZE,
  snap,
  type Box,
  type PortPosition,
  type Side,
} from "./geometry";
import {
  avoidRoutes,
  CLEARANCE,
  compactRoute,
  MIN_JOG,
  NUDGING,
  type AvoidPort,
  type AvoidShape,
} from "./avoid";

export {
  GAP,
  portBox,
  portCenter,
  portFace,
  PORT_SIZE,
  snap,
} from "./geometry";
export type { Box, PortPosition, Side } from "./geometry";
import { DEFAULT_ROUTING, type Routing } from "../style";

/** How a node is drawn: the label box of an element, or the symbol of a control node. */
export type Shape =
  | "box" | "point" | "circle" | "ring" | "cross" | "diamond" | "bar" | "history"
  | "stadium" | "actor";

/** STATEMENT_KINDS are the action node kinds whose «keyword» compartment heads the node even unnamed (§8.2.3.17). */
export const STATEMENT_KINDS: ReadonlySet<string> = new Set(["send action", "accept action", "assign", "loop", "if"]);

/** STATEMENT_ROW_KIND is a compartment row that is a statement as written, drawn as its text alone. */
export const STATEMENT_ROW_KIND = "statement";

export { SWIMLANE_KIND };

/** PERFORMER_ROW_KIND is a row of a `performed by` compartment: it lists a performer, which no Layout of the row's own places. */
export const PERFORMER_ROW_KIND = "performer";

/** SECTION_KINDS are the body compartments of a compound node drawn as a container: a loop body, a branch, a swimlane. */
export const SECTION_KINDS: ReadonlySet<string> = new Set(["loop body", "then body", "else body", SWIMLANE_KIND]);

/** nodeMark is the small figure in the top-left corner of a node's box: the send-signal pentagon, the accept flag; "" for none. */
export function nodeMark(kind: string): "send" | "accept" | "" {
  switch (kind) {
    case "send action":
      return "send";
    case "accept action":
      return "accept";
    default:
      return "";
  }
}

/** pinArrow is the direction glyph inside a parameter pin (§8.2.3.17 pdh, pdv): into the node for an input, out for an output, both for inout. */
export function pinArrow(direction: string | undefined, side: Side): string {
  const across = side === "north" || side === "south";
  switch (direction) {
    case "inout":
      return across ? "↕" : "↔";
    case "in":
      return { west: "→", east: "←", north: "↓", south: "↑" }[side];
    case "out":
      return { west: "←", east: "→", north: "↑", south: "↓" }[side];
    default:
      return "";
  }
}

export interface PlacedNode {
  node: RenderNode;
  box: Box;
  /** The label's lines: «kind», head, then the detail; empty for a symbol. */
  lines: string[];
  shape: Shape;
  /** The model, or a gesture in progress, states where the node goes. */
  pinned: boolean;
  /** The model folds the node: the rendering keeps only its boundary ports and pins beneath it. */
  collapsed: boolean;
  ports: PlacedPort[];
  /** The owner's stated size has no room for the node, so it is not drawn, nor any edge at it. */
  clipped: boolean;
  /** The node is a port drawn as a pin on its owner's border; its box is the pin's square. */
  snapped?: PlacedPort;
  children: PlacedNode[];
  parent?: PlacedNode;
  /** In a sequence, the y the node's lifeline runs down to from its box. */
  lifeline?: number;
}

export interface PlacedEdge {
  edge: RenderEdge;
  /** The edge's index in the rendering's edges, which a route edit names it by. */
  index: number;
  /** The polyline drawn: the anchor on the source, the route's waypoints, the anchor on the target. */
  points: RenderPoint[];
  /** The waypoints the edge is steered through, `points` without its two anchors. */
  route: RenderPoint[];
  /** Where the label sits, on the polyline's midpoint. */
  label: RenderPoint;
  /** An end is clipped by a stated size, or the kind is one the panel hides, so the edge is not drawn. */
  hidden: boolean;
  /** The route was found around the other boxes at layout time; the model states none, so a move does not write it. */
  rerouted: boolean;
}

export interface PlacedPort extends PortPosition {
  port: RenderPort;
}

export interface PortLabelPlacement {
  x: number;
  y: number;
  anchor: "start" | "end";
  bounds: Box;
}

export interface CanvasLayout {
  roots: PlacedNode[];
  nodes: Map<string, PlacedNode>;
  edges: PlacedEdge[];
  /** The canvas's top-left corner: the origin, or above and left of geometry the model puts there. */
  origin: RenderPoint;
  /** The canvas's size from its origin. */
  width: number;
  height: number;
  /** The rendering's kind reads DiagramLayout back, so gestures on it can be kept. */
  placeable: boolean;
  /** Whose routes the edges follow: the model's stated ones, or the router's for every edge ELK did not route. */
  routing: Routing;
  /** What the layout left undrawn, worded as the renderer's notices. */
  notices: string[];
  /** The view frame drawn round the diagram, when the rendering has one. */
  frame?: RenderFrame;
}

/** The rendering kinds whose renderers position nodes and route edges from DiagramLayout. */
export const PLACEABLE_KINDS = new Set([
  "tree",
  "interconnection",
  "state",
  "action",
  "case",
]);

/** Geometry a gesture in progress shows in place of the model's, before the model says so. */
export interface Overrides {
  nodes?: Map<string, LayoutGeometry>;
  /** By edge index; an entry of no points shows the edge straight. */
  routes?: Map<number, RenderPoint[] | undefined>;
  /** Rerouted edges stay inside this box. */
  bounds?: Box;
  /** The layout a gesture started from: its rerouted edges whose ends have not moved are kept, the rest drawn straight, so a drag does not re-route; its canvas is covered, so the viewport is not clamped under the drag. */
  held?: CanvasLayout;
  /** `router` sends every edge ELK did not route through the router, a stated `Route` notwithstanding; `model` (the default) draws a stated route verbatim. */
  routing?: Routing;
  /** Lay out from the auto layout alone, the model's Layout and Route placements ignored; a node the auto layout did not place keeps a grid slot. */
  unplaced?: boolean;
  /** Edge kinds the panel hides: their edges are laid out but not drawn, routed around or counted in the extents. */
  hiddenKinds?: ReadonlySet<string>;
}

/** What one completed gesture puts in the model. */
export interface Placements {
  nodes: NodePlacement[];
  edges: EdgePlacement[];
}

export const FONT_SIZE = 13;
const LINE_HEIGHT = 18;
/** The width of an average glyph at FONT_SIZE in the workbench's proportional font, generously. */
const GLYPH_WIDTH = 7.5;
const BOLD_GLYPH_WIDTH = 8;
const LABEL_PAD_X = 12;
const LABEL_PAD_Y = 8;
const MIN_WIDTH = 96;
const MIN_HEIGHT = 40;
export const CONTAINER_PAD = 16;
/** LANE is the room between boxes an edge is routed between inside their owner: both boxes' routing clearance and half a GAP for the route. */
export const LANE = 2 * CLEARANCE + GAP / 2;
/** The canvas's margin around everything drawn. */
export const MARGIN = 24;
/** How far an arrowhead reaches to either side of its edge's end, at the line's stroke width. */
const MARKER_REACH = 10;
/** How far above the edge's midpoint its label's baseline sits. */
export const EDGE_LABEL_RISE = 6;
const POINT_SIZE = 12;
const SYMBOL_SIZE = 28;
const BAR_WIDTH = 48;
const BAR_HEIGHT = 6;
/** The stick figure an actor node reserves beside its label. */
export const ACTOR_GLYPH = { width: 18, height: 26 };
/** How far a self-loop swings out from its node. */
const LOOP_REACH = 36;
/** Between the messages of a sequence, and below its last one. */
const MESSAGE_GAP = 40;
/** The diameter of a proxy's filled circle on its lifeline (§8.2.3.9 sq-proxy). */
const PROXY_SIZE = 10;
/** How far a message to its own lifeline reaches out. */
const SELF_MESSAGE_REACH = 28;

/**
 * layoutCanvas places every node and routes every edge of the rendering. `auto`
 * is what ELK laid out for the same rendering: it places a node the model does
 * not, without pinning it, and routes an edge whose ends are not placed.
 */
// byCodeUnit orders strings by code unit, the same in every locale.
export function byCodeUnit(a: string, b: string): number {
  if (a < b) {
    return -1;
  }
  return a > b ? 1 : 0;
}

export function layoutCanvas(
  result: RenderResult,
  overrides: Overrides = {},
  auto?: AutoLayout,
): CanvasLayout {
  const routing = overrides.routing ?? DEFAULT_ROUTING;
  const placed = new Map<string, PlacedNode>();
  const roots: PlacedNode[] = [];
  const names = simpleNames(result.nodes ?? []);
  const memberships = featureMemberships(result);
  for (const node of result.nodes ?? []) {
    const entry: PlacedNode = {
      node,
      box: { x: 0, y: 0, width: 0, height: 0 },
      lines: labelLines(node, result.shown, names, memberships.get(node.id)),
      shape: shapeOfNode(node),
      pinned: false,
      collapsed: false,
      clipped: false,
      children: [],
      ports: [],
    };
    placed.set(node.id, entry);
  }
  for (const entry of placed.values()) {
    const parent = entry.node.parent
      ? placed.get(entry.node.parent)
      : undefined;
    if (parent && parent !== entry) {
      entry.parent = parent;
      parent.children.push(entry);
    } else {
      roots.push(entry);
    }
  }
  if (result.kind === "sequence") {
    const layout = layoutSequence(result, roots, placed, overrides.hiddenKinds);
    return coveringDrawn({ ...layout, routing });
  }
  const owners = memberEdgeOwners(result.edges ?? [], placed, overrides.hiddenKinds);
  const geometry = (entry: PlacedNode): NodeGeometry => {
    const headroom = owners.has(entry.node.id);
    const override = overrides.nodes?.get(entry.node.id);
    if (override) {
      return { stated: override, pinned: true, headroom };
    }
    const { x, y, width, height, collapsed } = entry.node;
    if (x !== undefined && y !== undefined && overrides.unplaced !== true) {
      return { stated: { x, y, width, height, collapsed }, pinned: true, headroom };
    }
    // The auto layout's geometry is stated but not pinned: it is a guess, so
    // the node keeps a grid slot for a layout that runs without it.
    const laid = auto?.nodes.get(entry.node.id);
    return laid !== undefined
      ? { stated: { ...laid, collapsed }, pinned: false, headroom }
      : { pinned: false, headroom };
  };
  placeGrid(roots, { x: MARGIN, y: MARGIN }, geometry);
  placePorts(result.edges ?? [], placed, auto);
  // A member placed outside its owner's box keeps its membership edge, so its label repeats nothing of it.
  for (const edge of result.edges ?? []) {
    if (memberships.has(edge.to) && ownMembership(edge, placed) && !nested(placed, edge)) {
      const member = placed.get(edge.to)!;
      member.lines = labelLines(member.node, result.shown, names);
    }
  }
  const edges = (result.edges ?? []).map((edge, index) =>
    routeEdge(edge, index, placed, overrides.routes, auto, routing, overrides.hiddenKinds, overrides.unplaced === true),
  );
  rerouteAroundBoxes(edges, placed, roots, overrides, auto, routing);
  return coveringHeld(
    coveringDrawn(
      {
        roots,
        nodes: placed,
        edges,
        origin: { x: 0, y: 0 },
        width: Math.max(2 * MARGIN, result.canvas?.width ?? 0),
        height: Math.max(2 * MARGIN, result.canvas?.height ?? 0),
        placeable: PLACEABLE_KINDS.has(result.kind),
        routing,
        notices: clippingNotice(placed),
        frame: result.frame,
      },
      overrides.held !== undefined,
    ),
    overrides.held,
  );
}

/** FRAME_PAD is the padding inside a view frame's name tab and info compartments. */
export const FRAME_PAD = 4;
/** FRAME_LINE is the height of one line of a view frame's text. */
export const FRAME_LINE = FONT_SIZE + 2;

/** The sizes of a view frame's name tab and of its three info compartments, zero for an absent one. */
export interface FrameBoxes {
  /** The name as the tab shows it, `name : type`. */
  name: string;
  tab: { width: number; height: number };
  exposes: { width: number; height: number };
  filters: { width: number; height: number };
  annotations: { width: number; height: number };
}

/** frameBoxes measures a view frame's name tab and info compartments as drawFrame draws them. */
export function frameBoxes(frame: RenderFrame): FrameBoxes {
  const name = frame.type ? `${frame.name} : ${frame.type}` : frame.name;
  const compartment = (lines: string[] | undefined): { width: number; height: number } =>
    lines === undefined || lines.length === 0
      ? { width: 0, height: 0 }
      : {
          width: Math.max(...lines.map((line) => [...line].length)) * (FONT_SIZE - 3) * 0.6 + 2 * FRAME_PAD,
          height: lines.length * FRAME_LINE + 2 * FRAME_PAD,
        };
  return {
    name,
    // The tab holds the keyword `«view» ` before the name, seven glyphs.
    tab: { width: ([...name].length + 7) * FONT_SIZE * 0.6 + 2 * FRAME_PAD, height: FRAME_LINE + 2 * FRAME_PAD },
    exposes: compartment(frame.exposes),
    filters: compartment(frame.filters),
    annotations: compartment(frame.annotations),
  };
}

// coveringDrawn is a layout's canvas grown to cover everything drawn, with the margin around it:
// every node with its ports and labels, every edge with its arrowheads and label, wherever they lie.
// A view frame's tab and info compartments take a band above and below what is drawn, side by side.
// A gesture's preview takes no band above: the canvas must not move under the pointer for a drag inside it.
function coveringDrawn(layout: CanvasLayout, preview = false): CanvasLayout {
  let left = Infinity;
  let top = Infinity;
  let right = -Infinity;
  let bottom = -Infinity;
  const reach = (box: Box): void => {
    left = Math.min(left, box.x);
    top = Math.min(top, box.y);
    right = Math.max(right, box.x + box.width);
    bottom = Math.max(bottom, box.y + box.height);
  };
  for (const entry of layout.nodes.values()) {
    if (!entry.clipped) {
      reach(nodeExtent(entry));
    }
  }
  for (const edge of layout.edges) {
    if (!edge.hidden) {
      reach(edgeExtent(edge));
    }
  }
  const boxes = layout.frame ? frameBoxes(layout.frame) : undefined;
  const above = boxes ? Math.max(MARGIN, boxes.tab.height, boxes.exposes.height) : MARGIN;
  const below = boxes ? Math.max(MARGIN, boxes.filters.height, boxes.annotations.height) : MARGIN;
  const across = boxes
    ? Math.max(boxes.tab.width + boxes.exposes.width, boxes.filters.width + boxes.annotations.width)
    : 0;
  const origin = {
    x: left < layout.origin.x ? left - MARGIN : layout.origin.x,
    y:
      top < layout.origin.y || (boxes !== undefined && !preview && top - above < layout.origin.y)
        ? top - above
        : layout.origin.y,
  };
  return {
    ...layout,
    origin,
    width: Math.max(right + MARGIN, layout.origin.x + layout.width, origin.x + across) - origin.x,
    height: Math.max(bottom + below, layout.origin.y + layout.height) - origin.y,
  };
}

// coveringHeld is a layout's canvas grown to cover the held layout's, so a preview that draws
// less than the layout it started from does not shrink the canvas under the viewport's offsets.
function coveringHeld(layout: CanvasLayout, held: CanvasLayout | undefined): CanvasLayout {
  if (!held) {
    return layout;
  }
  const origin = { x: Math.min(layout.origin.x, held.origin.x), y: Math.min(layout.origin.y, held.origin.y) };
  return {
    ...layout,
    origin,
    width: Math.max(layout.origin.x + layout.width, held.origin.x + held.width) - origin.x,
    height: Math.max(layout.origin.y + layout.height, held.origin.y + held.height) - origin.y,
  };
}

// layoutSequence lays lifelines out in a row, in the order rendered, and its
// messages down them in the order the model states; nothing here reads the model's
// geometry, since a sequence rendering carries none. A lifeline's ports sit on its
// bottom border and its proxies (the events its messages end at) are points on the
// lifeline, labelled beside it: an event has one point, placed by the first drawn
// edge reaching it, and every later edge at that event runs to that point.
function layoutSequence(
  result: RenderResult,
  roots: PlacedNode[],
  placed: Map<string, PlacedNode>,
  hiddenKinds?: ReadonlySet<string>,
): CanvasLayout {
  const edges = result.edges ?? [];
  // A hidden message takes no row of its own; the rows close up over it.
  const hidden = edges.map((edge) => hiddenKinds?.has(edge.kind) === true);
  const headY = MARGIN + headHeight(roots);
  let x = MARGIN;
  for (const root of roots) {
    const size = labelSize(root.lines);
    root.box = { x, y: MARGIN, width: size.width, height: size.height };
    const ports = root.node.ports ?? [];
    root.ports = ports.map((port, i) => ({ port, side: "south", offset: (i + 1) / (ports.length + 1) }));
    x += size.width + GAP;
  }
  // endX is the x an edge end is drawn at: its port's, else its lifeline's centre.
  const endX = (id: string, portId: string | undefined): number => {
    const entry = placed.get(id);
    if (!entry) {
      return MARGIN;
    }
    const lifeline = entry.parent ?? entry;
    const port = portId === undefined ? undefined : lifeline.ports.find((p) => p.port.id === portId);
    return port ? portCenter(lifeline.box, port).x : lifeline.box.x + lifeline.box.width / 2;
  };
  // placedProxy is the point of an event an earlier edge already placed.
  const placedProxy = (id: string): PlacedNode | undefined => {
    const entry = placed.get(id);
    return entry?.parent !== undefined && entry.box.width > 0 ? entry : undefined;
  };
  const centre = (entry: PlacedNode): { x: number; y: number } => ({ x: entry.box.x + entry.box.width / 2, y: entry.box.y + entry.box.height / 2 });
  // occupied reports whether an end's lifeline already has an event's point at y: no two events share a point.
  const occupied = (id: string, y: number): boolean => {
    const entry = placed.get(id);
    const lifeline = entry?.parent ?? entry;
    return lifeline?.children.some((proxy) => proxy.box.width > 0 && centre(proxy).y === y) ?? false;
  };
  const isProxy = (id: string): boolean => placed.get(id)?.parent !== undefined;
  const placeProxy = (id: string, cx: number, cy: number): void => {
    const entry = placed.get(id);
    if (entry?.parent !== undefined && entry.box.width === 0) {
      entry.box = { x: cx - PROXY_SIZE / 2, y: cy - PROXY_SIZE / 2, width: PROXY_SIZE, height: PROXY_SIZE };
      entry.shape = "circle";
      entry.lines = [entry.node.name];
    }
  };
  let rows = 0;
  const routed: PlacedEdge[] = [];
  // openRowAt moves every point and route at or below y down a row, so a new point can take y.
  const openRowAt = (y: number): void => {
    for (const root of roots) {
      for (const proxy of root.children) {
        if (proxy.box.width > 0 && centre(proxy).y >= y) {
          proxy.box = { ...proxy.box, y: proxy.box.y + MESSAGE_GAP };
        }
      }
    }
    for (const route of routed) {
      route.points = route.points.map((point) => (point.y >= y ? { x: point.x, y: point.y + MESSAGE_GAP } : point));
      route.label = midpoint(route.points);
    }
    rows++;
  };
  for (const [index, edge] of edges.entries()) {
    const fromProxy = placedProxy(edge.from);
    const toProxy = placedProxy(edge.to);
    const latest = headY + MESSAGE_GAP * rows;
    // Placed points are joined, a sender sits at or above its placed receiver, a message
    // from a point on the latest row stays on it; else an edge opens a row, a hidden one none.
    let y: number;
    if (hidden[index]) {
      y = latest;
    } else if (fromProxy && toProxy) {
      y = Math.max(centre(fromProxy).y, centre(toProxy).y);
    } else if (toProxy) {
      y = centre(toProxy).y;
      if (isProxy(edge.from) && occupied(edge.from, y)) {
        openRowAt(y);
      }
    } else if (
      fromProxy &&
      edge.kind !== "succession" &&
      centre(fromProxy).y >= latest &&
      (!isProxy(edge.to) || !occupied(edge.to, centre(fromProxy).y))
    ) {
      y = centre(fromProxy).y;
    } else {
      y = headY + MESSAGE_GAP * ++rows;
    }
    const from = fromProxy ? centre(fromProxy) : { x: endX(edge.from, edge.fromPort), y };
    const to = toProxy ? centre(toProxy) : { x: endX(edge.to, edge.toPort), y };
    const points =
      from.x === to.x && from.y === to.y
        ? [
            from,
            { x: from.x + SELF_MESSAGE_REACH, y: from.y },
            { x: from.x + SELF_MESSAGE_REACH, y: from.y + MESSAGE_GAP / 2 },
            { x: from.x, y: from.y + MESSAGE_GAP / 2 },
          ]
        : [from, to];
    // The next row opens under whatever this edge reached.
    const low = Math.max(...points.map((point) => point.y));
    while (!hidden[index] && headY + MESSAGE_GAP * (rows + 1) <= low) {
      rows++;
    }
    // A hidden edge places no proxy: the point goes where a drawn edge first reaches it.
    if (!hidden[index]) {
      const [first] = points;
      const last = points.at(-1) ?? first;
      placeProxy(edge.from, first.x, first.y);
      placeProxy(edge.to, last.x, last.y);
    }
    routed.push({
      edge,
      index,
      points,
      route: [],
      label: midpoint(points),
      hidden: hidden[index],
      rerouted: false,
    });
  }
  const bottom = headY + MESSAGE_GAP * (rows + 1);
  for (const root of roots) {
    root.lifeline = bottom;
    // A proxy no drawn edge reaches sits at the foot of its lifeline.
    for (const proxy of root.children) {
      placeProxy(proxy.node.id, root.box.x + root.box.width / 2, bottom - PROXY_SIZE);
    }
  }
  return {
    roots,
    nodes: placed,
    edges: routed,
    origin: { x: 0, y: 0 },
    width: Math.max(x - GAP, MARGIN) + MARGIN,
    height: bottom + MARGIN,
    placeable: false,
    routing: DEFAULT_ROUTING,
    notices: [],
  };
}

// headHeight is the tallest lifeline box, so every lifeline starts under the same line.
function headHeight(roots: PlacedNode[]): number {
  return roots.reduce(
    (max, root) => Math.max(max, labelSize(root.lines).height),
    0,
  );
}

/** Where a node goes and whether the model or a gesture, rather than a guess, states it. */
interface NodeGeometry {
  stated?: LayoutGeometry;
  pinned: boolean;
  /** Edges run from the node's header line to its members, so an unsized node spreads them a LANE apart and below the header. */
  headroom?: boolean;
}

type Geometry = (entry: PlacedNode) => NodeGeometry;

// placeGrid puts entries in a near-square grid from origin, in order, each column
// as wide and each row as tall as its widest and tallest entry. An unsized box's
// extent depends on where it stands (a child the model put beyond it is so much
// further out), so columns are settled left to right and rows top to bottom, each
// entry's extent taken once its slot is known. A pinned entry keeps its slot
// empty, so its siblings do not shift when it moves.
function placeGrid(
  entries: PlacedNode[],
  origin: RenderPoint,
  geometry: Geometry,
): void {
  const columns = Math.max(1, Math.ceil(Math.sqrt(entries.length)));
  spread(lanes(entries, columns, true), origin.x, (entry, x) =>
    placeAcross(entry, x, geometry),
  );
  spread(lanes(entries, columns, false), origin.y, (entry, y) =>
    placeDown(entry, y, geometry),
  );
}

// lanes groups a grid's entries by column, or by row.
function lanes(
  entries: PlacedNode[],
  columns: number,
  byColumn: boolean,
): PlacedNode[][] {
  const out: PlacedNode[][] = [];
  entries.forEach((entry, i) => {
    const lane = byColumn ? i % columns : Math.floor(i / columns);
    out[lane] ??= [];
    out[lane].push(entry);
  });
  return out;
}

// spread lays lanes out one after another from start, GAP apart, each as far
// as its longest entry reaches once placed at the lane's offset.
function spread(
  lanes: PlacedNode[][],
  start: number,
  placeAt: (entry: PlacedNode, at: number) => number,
  gap = GAP,
): void {
  let at = start;
  for (const lane of lanes) {
    let extent = 0;
    for (const entry of lane) {
      extent = Math.max(extent, placeAt(entry, at));
    }
    at += extent + gap;
  }
}

// placeAcross settles a node's x and width: the model's x, else the slot's; the
// model's width, else its label's, widened to hold every child shown. The columns
// of its children are settled first, from inside its padding.
function placeAcross(
  entry: PlacedNode,
  slot: number,
  geometry: Geometry,
): number {
  const { stated, pinned, headroom } = geometry(entry);
  entry.pinned = pinned;
  entry.collapsed = (stated?.collapsed ?? entry.node.collapsed) === true;
  entry.box.x = stated?.x ?? slot;
  const shown = interior(entry, geometry);
  const columns = Math.max(1, Math.ceil(Math.sqrt(shown.length)));
  spread(
    lanes(shown, columns, true),
    entry.box.x + CONTAINER_PAD,
    (child, x) => placeAcross(child, x, geometry),
    laned(stated, headroom) ? LANE : GAP,
  );
  if (stated?.width !== undefined && stated.height !== undefined) {
    entry.box.width = stated.width;
    return entry.box.width;
  }
  let width = (headerSize(entry.shape, entry.lines)).width;
  for (const child of shown) {
    width = Math.max(
      width,
      child.box.x + child.box.width + CONTAINER_PAD - entry.box.x,
    );
  }
  entry.box.width = width;
  return width;
}

// placeDown settles a node's y and height as placeAcross does its x and width;
// the rows of its children start below its label.
function placeDown(
  entry: PlacedNode,
  slot: number,
  geometry: Geometry,
): number {
  const { stated, headroom } = geometry(entry);
  entry.box.y = stated?.y ?? slot;
  const shown = interior(entry, geometry);
  const columns = Math.max(1, Math.ceil(Math.sqrt(shown.length)));
  const header = headerSize(entry.shape, entry.lines);
  spread(
    lanes(shown, columns, false),
    entry.box.y + header.height + (laned(stated, headroom) && shown.length > 0 ? LANE : 0),
    (child, y) => placeDown(child, y, geometry),
    laned(stated, headroom) ? LANE : GAP,
  );
  if (stated?.width !== undefined && stated.height !== undefined) {
    entry.box.height = stated.height;
    clip(entry, shown);
    return entry.box.height;
  }
  let height = header.height;
  for (const child of shown) {
    height = Math.max(
      height,
      child.box.y + child.box.height + CONTAINER_PAD - entry.box.y,
    );
  }
  entry.box.height = height;
  return height;
}

// laned reports a node that spreads its members a LANE apart for the edges from its
// header: one with such edges whose box is not sized by the model or a gesture, since a
// sized box keeps its members where they fit; the router finds its own way inside it, or around.
function laned(stated: LayoutGeometry | undefined, headroom: boolean | undefined): boolean {
  return headroom === true && (stated?.width === undefined || stated?.height === undefined);
}

// interior is the children laid out inside a node's box: all of them less the
// ports pinned on its border, which placePorts puts there once the box is known.
function interior(entry: PlacedNode, geometry: Geometry): PlacedNode[] {
  const inside: PlacedNode[] = [];
  for (const child of entry.children) {
    if (pinsOn(child, geometry)) {
      child.snapped ??= { port: pinOf(child.node), side: "south", offset: 0 };
    } else {
      inside.push(child);
    }
  }
  return inside;
}

// pinsOn reports a child drawn as a pin on its owner's border: a port with nothing
// drawn under it and no pin of its own, that neither the model nor a gesture places.
function pinsOn(child: PlacedNode, geometry: Geometry): boolean {
  return (
    portKind(child.node.kind) &&
    child.children.length === 0 &&
    (child.node.ports ?? []).length === 0 &&
    !geometry(child).pinned
  );
}

/** portKind reports a port usage's kind: `port`, `ref port`, but no `port def`. */
export function portKind(kind: string): boolean {
  const words = new Set(kind.split(" "));
  return words.has("port") && !words.has("def");
}

// pinOf is a port node as the pin it is drawn as.
function pinOf(node: RenderNode): RenderPort {
  return { id: node.id, name: node.name, type: node.type || undefined, inherited: node.inherited };
}

// clip leaves undrawn the children a node's stated size has no room for, as the
// renderer leaves compartment rows unwritten; a child the model places stays where it says.
function clip(entry: PlacedNode, shown: PlacedNode[]): void {
  for (const child of shown) {
    if (!child.pinned && !within(child.box, entry.box)) {
      markClipped(child);
    }
  }
}

// markClipped leaves a node undrawn with the members under it that have no place of their
// own; a member the model places is drawn where it says, its owner's box or not.
function markClipped(entry: PlacedNode): void {
  entry.clipped = true;
  for (const child of entry.children) {
    if (!child.pinned) {
      markClipped(child);
    }
  }
}

function within(inner: Box, outer: Box): boolean {
  return (
    inner.x >= outer.x &&
    inner.y >= outer.y &&
    inner.x + inner.width <= outer.x + outer.width &&
    inner.y + inner.height <= outer.y + outer.height
  );
}

function intersection(a: Box, b: Box | undefined): Box {
  if (!b) {
    return a;
  }
  const x = Math.max(a.x, b.x);
  const y = Math.max(a.y, b.y);
  return {
    x,
    y,
    width: Math.max(0, Math.min(a.x + a.width, b.x + b.width) - x),
    height: Math.max(0, Math.min(a.y + a.height, b.y + b.height) - y),
  };
}

// descends reports a node drawn under another, at any depth.
function descends(entry: PlacedNode, of: PlacedNode): boolean {
  for (let parent = entry.parent; parent; parent = parent.parent) {
    if (parent === of) {
      return true;
    }
  }
  return false;
}

// MEMBERSHIP_KINDS are the edge kinds a membership is drawn as (`membershipEdge` in internal/ir/view).
const MEMBERSHIP_KINDS: ReadonlySet<string> = new Set([
  "composition",
  "reference",
  "containment",
  "require",
  "assume",
  "assert",
  "frame",
  "event",
  "portion",
]);

// ownMembership reports the own membership of a node nested directly under the edge's source —
// declared where the node was — not a relationship stated about it (`nestedMembership` in internal/ir/view).
function ownMembership(edge: RenderEdge, placed: ReadonlyMap<string, PlacedNode>): boolean {
  const owner = placed.get(edge.from);
  const member = placed.get(edge.to);
  return owner !== undefined && member?.parent === owner && declares(edge, member.node);
}

// declares reports a membership edge declared where its member was, or at no place of its own.
function declares(edge: RenderEdge, member: RenderNode): boolean {
  if (!MEMBERSHIP_KINDS.has(edge.kind)) {
    return false;
  }
  if (edge.origin === undefined) {
    return true;
  }
  const declared = member.origin;
  if (declared === undefined) {
    return false;
  }
  return edge.origin.uri === declared.uri && sameRange(edge.origin.range, declared.range);
}

/** FeatureMembership is what the diamond of a nested usage's membership edge says of the usage. */
export interface FeatureMembership {
  /** The model's own usage is referential: the edge's diamond is hollow. A library's says nothing. */
  reference: boolean;
  /** The usage's multiplicity as written, `[4]`; "" for none, or none shown. */
  multiplicity: string;
}

/**
 * COMPOSABLE_KINDS are the kind keywords whose usage is composite unless it is declared `ref`, so
 * that only a `ref` tells the two apart. Every other kind settles its membership alone: an
 * attribute, a port, an end, a subject, a performed action or a succession is referential by what
 * it is (`composableKind` in internal/ir/view).
 */
const COMPOSABLE_KINDS: ReadonlySet<string> = new Set([
  "part", "item", "occurrence", "individual", "snapshot", "timeslice",
  "action", "state", "calc", "constraint", "requirement", "concern",
  "case", "analysis", "verification", "use", "view", "viewpoint", "rendering",
  "connection", "interface", "allocation", "flow", "message", "metadata",
]);

/** KIND_MODIFIERS precede a kind keyword (`NotationKeyword` in internal/syntax/ast). */
const KIND_MODIFIERS: ReadonlySet<string> = new Set(["abstract", "variation", "variant"]);

// notationWords splits a kind at its spaces. A user-defined keyword is one word whatever its
// name holds, `#'Safety Level'` (`cutNotationWord` in internal/syntax/ast).
function notationWords(kind: string): string[] {
  const words: string[] = [];
  let start = 0;
  let quoted = false;
  for (let i = 0; i < kind.length; i++) {
    const c = kind[i];
    if (quoted && c === "\\") {
      i++;
    } else if (c === "'" && (quoted || kind[start] === "#")) {
      quoted = !quoted;
    } else if (c === " " && !quoted) {
      words.push(kind.slice(start, i));
      start = i + 1;
    }
  }
  return [...words, kind.slice(start)];
}

/**
 * kindKeyword is the kind a node's keyword line names. A nested referential usage of a kind that
 * could be composite, which no hollow diamond is drawn to say, is `ref` before its kind keyword
 * and after its modifiers: «ref part», «abstract ref part».
 */
function kindKeyword(kind: string, membership?: FeatureMembership): string {
  const words = notationWords(kind);
  let modifiers = 0;
  while (modifiers < words.length - 1 && (KIND_MODIFIERS.has(words[modifiers]) || words[modifiers].startsWith("#"))) {
    modifiers++;
  }
  if (membership?.reference !== true || !COMPOSABLE_KINDS.has(words[modifiers])) {
    return kind;
  }
  return [...words.slice(0, modifiers), "ref", ...words.slice(modifiers)].join(" ");
}

/**
 * featureMemberships is, for each usage nested in its owner's node, what its composition or
 * reference edge says of it: the nesting draws the membership, so the usage's label carries it
 * (`nestedFeatures` in internal/ir/view).
 */
export function featureMemberships(result: RenderResult): Map<string, FeatureMembership> {
  const nodes = new Map((result.nodes ?? []).map((node) => [node.id, node]));
  const memberships = new Map<string, FeatureMembership>();
  for (const edge of result.edges ?? []) {
    const member = nodes.get(edge.to);
    if (
      (edge.kind === "composition" || edge.kind === "reference") &&
      member?.parent === edge.from &&
      declares(edge, member)
    ) {
      const library = member.origin?.uri.startsWith(`${STDLIB_SCHEME}:`) === true;
      memberships.set(member.id, { reference: edge.kind === "reference" && !library, multiplicity: edge.label });
    }
  }
  return memberships;
}

function sameRange(a: Range, b: Range): boolean {
  return (
    a.start.line === b.start.line &&
    a.start.character === b.start.character &&
    a.end.line === b.end.line &&
    a.end.character === b.end.character
  );
}

// nested reports a membership the nesting already draws: the own membership of a member drawn
// inside its owner's box, or pinned on its border. No membership is drawn twice, so it gets no edge.
function nested(placed: ReadonlyMap<string, PlacedNode>, edge: RenderEdge): boolean {
  if (!ownMembership(edge, placed)) {
    return false;
  }
  const member = placed.get(edge.to)!;
  return member.snapped !== undefined || within(member.box, placed.get(edge.from)!.box);
}

// memberEdgeOwners is the nodes that keep a lane under their header: a relationship stated about
// a nested member meets the owner at its header line, and an edge at a member whose membership
// the nesting draws leaves the owner by that lane, below the header. Hiding a kind hides no
// nesting, so an own membership keeps the lane whatever kinds are shown.
function memberEdgeOwners(
  edges: RenderEdge[],
  placed: Map<string, PlacedNode>,
  hiddenKinds: ReadonlySet<string> | undefined,
): Set<string> {
  const owners = new Set<string>();
  for (const edge of edges) {
    const from = placed.get(edge.from);
    const to = placed.get(edge.to);
    if (from && to && from !== to && (hiddenKinds?.has(edge.kind) !== true || ownMembership(edge, placed))) {
      if (descends(to, from)) {
        owners.add(from.node.id);
      } else if (descends(from, to)) {
        owners.add(to.node.id);
      }
    }
  }
  return owners;
}

// drawnUnder is the boxes drawn inside a node: its drawn children less the pins on its
// border, and the drawn members under a clipped child, which has no box of its own.
function drawnUnder(entry: PlacedNode): PlacedNode[] {
  return entry.children.flatMap((child) => {
    if (child.snapped) return [];
    return child.clipped ? drawnUnder(child) : [child];
  });
}

/** headerBox is the strip a node's label takes at the top of its box: the whole box when nothing is drawn inside it. */
export function headerBox(entry: PlacedNode): Box {
  if (entry.collapsed || drawnUnder(entry).length === 0) {
    return entry.box;
  }
  const { height } = headerSize(entry.shape, entry.lines);
  return { x: entry.box.x, y: entry.box.y, width: entry.box.width, height: Math.min(height, entry.box.height) };
}

// headerBoxes is every drawn node's header, which an edge's label is kept off.
function headerBoxes(placed: Map<string, PlacedNode>): Box[] {
  return [...placed.values()].filter((entry) => !undrawn(entry)).map(headerBox);
}

// encloses reports a container an edge's other end is drawn inside: the edge is routed
// inside it, from its header line.
function encloses(container: PlacedNode, entry: PlacedNode): boolean {
  return (
    descends(entry, container) &&
    !undrawn(container) &&
    drawnUnder(container).length > 0 &&
    within(entry.box, container.box)
  );
}

// laneShift is how far the nth edge at one place stands off the first: 0, a lane right, a lane left, two right.
function laneShift(n: number): number {
  return (n % 2 === 1 ? 1 : -1) * Math.ceil(n / 2) * NUDGING;
}

// scopeOf is the innermost box both ends of an edge are drawn inside — one of the ends
// itself, when the other is its member, else a box both descend from. An end met at a
// port on a box's border has no scope: the port is on the border, not inside it.
function scopeOf(
  source: PlacedNode,
  target: PlacedNode,
  sourcePort: string | undefined,
  targetPort: string | undefined,
): PlacedNode | undefined {
  if (encloses(source, target)) {
    return sourcePort === undefined ? source : undefined;
  }
  if (encloses(target, source)) {
    return targetPort === undefined ? target : undefined;
  }
  for (let parent = source.parent; parent; parent = parent.parent) {
    if (encloses(parent, source) && encloses(parent, target)) {
      return parent;
    }
  }
  return undefined;
}

// clippingNotice counts the nodes clipped from a stated box, worded like the renderer's row notice.
function clippingNotice(placed: ReadonlyMap<string, PlacedNode>): string[] {
  let clipped = 0;
  for (const entry of placed.values()) {
    if (entry.clipped) {
      clipped++;
    }
  }
  return clipped === 0
    ? []
    : [`${clipped} node(s) with no room in the stated size of the box above them, left undrawn`];
}

/**
 * labelLines is a node's label as the graphical notation stacks it: «kind», head, detail —
 * the «kind», the `: Type`, the detail and the name's qualification only when `shown`, the
 * optional notation elements the rendering draws, names keywords, typings, compartments and
 * qualifiers; a result without `shown` draws them all.
 */
export function labelLines(
  node: RenderNode,
  shown?: string[],
  names?: ReadonlyMap<string, string>,
  membership?: FeatureMembership,
): string[] {
  if (symbolSize(shapeOfNode(node))) {
    return [];
  }
  const draws = (element: string): boolean =>
    shown === undefined || shown.includes(element);
  if (node.kind === STATEMENT_ROW_KIND) {
    return [node.text ?? ""];
  }
  const lines: string[] = [];
  const statement = STATEMENT_KINDS.has(node.kind);
  const annotation = ANNOTATION_KINDS.has(node.kind);
  const keyword =
    (node.name !== "" || node.arrow !== undefined || statement || annotationKeyworded(node)) &&
    draws("keywords") &&
    node.keywordHidden !== true;
  if (keyword) {
    // A swimlane is headed by what it stands for, its performer (§8.2.3.17).
    lines.push(`«${node.kind === SWIMLANE_KIND ? "performer" : kindKeyword(node.kind, membership)}»`);
  }
  if (annotation && node.name === "") {
    // Unnamed, the locale or language heads the note, else the body itself does (§8.2.3.4).
    lines.push(...(node.detail !== "" ? node.detail : (node.text ?? "")).split("\n"));
    if (node.detail !== "" && (node.text ?? "") !== "") {
      lines.push(...(node.text ?? "").split("\n"));
    }
    return lines;
  }
  if (statement && node.name === "" && node.text) {
    lines.push(node.text);
  } else if ((node.arrow === undefined || node.name !== "" || node.detail !== "" || (node.text ?? "") !== "") && (node.name !== "" || !statement || !keyword)) {
    lines.push(...labelHead(node, draws("typings"), draws("qualifiers"), names, membership?.multiplicity).split("\n"));
  }
  if (node.parallel && draws("keywords")) {
    lines.push("«parallel»");
  }
  if (node.detail !== "" && draws("compartments")) {
    lines.push(node.detail);
  }
  if (ANNOTATION_KINDS.has(node.kind) && node.name !== "" && (node.text ?? "") !== "") {
    lines.push(...(node.text ?? "").split("\n"));
  }
  if (node.arrow !== undefined) {
    lines.push(ARROW_ROW);
  }
  return lines;
}

/** The annotation nodes of §8.2.3.4, whose body follows the head and detail even when named. */
const ANNOTATION_KINDS: ReadonlySet<string> = new Set(["comment", "doc", "rep"]);

/** Documentation and textual representations are headed by their keyword even unnamed; a comment only with a name or locale. */
function annotationKeyworded(node: RenderNode): boolean {
  return node.kind === "doc" || node.kind === "rep" || (node.kind === "comment" && node.detail !== "");
}

/** LabelLineClass is the part of a label a line is: its «kind», its head or a detail line. */
export type LabelLineClass = "keyword" | "head" | "detail";

/**
 * labelLineClass is the part of its label the i-th of `lines` is: a leading «kind»
 * over a head is the keyword, the line after it (or the first) the head, the rest detail.
 */
export function labelLineClass(lines: readonly string[], i: number): LabelLineClass {
  const keyworded = lines.length > 1 && /^«.+»$/u.test(lines[0]);
  if (keyworded && i === 0) {
    return "keyword";
  }
  const head = keyworded ? 1 : 0;
  return i === head ? "head" : "detail";
}

/** nameSegments splits a qualified name at its `::`, a quoted segment with its escapes kept whole. */
function nameSegments(name: string): string[] {
  const segments: string[] = [];
  let start = 0;
  let quoted = false;
  for (let i = 0; i < name.length; i++) {
    const c = name[i];
    if (quoted && c === "\\") {
      i++;
    } else if (c === "'") {
      quoted = !quoted;
    } else if (!quoted && c === ":" && name[i + 1] === ":") {
      segments.push(name.slice(start, i));
      start = i + 2;
      i++;
    }
  }
  segments.push(name.slice(start));
  return segments;
}

// nameSegments always yields a segment, so the fallback never applies.
function lastSegment(segments: readonly string[]): string {
  return segments.at(-1) ?? "";
}

/** simpleName is the last segment of a qualified name, a quoted segment kept whole. */
export function simpleName(name: string): string {
  return lastSegment(nameSegments(name));
}

/**
 * simpleNames is each node's shortest own name, by id: its last segment, extended
 * back over the qualifier until no other node ends in the same segments, as the
 * server names the nodes of its own forms.
 */
export function simpleNames(nodes: readonly RenderNode[]): Map<string, string> {
  const segments = new Map<string, string[]>();
  const groups = new Map<string, RenderNode[]>();
  for (const node of nodes) {
    if (node.name === "") {
      continue;
    }
    const parts = nameSegments(node.name);
    segments.set(node.id, parts);
    const last = lastSegment(parts);
    groups.set(last, [...(groups.get(last) ?? []), node]);
  }
  const suffix = (parts: string[], n: number): string =>
    parts.slice(parts.length - n).join("::");
  const out = new Map<string, string>();
  for (const group of groups.values()) {
    for (const node of group) {
      const parts = segments.get(node.id)!;
      let n = 1;
      while (
        n < parts.length &&
        group.some(
          (other) =>
            other !== node &&
            suffix(segments.get(other.id)!, n) === suffix(parts, n),
        )
      ) {
        n++;
      }
      out.set(node.id, n === parts.length ? node.name : suffix(parts, n));
    }
  }
  return out;
}

/** glyphSize uses the same average-glyph metrics as a node label, without box padding. */
export function glyphSize(text: string): { width: number; height: number } {
  return {
    width: Math.ceil([...text].length * GLYPH_WIDTH),
    height: LINE_HEIGHT,
  };
}

/** portLabelPlacement puts a port name outside its box and clear of its edge path. */
export function portLabelPlacement(
  box: Box,
  port: PlacedPort,
): PortLabelPlacement {
  const center = portCenter(box, port);
  const square = portBox(box, port);
  const size = glyphSize(portName(port.port));
  let x: number;
  let y: number;
  let anchor: "start" | "end" = "start";
  switch (port.side) {
    case "north":
      x = square.x + PORT_SIZE + 2;
      y = box.y - 2;
      break;
    case "east":
      x = square.x + PORT_SIZE + 2;
      y = center.y - PORT_SIZE / 2 - 1;
      break;
    case "south":
      x = square.x + PORT_SIZE + 2;
      y = box.y + box.height + PORT_SIZE / 2 + FONT_SIZE;
      break;
    case "west":
      x = square.x - 2;
      y = center.y - PORT_SIZE / 2 - 1;
      anchor = "end";
      break;
  }
  return {
    x,
    y,
    anchor,
    bounds: {
      x: anchor === "end" ? x - size.width : x,
      y: y - size.height,
      ...size,
    },
  };
}

/** Extent is a bounding box grown to reach every point put to it; empty until one is. */
class Extent {
  private left = Infinity;
  private top = Infinity;
  private right = -Infinity;
  private bottom = -Infinity;

  /** of starts an extent already covering a box. */
  static of(box: Box): Extent {
    const extent = new Extent();
    extent.reach(box.x, box.y);
    extent.reach(box.x + box.width, box.y + box.height);
    return extent;
  }

  reach(x: number, y: number): void {
    this.left = Math.min(this.left, x);
    this.top = Math.min(this.top, y);
    this.right = Math.max(this.right, x);
    this.bottom = Math.max(this.bottom, y);
  }

  box(): Box {
    return { x: this.left, y: this.top, width: this.right - this.left, height: this.bottom - this.top };
  }
}

/** nodeExtent covers a node, its ports and labels, plus any outward port-pin leg requested. */
export function nodeExtent(
  node: PlacedNode,
  portExitLeg: number | ((port: PlacedPort) => number) = 0,
): Box {
  const extent = Extent.of(node.box);
  for (const port of node.ports) {
    const square = portBox(node.box, port);
    const label = portLabelPlacement(node.box, port).bounds;
    extent.reach(square.x, square.y);
    extent.reach(square.x + square.width, square.y + square.height);
    extent.reach(label.x, label.y);
    extent.reach(label.x + label.width, label.y + label.height);
    const exitLeg =
      typeof portExitLeg === "function" ? portExitLeg(port) : portExitLeg;
    if (exitLeg > 0) {
      const face = portFace(node.box, port);
      switch (port.side) {
        case "north":
          extent.reach(face.x, face.y - exitLeg);
          break;
        case "east":
          extent.reach(face.x + exitLeg, face.y);
          break;
        case "south":
          extent.reach(face.x, face.y + exitLeg);
          break;
        case "west":
          extent.reach(face.x - exitLeg, face.y);
          break;
      }
    }
  }
  if (node.snapped && node.parent) {
    const label = portLabelPlacement(node.parent.box, node.snapped).bounds;
    extent.reach(label.x, label.y);
    extent.reach(label.x + label.width, label.y + label.height);
  }
  if (node.parent?.lifeline !== undefined) {
    const label = proxyLabelPlacement(node);
    extent.reach(label.x + label.width, label.y);
  }
  return extent.box();
}

/** proxyLabelPlacement is where a proxy's name is drawn: to the right of its point, on its baseline. */
export function proxyLabelPlacement(proxy: PlacedNode): { x: number; y: number; width: number; height: number } {
  const size = glyphSize(proxy.lines.join(""));
  return { x: proxy.box.x + proxy.box.width + 4, y: proxy.box.y + proxy.box.height, ...size };
}

/** edgeLabelBox is the box an edge's label is drawn in, centred over the edge's midpoint; none for an unlabelled edge. */
export function edgeLabelBox(edge: PlacedEdge): Box | undefined {
  return edge.edge.label === "" ? undefined : labelBoxAt(edge.label, glyphSize(edge.edge.label));
}

// labelBoxAt is the box a label of the given size takes when drawn at a point: centred on
// it, its baseline EDGE_LABEL_RISE above it.
function labelBoxAt(at: RenderPoint, size: { width: number; height: number }): Box {
  return {
    x: at.x - size.width / 2,
    y: at.y - EDGE_LABEL_RISE - FONT_SIZE,
    width: size.width,
    height: size.height,
  };
}

function overlaps(a: Box, b: Box): boolean {
  return a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
}

// labelPoint is where an edge's label sits: on the route, as near its middle as the label's
// box clears every header. Along a segment the nearest clear spot is the middle itself or
// where the box touches a header it would otherwise cover, so those are the candidates.
function labelPoint(points: RenderPoint[], label: string, headers: Box[]): RenderPoint {
  const middle = midpoint(points);
  if (label === "" || headers.length === 0) {
    return middle;
  }
  const size = glyphSize(label);
  const clear = (at: RenderPoint): boolean => !headers.some((header) => overlaps(labelBoxAt(at, size), header));
  if (clear(middle)) {
    return middle;
  }
  let best: RenderPoint | undefined;
  let nearest = Infinity;
  const consider = (at: RenderPoint): void => {
    const distance = Math.hypot(at.x - middle.x, at.y - middle.y);
    if (distance < nearest && clear(at)) {
      best = at;
      nearest = distance;
    }
  };
  for (let i = 1; i < points.length; i++) {
    const [a, b] = [points[i - 1], points[i]];
    const vertical = a.x === b.x;
    if (!vertical && a.y !== b.y) {
      consider({ x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 });
      continue;
    }
    const [low, high] = vertical ? [Math.min(a.y, b.y), Math.max(a.y, b.y)] : [Math.min(a.x, b.x), Math.max(a.x, b.x)];
    const along = (value: number): RenderPoint => (vertical ? { x: a.x, y: value } : { x: value, y: a.y });
    const candidates = [(low + high) / 2];
    for (const header of headers) {
      if (vertical) {
        candidates.push(header.y + EDGE_LABEL_RISE + FONT_SIZE - size.height, header.y + header.height + EDGE_LABEL_RISE + FONT_SIZE);
      } else {
        candidates.push(header.x - size.width / 2, header.x + header.width + size.width / 2);
      }
    }
    for (const value of candidates) {
      if (value >= low && value <= high) {
        consider(along(value));
      }
    }
  }
  return best ?? middle;
}

/** edgeExtent covers an edge's polyline, the arrowheads at its ends and its label. */
export function edgeExtent(edge: PlacedEdge): Box {
  const extent = new Extent();
  for (const point of edge.points) {
    extent.reach(point.x, point.y);
  }
  for (const end of [edge.points[0], edge.points.at(-1)]) {
    if (end) {
      extent.reach(end.x - MARKER_REACH, end.y - MARKER_REACH);
      extent.reach(end.x + MARKER_REACH, end.y + MARKER_REACH);
    }
  }
  const label = edgeLabelBox(edge);
  if (label) {
    extent.reach(label.x, label.y);
    extent.reach(label.x + label.width, label.y + label.height);
  }
  return extent.box();
}

/** endBox is the box an edge meets at one end: an owner meets the edge to its member at its header line, not on its outer border. */
function endBox(end: PlacedNode | undefined, other: PlacedNode | undefined, viaPort: boolean): Box {
  if (!end) return EMPTY_BOX;
  return !viaPort && other && encloses(end, other) ? headerBox(end) : end.box;
}

/** clampNodeToBounds keeps a node's full visible and routing extent inside a box. */
export function clampNodeToBounds(
  node: PlacedNode,
  at: RenderPoint,
  bounds: Box,
  portExitLeg: number | ((port: PlacedPort) => number) = 0,
): RenderPoint {
  const extent = nodeExtent(node, portExitLeg);
  const left = extent.x - node.box.x;
  const top = extent.y - node.box.y;
  const right = extent.x + extent.width - node.box.x;
  const bottom = extent.y + extent.height - node.box.y;
  const minX = bounds.x - left;
  const minY = bounds.y - top;
  return {
    x: Math.min(
      Math.max(at.x, minX),
      Math.max(minX, bounds.x + bounds.width - right),
    ),
    y: Math.min(
      Math.max(at.y, minY),
      Math.max(minY, bounds.y + bounds.height - bottom),
    ),
  };
}

/** Finds the nearest free, in-bounds position for a node. */
export function freePlacement(
  node: PlacedNode,
  at: RenderPoint,
  others: PlacedNode[],
  bounds: Box,
  portExitLeg: number | ((node: PlacedNode, port: PlacedPort) => number),
  direction?: { x: number; y: number },
): RenderPoint | undefined {
  const exitLeg = (entry: PlacedNode, port: PlacedPort): number =>
    typeof portExitLeg === "number" ? portExitLeg : portExitLeg(entry, port);
  const clamp = (point: RenderPoint): RenderPoint =>
    clampNodeToBounds(node, point, bounds, (port) => exitLeg(node, port));
  const extentAt = (entry: PlacedNode, point: RenderPoint): Box =>
    nodeExtent(
      { ...entry, box: { ...entry.box, x: point.x, y: point.y } },
      (port) => exitLeg(entry, port),
    );
  const expandedAt = (point: RenderPoint): Box =>
    inflate(extentAt(node, point), CLEARANCE);
  const otherExtents = others
    .filter((other) => other.node.id !== node.node.id && !undrawn(other))
    .map((other) => inflate(extentAt(other, other.box), CLEARANCE));
  const isFree = (point: RenderPoint): boolean => {
    const extent = expandedAt(point);
    return otherExtents.every((other) => !intersectsBoxes(extent, other));
  };
  const clampedAt = clamp(at);
  if (isFree(clampedAt)) {
    return clampedAt;
  }

  const movingAtOrigin = expandedAt({ x: node.box.x, y: node.box.y });
  const leftOffset = movingAtOrigin.x - node.box.x;
  const rightOffset = movingAtOrigin.x + movingAtOrigin.width - node.box.x;
  const topOffset = movingAtOrigin.y - node.box.y;
  const bottomOffset = movingAtOrigin.y + movingAtOrigin.height - node.box.y;
  const baseExtent = extentAt(node, node.box);
  const minX = bounds.x - (baseExtent.x - node.box.x);
  const minY = bounds.y - (baseExtent.y - node.box.y);
  const maxX = Math.max(
    minX,
    bounds.x + bounds.width - (baseExtent.x + baseExtent.width - node.box.x),
  );
  const maxY = Math.max(
    minY,
    bounds.y + bounds.height - (baseExtent.y + baseExtent.height - node.box.y),
  );
  const xs = new Set([at.x, minX, maxX]);
  const ys = new Set([at.y, minY, maxY]);
  for (const extent of otherExtents) {
    xs.add(extent.x - rightOffset);
    xs.add(extent.x + extent.width - leftOffset);
    ys.add(extent.y - bottomOffset);
    ys.add(extent.y + extent.height - topOffset);
  }

  const candidates = new Map<string, RenderPoint>();
  for (const x of xs) {
    if (x < minX || x > maxX) {
      continue;
    }
    for (const y of ys) {
      if (y >= minY && y <= maxY) {
        candidates.set(`${x},${y}`, { x, y });
      }
    }
  }

  const ordered = [...candidates.values()].sort(
    (first, second) =>
      Math.hypot(first.x - at.x, first.y - at.y) -
      Math.hypot(second.x - at.x, second.y - at.y),
  );
  for (const candidate of ordered) {
    if (direction && !movesInDirection(candidate, at, direction)) {
      continue;
    }
    if (isFree(candidate)) {
      return candidate;
    }
  }
  return direction ? undefined : clampedAt;
}

/** The axis two facing ports share when the other port lies on the far side of this one. */
function facingAxis(
  port: PlacedPort,
  other: PlacedPort,
  ownFace: RenderPoint,
  otherFace: RenderPoint,
): "x" | "y" | undefined {
  const facesEast = port.side === "east" && other.side === "west" && otherFace.x > ownFace.x;
  const facesWest = port.side === "west" && other.side === "east" && otherFace.x < ownFace.x;
  if (facesEast || facesWest) {
    return "y";
  }
  const facesSouth = port.side === "south" && other.side === "north" && otherFace.y > ownFace.y;
  const facesNorth = port.side === "north" && other.side === "south" && otherFace.y < ownFace.y;
  return facesSouth || facesNorth ? "x" : undefined;
}

/** Lines a dropped node's port up with a wired port less than MIN_JOG out of line, where that spot is free
 * of `others` (by default every other shown node). */
export function alignedPlacement(
  node: PlacedNode,
  at: RenderPoint,
  layout: CanvasLayout,
  bounds: Box,
  portExitLeg: number | ((node: PlacedNode, port: PlacedPort) => number),
  others: PlacedNode[] = [...layout.nodes.values()].filter(
    (entry) => entry.node.id !== node.node.id && !undrawn(entry),
  ),
): RenderPoint {
  const nodeId = node.node.id;
  const pairs: Array<{
    port: PlacedPort;
    other: PlacedPort;
    otherNode: PlacedNode;
    axis: "x" | "y";
  }> = [];
  for (const placed of layout.edges) {
    if (placed.hidden) {
      continue;
    }
    const edge = placed.edge;
    const fromIsNode = edge.from === nodeId;
    const toIsNode = edge.to === nodeId;
    if (fromIsNode === toIsNode) {
      continue;
    }
    const otherNode = layout.nodes.get(fromIsNode ? edge.to : edge.from);
    if (!otherNode || undrawn(otherNode)) {
      continue;
    }
    const ownPortId = fromIsNode ? edge.fromPort : edge.toPort;
    const otherPortId = fromIsNode ? edge.toPort : edge.fromPort;
    if (ownPortId === undefined || otherPortId === undefined) {
      continue;
    }
    const port = node.ports.find(
      (candidate) => candidate.port.id === ownPortId,
    );
    const other = otherNode.ports.find(
      (candidate) => candidate.port.id === otherPortId,
    );
    if (!port || !other) {
      continue;
    }
    const ownFace = portFace({ ...node.box, x: at.x, y: at.y }, port);
    const otherFace = portFace(otherNode.box, other);
    const axis = facingAxis(port, other, ownFace, otherFace);
    if (axis) {
      pairs.push({ port, other, otherNode, axis });
    }
  }

  const offsetAt = (
    pair: (typeof pairs)[number],
    position: RenderPoint,
  ): number => {
    const ownCenter = portCenter(
      { ...node.box, x: position.x, y: position.y },
      pair.port,
    );
    const otherCenter = portCenter(pair.otherNode.box, pair.other);
    return pair.axis === "x"
      ? otherCenter.x - ownCenter.x
      : otherCenter.y - ownCenter.y;
  };
  const xShifts = new Set([0]);
  const yShifts = new Set([0]);
  for (const pair of pairs) {
    const offset = offsetAt(pair, at);
    if (Math.abs(offset) > 1e-6 && Math.abs(offset) < MIN_JOG) {
      (pair.axis === "x" ? xShifts : yShifts).add(offset);
    }
  }

  const jogCount = (position: RenderPoint): number =>
    pairs.reduce((count, pair) => {
      const offset = Math.abs(offsetAt(pair, position));
      return count + (offset > 1e-6 && offset < MIN_JOG ? 1 : 0);
    }, 0);
  let best: RenderPoint | undefined;
  let bestJogs = Number.POSITIVE_INFINITY;
  let bestDistance = Number.POSITIVE_INFINITY;
  for (const xShift of xShifts) {
    for (const yShift of yShifts) {
      const candidate = { x: at.x + xShift, y: at.y + yShift };
      const placed = freePlacement(
        node,
        candidate,
        others,
        bounds,
        portExitLeg,
      );
      if (
        !placed ||
        Math.abs(placed.x - candidate.x) > 1e-6 ||
        Math.abs(placed.y - candidate.y) > 1e-6
      ) {
        continue;
      }
      const jogs = jogCount(candidate);
      const distance = Math.hypot(xShift, yShift);
      if (jogs < bestJogs || (jogs === bestJogs && distance < bestDistance)) {
        best = candidate;
        bestJogs = jogs;
        bestDistance = distance;
      }
    }
  }
  return best ?? at;
}

function orthogonalRoute(points: RenderPoint[]): boolean {
  return points.every((point, index) => {
    if (index === 0) {
      return true;
    }
    const previous = points[index - 1];
    return (
      Math.abs(point.x - previous.x) <= 1e-6 ||
      Math.abs(point.y - previous.y) <= 1e-6
    );
  });
}

function routeDirection(start: RenderPoint, end: RenderPoint): RenderPoint {
  const dx = end.x - start.x;
  const dy = end.y - start.y;
  return Math.abs(dx) >= Math.abs(dy)
    ? { x: Math.sign(dx), y: 0 }
    : { x: 0, y: Math.sign(dy) };
}

function followsDirection(
  start: RenderPoint,
  end: RenderPoint,
  direction: RenderPoint,
): boolean {
  const dx = end.x - start.x;
  const dy = end.y - start.y;
  const length = Math.hypot(dx, dy);
  return (
    length > 1e-6 &&
    Math.abs(dx / length - direction.x) <= 1e-6 &&
    Math.abs(dy / length - direction.y) <= 1e-6
  );
}

function manhattanRoute(
  start: RenderPoint,
  startDirection: RenderPoint,
  end: RenderPoint,
  endDirection: RenderPoint,
): RenderPoint[] {
  const a = {
    x: start.x + startDirection.x * CLEARANCE,
    y: start.y + startDirection.y * CLEARANCE,
  };
  const b = {
    x: end.x + endDirection.x * CLEARANCE,
    y: end.y + endDirection.y * CLEARANCE,
  };
  let middle: RenderPoint[];
  if (startDirection.y === 0 && endDirection.y === 0) {
    const dx = b.x - a.x;
    if (dx === 0 || Math.sign(dx) === startDirection.x) {
      const middleX = (a.x + b.x) / 2;
      middle = [a, { x: middleX, y: a.y }, { x: middleX, y: b.y }, b];
    } else {
      const middleY = (a.y + b.y) / 2;
      middle = [a, { x: a.x, y: middleY }, { x: b.x, y: middleY }, b];
    }
  } else if (startDirection.x === 0 && endDirection.x === 0) {
    const dy = b.y - a.y;
    if (dy === 0 || Math.sign(dy) === startDirection.y) {
      const middleY = (a.y + b.y) / 2;
      middle = [a, { x: a.x, y: middleY }, { x: b.x, y: middleY }, b];
    } else {
      const middleX = (a.x + b.x) / 2;
      middle = [a, { x: middleX, y: a.y }, { x: middleX, y: b.y }, b];
    }
  } else if (startDirection.y === 0) {
    middle = [a, { x: b.x, y: a.y }, b];
  } else {
    middle = [a, { x: a.x, y: b.y }, b];
  }
  return compactRoute([{ ...start }, ...middle, { ...end }]);
}

/** Moves an orthogonal route's ends to new points, keeping every segment orthogonal. */
export function reattachRoute(
  route: RenderPoint[],
  start: RenderPoint,
  end: RenderPoint,
): RenderPoint[] {
  const points = compactRoute(route.map((point) => ({ ...point })));
  if (!orthogonalRoute(points) || points.length < 2) {
    return route;
  }
  const startDirection = routeDirection(points[0], points[1]);
  const endDirection = routeDirection(points.at(-1)!, points.at(-2)!);
  const finish = (result: RenderPoint[]): RenderPoint[] => {
    const compacted = compactRoute(result);
    if (
      compacted.length >= 2 &&
      followsDirection(compacted[0], compacted[1], startDirection) &&
      followsDirection(compacted.at(-1)!, compacted.at(-2)!, endDirection)
    ) {
      return compacted;
    }
    return manhattanRoute(start, startDirection, end, endDirection);
  };

  if (points.length === 2) {
    const [first, last] = points;
    if (Math.abs(last.y - first.y) <= 1e-6) {
      if (Math.abs(start.y - end.y) <= 1e-6) {
        return finish([{ ...start }, { ...end }]);
      }
      const middleX = (start.x + end.x) / 2;
      return finish([
        { ...start },
        { x: middleX, y: start.y },
        { x: middleX, y: end.y },
        { ...end },
      ]);
    }
    if (Math.abs(start.x - end.x) <= 1e-6) {
      return finish([{ ...start }, { ...end }]);
    }
    const middleY = (start.y + end.y) / 2;
    return finish([
      { ...start },
      { x: start.x, y: middleY },
      { x: end.x, y: middleY },
      { ...end },
    ]);
  }

  const startDx = start.x - points[0].x;
  const startDy = start.y - points[0].y;
  if (Math.abs(points[1].y - points[0].y) <= 1e-6) {
    points[1].y += startDy;
    if (points.length >= 4) {
      points[1].x += startDx;
      points[2].x += startDx;
    }
  } else {
    points[1].x += startDx;
    if (points.length >= 4) {
      points[1].y += startDy;
      points[2].y += startDy;
    }
  }
  points[0] = { ...start };

  const last = points.length - 1;
  const endDx = end.x - points[last].x;
  const endDy = end.y - points[last].y;
  if (Math.abs(points[last].y - points[last - 1].y) <= 1e-6) {
    points[last - 1].y += endDy;
    if (points.length >= 4) {
      points[last - 1].x += endDx;
      points[last - 2].x += endDx;
    }
  } else {
    points[last - 1].x += endDx;
    if (points.length >= 4) {
      points[last - 1].y += endDy;
      points[last - 2].y += endDy;
    }
  }
  points[last] = { ...end };
  return finish(points);
}

/** Keeps each edge's previous orthogonal route, reattached to its current ends, where the new route is not orthogonal. */
export function keepOrthogonalRoutes(
  next: CanvasLayout,
  previous: CanvasLayout,
): CanvasLayout {
  let edges: PlacedEdge[] | undefined;
  for (let index = 0; index < next.edges.length; index++) {
    const edge = next.edges[index];
    const old = previous.edges[index];
    if (
      edge.hidden ||
      orthogonalRoute(edge.points) ||
      !old ||
      old.hidden ||
      !orthogonalRoute(old.points) ||
      edge.edge.from !== old.edge.from ||
      edge.edge.to !== old.edge.to ||
      edge.edge.fromPort !== old.edge.fromPort ||
      edge.edge.toPort !== old.edge.toPort
    ) {
      continue;
    }

    const source = next.nodes.get(edge.edge.from);
    const target = next.nodes.get(edge.edge.to);
    const sourcePort = source?.ports.find(
      (port) => port.port.id === edge.edge.fromPort,
    );
    const targetPort = target?.ports.find(
      (port) => port.port.id === edge.edge.toPort,
    );
    const start =
      source && sourcePort ? portFace(source.box, sourcePort) : edge.points[0];
    const end =
      target && targetPort
        ? portFace(target.box, targetPort)
        : edge.points.at(-1);
    if (!start || !end) {
      continue;
    }
    const points = reattachRoute(old.points, start, end);
    edges ??= [...next.edges];
    edges[index] = {
      ...edge,
      points,
      route: points.slice(1, -1),
      label: midpoint(points),
      rerouted: true,
    };
  }
  return edges ? { ...next, edges } : next;
}

function movesInDirection(
  candidate: RenderPoint,
  at: RenderPoint,
  direction: RenderPoint,
): boolean {
  if (direction.x !== 0 && direction.y === 0) {
    return (candidate.x - at.x) * direction.x > 0 && candidate.y === at.y;
  }
  if (direction.y !== 0 && direction.x === 0) {
    return (candidate.y - at.y) * direction.y > 0 && candidate.x === at.x;
  }
  return false;
}

function inflate(box: Box, distance: number): Box {
  return {
    x: box.x - distance,
    y: box.y - distance,
    width: box.width + 2 * distance,
    height: box.height + 2 * distance,
  };
}

function intersectsBoxes(first: Box, second: Box): boolean {
  return (
    first.x < second.x + second.width &&
    first.x + first.width > second.x &&
    first.y < second.y + second.height &&
    first.y + first.height > second.y
  );
}

function placePorts(
  edges: RenderEdge[],
  placed: Map<string, PlacedNode>,
  auto?: AutoLayout,
): void {
  for (const entry of placed.values()) {
    if (undrawn(entry)) {
      continue;
    }
    const defaults = new Map<Side, PlacedPort[]>();
    const place = (port: RenderPort, farEnd: (edge: RenderEdge) => string | undefined): PlacedPort => {
      const laid = auto?.ports.get(port.id);
      if (laid) {
        return { port, side: laid.side, offset: laid.offset };
      }
      const side = defaultPortSide(entry, edges, farEnd, placed);
      const positioned = { port, side, offset: 0 };
      const group = defaults.get(side) ?? [];
      group.push(positioned);
      defaults.set(side, group);
      return positioned;
    };
    entry.ports = (entry.node.ports ?? []).map((port) =>
      place(port, (edge) => pinFarEnd(edge, entry.node.id, port.id)),
    );
    const pins = entry.children.filter((child) => child.snapped !== undefined);
    for (const child of pins) {
      child.snapped = place(child.snapped!.port, (edge) => nodeFarEnd(edge, child.node.id));
    }
    for (const group of defaults.values()) {
      group.forEach((port, index) => {
        port.offset = (index + 1) / (group.length + 1);
      });
    }
    for (const child of pins) {
      child.box = portBox(entry.box, child.snapped!);
    }
  }
}

// pinFarEnd is the other end of an edge at node's pin, undefined for an edge elsewhere.
function pinFarEnd(edge: RenderEdge, node: string, pin: string): string | undefined {
  if (edge.from === node && edge.fromPort === pin) {
    return edge.to;
  }
  return edge.to === node && edge.toPort === pin ? edge.from : undefined;
}

// nodeFarEnd is the other end of an edge at node, undefined for an edge elsewhere.
function nodeFarEnd(edge: RenderEdge, node: string): string | undefined {
  if (edge.from === node) {
    return edge.to;
  }
  return edge.to === node ? edge.from : undefined;
}

// defaultPortSide faces a pin at the first edge's far end: a pin on another box faces
// that box, since pins are placed after the boxes; an unwired pin sits on the south side.
function defaultPortSide(
  entry: PlacedNode,
  edges: RenderEdge[],
  farEnd: (edge: RenderEdge) => string | undefined,
  placed: Map<string, PlacedNode>,
): Side {
  let other: PlacedNode | undefined;
  for (const edge of edges) {
    const far = farEnd(edge);
    if (far !== undefined) {
      other = placed.get(far);
      break;
    }
  }
  if (!other || undrawn(other)) {
    return "south";
  }
  const here = center(entry.box);
  const there = center(other.snapped && other.parent ? other.parent.box : other.box);
  const dx = there.x - here.x;
  const dy = there.y - here.y;
  if (Math.abs(dx) >= Math.abs(dy)) {
    return dx >= 0 ? "east" : "west";
  }
  return dy >= 0 ? "south" : "north";
}

// labelHead is a label's first line: the kind of an unnamed node, else the name
// with its type when it has one.
function labelHead(
  node: RenderNode,
  typed: boolean,
  qualified: boolean,
  names?: ReadonlyMap<string, string>,
  multiplicity = "",
): string {
  if (node.name === "") {
    return node.type === "" && (node.text ?? "") !== "" ? node.text! : node.kind;
  }
  const name = (node.inherited ? "^" : "") + (qualified
    ? node.name
    : (names?.get(node.id) ?? simpleName(node.name))) + multiplicity;
  return node.type === "" || !typed ? name : `${name} : ${node.type}`;
}

/** portName is the name a pin is drawn by: `^` before an inherited port's name, as the notation marks it. */
export function portName(port: RenderPort): string {
  return (port.inherited ? "^" : "") + port.name;
}

// labelSize is the box a label needs, its head in bold glyphs.
export function labelSize(lines: string[]): { width: number; height: number } {
  let width = 0;
  lines.forEach((line, i) => {
    width = Math.max(
      width,
      [...line].length * (labelLineClass(lines, i) === "head" ? BOLD_GLYPH_WIDTH : GLYPH_WIDTH),
    );
  });
  return {
    width: Math.max(MIN_WIDTH, Math.ceil(width + 2 * LABEL_PAD_X)),
    height: Math.max(MIN_HEIGHT, lines.length * LINE_HEIGHT + 2 * LABEL_PAD_Y),
  };
}

/** DOT_KINDS are the n-ary dots of §8.2.3.3 and §8.2.3.13: a filled circle with the name beside it. */
export const DOT_KINDS = new Set(["connection dot", "connection def dot", "dependency dot"]);

/** ARROW_ROW is the label row an item box on a connection line keeps for its arrow. */
export const ARROW_ROW = "";

/** shapeOf is the symbol a control node's kind is drawn as, or a label box. */
export function shapeOf(kind: string): Shape {
  switch (kind) {
    case "start":
      return "point";
    case "initial":
      return "circle";
    case "final":
      return "ring";
    case "terminate action":
      return "cross";
    case "fork":
    case "join":
      return "bar";
    case "decision":
    case "merge":
    case "choice":
    case "junction":
      return "diamond";
    case "shallow history":
    case "deep history":
      return "history";
    default:
      return DOT_KINDS.has(kind) ? "circle" : "box";
  }
}

// shapeOfNode prefers the shape the server derived from the node's metaclass, and
// falls back to the kind-based shape for a server that does not report one.
export function shapeOfNode(node: RenderNode): Shape {
  switch (node.shape) {
    case "stadium":
    case "actor":
    case "circle":
    case "ring":
    case "cross":
    case "diamond":
    case "bar":
    case "history":
      return node.shape;
    default:
      return shapeOf(node.kind);
  }
}

// headerSize is the strip a node's label and glyph take; an actor reserves room
// beside its name for the stick figure the notation draws.
export function headerSize(shape: Shape, lines: string[]): { width: number; height: number } {
  const base = symbolSize(shape) ?? labelSize(lines);
  if (shape !== "actor") return base;
  return {
    width: base.width + ACTOR_GLYPH.width + LABEL_PAD_X,
    height: Math.max(base.height, ACTOR_GLYPH.height + 2 * LABEL_PAD_Y),
  };
}

// symbolSize is a symbol's fixed size; undefined for a label box.
export function symbolSize(
  shape: Shape,
): { width: number; height: number } | undefined {
  switch (shape) {
    case "point":
      return { width: POINT_SIZE, height: POINT_SIZE };
    case "circle":
    case "ring":
    case "cross":
    case "diamond":
    case "history":
      return { width: SYMBOL_SIZE, height: SYMBOL_SIZE };
    case "bar":
      return { width: BAR_WIDTH, height: BAR_HEIGHT };
    case "box":
    case "stadium":
    case "actor":
      return undefined;
  }
}

// statedRoute is the route the model or a gesture states for an edge, if one does;
// under the router none is, since a stated route is metadata the panel does not draw.
function statedRoute(
  edge: RenderEdge,
  index: number,
  routes: Map<number, RenderPoint[] | undefined> | undefined,
  routing: Routing,
): RenderPoint[] | undefined {
  if (routing === "router") {
    return undefined;
  }
  return routes?.has(index) ? routes.get(index) : edge.route;
}

// routeEdge is an edge's polyline: from the border of its source, through the
// route's waypoints, to the border of its target; a self-loop swings out to the right.
// folded is whether an end of the edge is not drawn, or the nesting draws it: the edge is then not drawn, whatever kinds the panel shows.
function folded(placed: ReadonlyMap<string, PlacedNode>, edge: RenderEdge): boolean {
  return undrawn(placed.get(edge.from)) || undrawn(placed.get(edge.to)) || nested(placed, edge);
}

// undrawn reports a node the canvas leaves out: one clipped by a stated size.
function undrawn(entry: PlacedNode | undefined): boolean {
  return entry?.clipped === true;
}

/** listedEdges is the rendering's edges at drawn nodes, those of a hidden kind included: what the canvas draws or its relation filter could, which the Relations list counts. */
export function listedEdges(layout: CanvasLayout): RenderEdge[] {
  return layout.edges.filter((edge) => !folded(layout.nodes, edge.edge)).map((edge) => edge.edge);
}

// The auto layout's route applies only where neither end is placed, since an end
// the model or a gesture moved is where the route was computed around it.
function routeEdge(
  edge: RenderEdge,
  index: number,
  placed: Map<string, PlacedNode>,
  routes: Map<number, RenderPoint[] | undefined> | undefined,
  auto?: AutoLayout,
  routing: Routing = DEFAULT_ROUTING,
  hiddenKinds?: ReadonlySet<string>,
  unplaced = false,
): PlacedEdge {
  const stated = unplaced && !routes?.has(index) ? undefined : statedRoute(edge, index, routes, routing);
  const source = placed.get(edge.from);
  const target = placed.get(edge.to);
  const hidden = folded(placed, edge) || hiddenKinds?.has(edge.kind) === true;
  const routed = autoRoute(stated, index, auto, source, target);
  if (routed !== undefined) {
    // ELK's anchors already lie on the boxes' borders, so its polyline is drawn
    // verbatim and a drag edits only the inner waypoints.
    return {
      edge,
      index,
      points: routed,
      route: routed.slice(1, -1),
      label: labelPoint(routed, edge.label, headerBoxes(placed)),
      hidden,
      rerouted: false,
    };
  }
  const route = stated ?? [];
  const fromPort = source?.ports.find((port) => port.port.id === edge.fromPort);
  const toPort = target?.ports.find((port) => port.port.id === edge.toPort);
  const from = endBox(source, target, fromPort !== undefined);
  const to = endBox(target, source, toPort !== undefined);
  let inner = route;
  if (route.length === 0 && edge.from === edge.to) {
    inner = [
      { x: from.x + from.width + LOOP_REACH, y: from.y + from.height / 3 },
      {
        x: from.x + from.width + LOOP_REACH,
        y: from.y + (2 * from.height) / 3,
      },
    ];
  }
  const start = anchor(from, inner[0] ?? center(to));
  const end = anchor(to, inner.at(-1) ?? center(from));
  const startPoint = fromPort ? portFace(from, fromPort) : (pinFace(source) ?? start);
  const endPoint = toPort ? portFace(to, toPort) : (pinFace(target) ?? end);
  const points = [startPoint, ...inner, endPoint];
  return {
    edge,
    index,
    points,
    route,
    label: labelPoint(points, edge.label, headerBoxes(placed)),
    hidden,
    rerouted: false,
  };
}

const EMPTY_BOX: Box = { x: 0, y: 0, width: 0, height: 0 };

// pinFace is where an edge meets a port node pinned on its owner's border: the pin's outer
// face, while the pin sits there; a pin a gesture lifts off the border is met on its own box.
function pinFace(entry: PlacedNode | undefined): RenderPoint | undefined {
  if (!entry?.snapped || !entry.parent || !sameBox(portBox(entry.parent.box, entry.snapped), entry.box)) {
    return undefined;
  }
  return portFace(entry.parent.box, entry.snapped);
}

function sameBox(a: Box | undefined, b: Box): boolean {
  return (
    a?.x === b.x &&
    a.y === b.y &&
    a.width === b.width &&
    a.height === b.height
  );
}

// autoRoute is the auto layout's route for an edge, usable only where neither end
// is placed: an end the model or a gesture moved is where the route was computed.
// One that runs through the header of a container an end lies inside is the router's
// to better: it takes the edge out of the container below its header.
function autoRoute(
  stated: RenderPoint[] | undefined,
  index: number,
  auto: AutoLayout | undefined,
  source: PlacedNode | undefined,
  target: PlacedNode | undefined,
): RenderPoint[] | undefined {
  const routed = laidRoute(stated, index, auto, source, target);
  return routed !== undefined && !throughHeader(routed, source, target) ? routed : undefined;
}

// laidRoute is the auto layout's route for an edge neither end of which is placed.
function laidRoute(
  stated: RenderPoint[] | undefined,
  index: number,
  auto: AutoLayout | undefined,
  source: PlacedNode | undefined,
  target: PlacedNode | undefined,
): RenderPoint[] | undefined {
  const routed =
    stated === undefined && source?.pinned === false && target?.pinned === false
      ? auto?.routes.get(index)
      : undefined;
  return routed !== undefined && routed.length >= 2 ? routed : undefined;
}

// throughHeader reports a route that runs through the header of a container one of its ends is drawn inside.
function throughHeader(points: RenderPoint[], source: PlacedNode | undefined, target: PlacedNode | undefined): boolean {
  for (const end of [source, target]) {
    for (let owner = end?.parent; end && owner; owner = owner.parent) {
      if (undrawn(owner) || !within(end.box, owner.box)) {
        continue;
      }
      const header = headerBox(owner);
      for (let i = 1; i < points.length; i++) {
        if (segmentEnters(points[i - 1], points[i], header)) {
          return true;
        }
      }
    }
  }
  return false;
}

// segmentEnters reports a segment with a point strictly inside a box.
function segmentEnters(a: RenderPoint, b: RenderPoint, box: Box): boolean {
  let enter = 0;
  let leave = 1;
  const clip = (delta: number, low: number, high: number): boolean => {
    if (delta === 0) {
      return low < 0 && high > 0;
    }
    const [near, far] = delta > 0 ? [low / delta, high / delta] : [high / delta, low / delta];
    enter = Math.max(enter, near);
    leave = Math.min(leave, far);
    return true;
  };
  return (
    clip(b.x - a.x, box.x - a.x, box.x + box.width - a.x) &&
    clip(b.y - a.y, box.y - a.y, box.y + box.height - a.y) &&
    enter < leave
  );
}

// avoidable is an edge the panel routes around the boxes: nothing states its route
// (or the router overrides what does), the auto layout has none for it, and both
// ends are drawn and distinct.
function avoidable(
  edge: RenderEdge,
  index: number,
  placed: Map<string, PlacedNode>,
  routes: Map<number, RenderPoint[] | undefined> | undefined,
  auto: AutoLayout | undefined,
  routing: Routing,
  unplaced: boolean,
): boolean {
  const source = placed.get(edge.from);
  const target = placed.get(edge.to);
  const stated = unplaced && !routes?.has(index) ? undefined : statedRoute(edge, index, routes, routing);
  return (
    (stated?.length ?? 0) === 0 &&
    (routing === "router" || !routes?.has(index)) &&
    edge.from !== edge.to &&
    source !== undefined &&
    target !== undefined &&
    !undrawn(source) &&
    !undrawn(target) &&
    autoRoute(stated, index, auto, source, target) === undefined
  );
}

// keepHeldRoutes gives each edge the held layout's route where neither of its ends has moved.
function keepHeldRoutes(
  edges: PlacedEdge[],
  indices: number[],
  placed: Map<string, PlacedNode>,
  held: NonNullable<Overrides["held"]>,
): void {
  for (const index of indices) {
    const edge = edges[index];
    const kept = held.edges[index];
    const source = placed.get(edge.edge.from);
    const target = placed.get(edge.edge.to);
    if (
      kept?.rerouted === true &&
      source !== undefined &&
      target !== undefined &&
      sameBox(held.nodes.get(kept.edge.from)?.box, source.box) &&
      sameBox(held.nodes.get(kept.edge.to)?.box, target.box)
    ) {
      edges[index] = {
        ...edge,
        points: kept.points,
        route: kept.route,
        label: kept.label,
        rerouted: true,
      };
    }
  }
}

// rerouteAroundBoxes replaces the drawn-straight avoidable edges with routes around
// the boxes: the held layout's kept where its ends have not moved during a gesture,
// else libavoid passes grouped by the containers each edge's ends lie inside. The
// route is the panel's, never the model's.
function rerouteAroundBoxes(
  edges: PlacedEdge[],
  placed: Map<string, PlacedNode>,
  roots: PlacedNode[],
  overrides: Overrides,
  auto: AutoLayout | undefined,
  routing: Routing,
): void {
  const indices = edges
    .filter(
      (edge) =>
        !edge.hidden &&
        avoidable(edge.edge, edge.index, placed, overrides.routes, auto, routing, overrides.unplaced === true),
    )
    .map((edge) => edge.index);
  if (overrides.held) {
    keepHeldRoutes(edges, indices, placed, overrides.held);
    return;
  }
  if (indices.length === 0) {
    return;
  }
  // Every drawn leaf and populated container is an obstacle — except, per edge,
  // the containers its ends lie inside, which it must cross to leave. Edges
  // sharing their exempt containers route in one pass; passes see different
  // obstacles, so two edges in different passes are not nudged apart.
  const leaves = new Map<string, Box>();
  const containers = new Map<string, Box>();
  const visit = (entry: PlacedNode): void => {
    if (!undrawn(entry)) {
      (drawnUnder(entry).length === 0 ? leaves : containers).set(entry.node.id, entry.box);
    }
    for (const child of entry.children) {
      if (!child.snapped) {
        visit(child);
      }
    }
  };
  for (const root of roots) {
    visit(root);
  }
  // An edge at a pinned port node meets the router at its owner's shape, on that pin.
  const endOf = (id: string): { node: string; port?: string } => {
    const entry = placed.get(id)!;
    return entry.snapped && entry.parent ? { node: entry.parent.node.id, port: id } : { node: id };
  };
  // An edge whose ends share a box — an owner and its member, two siblings — is routed
  // inside that box: it bounds the route, and the owner end meets the edge at its header.
  const scopes = new Map<number, PlacedNode>();
  const groups = new Map<string, number[]>();
  for (const index of indices) {
    const edge = edges[index].edge;
    const [from, to] = [endOf(edge.from), endOf(edge.to)];
    const scope = scopeOf(placed.get(from.node)!, placed.get(to.node)!, from.port ?? edge.fromPort, to.port ?? edge.toPort);
    if (scope) {
      scopes.set(index, scope);
    }
    // The owners an end lies inside are crossed on the way out; one a placed end lies beyond stays an obstacle.
    const exempt = new Set<string>();
    for (const end of [edge.from, edge.to]) {
      const shape = placed.get(endOf(end).node);
      for (let entry = shape?.parent; entry; entry = entry.parent) {
        if (shape && within(shape.box, entry.box)) {
          exempt.add(entry.node.id);
        }
      }
    }
    const key = [...exempt].sort(byCodeUnit).join(" ") + (scope ? `\n${scope.node.id}` : "");
    const group = groups.get(key) ?? [];
    group.push(index);
    groups.set(key, group);
  }
  const headers = headerBoxes(placed);
  // routeGroup routes a group's edges in one libavoid pass and reports the ones it could not.
  const routeGroup = (exempt: Set<string>, scope: PlacedNode | undefined, group: number[]): number[] => {
    // A node a blocked container fully contains needs no shape of its own — the
    // container covers it, and a shape inside another is no obstacle at all; one
    // sticking out of its container keeps its shape, since the container does not.
    const covered = (entry: PlacedNode): boolean => {
      for (let parent = entry.parent; parent; parent = parent.parent) {
        const box = parent.box;
        if (
          containers.has(parent.node.id) &&
          !exempt.has(parent.node.id) &&
          entry.box.x >= box.x &&
          entry.box.y >= box.y &&
          entry.box.x + entry.box.width <= box.x + box.width &&
          entry.box.y + entry.box.height <= box.y + box.height
        ) {
          return true;
        }
      }
      return false;
    };
    const shapes = new Map<string, AvoidShape>();
    for (const [id] of [...leaves, ...containers]) {
      const entry = placed.get(id)!;
      if (covered(entry)) {
        continue;
      }
      if (!containers.has(id) || !exempt.has(id)) {
        shapes.set(id, avoidShape(entry));
      } else {
        // A container an edge leaves is crossed at its border, never through its header.
        shapes.set(id, { box: headerBox(entry) });
      }
    }
    // The scope's own edges meet it on its header line, each flush above its member.
    const header = scope ? headerBox(scope) : undefined;
    const headerPins = new Map<number, string>();
    const headerPorts: AvoidPort[] = [];
    // Edges of the scope at one member share no pin: each gets its own, a lane apart.
    const atMember = new Map<string, number>();
    for (const index of group) {
      const edge = edges[index].edge;
      const ends = [endOf(edge.from).node, endOf(edge.to).node];
      for (const end of ends) {
        const entry = placed.get(end)!;
        if (entry !== scope) {
          shapes.set(end, avoidShape(entry));
        }
      }
      const member = header && ends.includes(scope!.node.id) ? placed.get(ends.find((end) => end !== scope!.node.id)!) : undefined;
      if (header && member) {
        const id = `${scope!.node.id}/${index}`;
        const taken = atMember.get(member.node.id) ?? 0;
        atMember.set(member.node.id, taken + 1);
        headerPins.set(index, id);
        headerPorts.push({
          id,
          side: "south",
          offset: Math.max(0, Math.min(1, (center(member.box).x + laneShift(taken) - header.x) / header.width)),
          flush: true,
        });
      }
    }
    if (scope && header) {
      shapes.set(scope.node.id, { box: header, ports: headerPorts });
    }
    const routes = avoidRoutes(
      shapes,
      group.map((index) => {
        const edge = edges[index].edge;
        const [from, to] = [endOf(edge.from), endOf(edge.to)];
        const pin = headerPins.get(index);
        return {
          index,
          from: from.node,
          to: to.node,
          fromPort: pin !== undefined && from.node === scope?.node.id ? pin : (from.port ?? edge.fromPort),
          toPort: pin !== undefined && to.node === scope?.node.id ? pin : (to.port ?? edge.toPort),
        };
      }),
      scope ? intersection(scope.box, overrides.bounds) : overrides.bounds,
    );
    if (!routes) {
      return group;
    }
    const unrouted: number[] = [];
    for (const index of group) {
      const points = routes.get(index);
      if (!points) {
        unrouted.push(index);
        continue;
      }
      const edge = edges[index];
      const label = labelPoint(points, edge.edge.label, headers);
      edges[index] = {
        ...edge,
        points,
        route: points.slice(1, -1),
        label,
        rerouted: true,
      };
      // Later labels keep off this one as they keep off the headers.
      if (edge.edge.label !== "") {
        headers.push(labelBoxAt(label, glyphSize(edge.edge.label)));
      }
    }
    return unrouted;
  };
  // Scoped groups go first: an edge the engine finds no route for inside its scope — no
  // room between a member and the border — is routed with the unscoped edges, around the boxes.
  const exemptOf = (key: string): Set<string> => new Set(key === "" ? [] : key.split(" "));
  const unscoped = new Map<string, number[]>();
  const later = (exemptKey: string, indices: number[]): void => {
    if (indices.length > 0) {
      unscoped.set(exemptKey, [...(unscoped.get(exemptKey) ?? []), ...indices]);
    }
  };
  for (const [key, group] of groups) {
    const [exemptKey, scopeId] = key.split("\n");
    later(exemptKey, scopeId === undefined ? group : routeGroup(exemptOf(exemptKey), scopes.get(group[0]), group));
  }
  for (const [exemptKey, group] of unscoped) {
    routeGroup(exemptOf(exemptKey), undefined, group);
  }
  // The router's route replaces the auto layout's only where it is the better one: clear of
  // the headers, and over no more boxes. Elsewhere the edge keeps the auto layout's route.
  const over = (points: RenderPoint[], ends: RenderEdge): number => {
    let count = 0;
    for (const [id, box] of leaves) {
      if (id !== ends.from && id !== ends.to && points.some((point, i) => i > 0 && segmentEnters(points[i - 1], point, box))) {
        count++;
      }
    }
    return count;
  };
  for (const index of indices) {
    const edge = edges[index];
    const [source, target] = [placed.get(edge.edge.from), placed.get(edge.edge.to)];
    const laid = laidRoute(undefined, index, auto, source, target);
    if (
      laid !== undefined &&
      (!edge.rerouted || throughHeader(edge.points, source, target) || over(edge.points, edge.edge) > over(laid, edge.edge))
    ) {
      edges[index] = {
        ...edge,
        points: laid,
        route: laid.slice(1, -1),
        label: labelPoint(laid, edge.edge.label, headers),
        rerouted: false,
      };
    }
  }
}

// avoidShape is a node as the router sees it: its box, with its pins and the port nodes pinned on its border.
function avoidShape(entry: PlacedNode): AvoidShape {
  const pins = entry.children.filter((child) => child.snapped !== undefined).map((child) => child.snapped!);
  return {
    box: entry.box,
    ports: [...entry.ports, ...pins].map(({ port, side, offset }) => ({
      id: port.id,
      side,
      offset,
    })),
  };
}

function center(box: Box): RenderPoint {
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
}

// anchor is where the line from a box's center toward a point leaves the box.
export function anchor(box: Box, toward: RenderPoint): RenderPoint {
  const c = center(box);
  const dx = toward.x - c.x;
  const dy = toward.y - c.y;
  if ((dx === 0 && dy === 0) || box.width === 0 || box.height === 0) {
    return c;
  }
  const scale = Math.min(
    dx === 0 ? Infinity : box.width / 2 / Math.abs(dx),
    dy === 0 ? Infinity : box.height / 2 / Math.abs(dy),
  );
  return { x: c.x + dx * scale, y: c.y + dy * scale };
}

// midpoint is the point halfway along a polyline's length.
function midpoint(points: RenderPoint[]): RenderPoint {
  let total = 0;
  for (let i = 1; i < points.length; i++) {
    total += Math.hypot(
      points[i].x - points[i - 1].x,
      points[i].y - points[i - 1].y,
    );
  }
  let remaining = total / 2;
  for (let i = 1; i < points.length; i++) {
    const length = Math.hypot(
      points[i].x - points[i - 1].x,
      points[i].y - points[i - 1].y,
    );
    if (remaining <= length || i === points.length - 1) {
      const t = length === 0 ? 0 : remaining / length;
      return {
        x: points[i - 1].x + (points[i].x - points[i - 1].x) * t,
        y: points[i - 1].y + (points[i].y - points[i - 1].y) * t,
      };
    }
    remaining -= length;
  }
  return points[0] ?? { x: 0, y: 0 };
}

/** movable reports whether a node can be dragged: a workspace document declares it, so a Layout can reach it, and it is no row listing a performer nor a lane the Layout about its performer leaves to another. */
export function movable(layout: CanvasLayout, entry: PlacedNode): boolean {
  return (
    layout.placeable &&
    reachable(entry.node) &&
    entry.node.kind !== PERFORMER_ROW_KIND &&
    !entry.node.fitted
  );
}

/** fixedReason says why a node of a placeable diagram cannot be dragged, undefined for one that can or a diagram nothing moves in. */
export function fixedReason(layout: CanvasLayout, entry: PlacedNode): string | undefined {
  if (!layout.placeable || movable(layout, entry)) {
    return undefined;
  }
  const name = entry.node.name || entry.node.kind;
  if (entry.node.kind === SWIMLANE_KIND && reachable(entry.node)) {
    return `${name} has another swimlane in this view, the outermost or the first, and its Layout places that one, drawn or folded away; drag that swimlane instead.`;
  }
  if (entry.node.kind === PERFORMER_ROW_KIND) {
    return `${name} is listed as a performer here and moves with the action it performs; drag its swimlane to place it.`;
  }
  if (entry.node.kind === "initial" || entry.node.kind === "final") {
    return `${name} is a standard library element the behavior inherits, not one this model declares, so it cannot be moved here.`;
  }
  return `No workspace document declares ${name}, so it cannot be moved here.`;
}

/** steerable reports whether an edge's route can be edited by hand: the layout draws the model's routes and a workspace document declares the connection. */
export function steerable(layout: CanvasLayout, edge: PlacedEdge): boolean {
  return layout.routing === "model" && routable(layout, edge);
}

// routable reports whether a Route can be written for an edge: a workspace document declares the connection.
function routable(layout: CanvasLayout, edge: PlacedEdge): boolean {
  return layout.placeable && reachable(edge.edge);
}

// nodeUnder is the node drawn on top at a point: the innermost, latest-drawn box holding it,
// passing over the subtree of `except`, which a drag holds over the others.
export function nodeUnder(
  layout: CanvasLayout,
  at: RenderPoint,
  except?: string,
): PlacedNode | undefined {
  let found: PlacedNode | undefined;
  const visit = (entry: PlacedNode): void => {
    if (entry.node.id === except) {
      return;
    }
    if (!undrawn(entry) && contains(entry.box, at)) {
      found = entry;
    }
    for (const child of entry.children) {
      visit(child);
    }
  };
  for (const root of layout.roots) {
    visit(root);
  }
  return found;
}

function contains(box: Box, at: RenderPoint): boolean {
  return (
    at.x >= box.x &&
    at.x <= box.x + box.width &&
    at.y >= box.y &&
    at.y <= box.y + box.height
  );
}

// movedRoute is the route a moved subtree carries with an edge: under `router` only the model's
// stated route, drawn or not; under `model` the drawn route unless the router re-drew it.
function movedRoute(routing: Routing, edge: PlacedEdge): RenderPoint[] {
  if (routing === "router") {
    return edge.edge.route ?? [];
  }
  return edge.rerouted ? [] : edge.route;
}

/**
 * movedNode is what dragging a node by (dx, dy) puts in the model: the node itself,
 * every descendant the model already places, and every stated route between nodes
 * of that subtree — all shifted together; or, `alone` (under an auto layout), the node only.
 */
export function movedNode(
  layout: CanvasLayout,
  id: string,
  dx: number,
  dy: number,
  alone = false,
): Placements | undefined {
  const entry = layout.nodes.get(id);
  if (!entry || !movable(layout, entry)) {
    return undefined;
  }
  if (alone) {
    return { nodes: [{ id, layout: shifted(entry, dx, dy) }], edges: [] };
  }
  const subtree = new Set<string>();
  const nodes: NodePlacement[] = [];
  const visit = (current: PlacedNode, dragged: boolean): void => {
    subtree.add(current.node.id);
    if ((dragged || current.node.x !== undefined) && movable(layout, current)) {
      nodes.push({ id: current.node.id, layout: shifted(current, dx, dy) });
    }
    for (const child of current.children) {
      visit(child, false);
    }
  };
  visit(entry, true);
  // Under `model` the drawn route moves with the subtree (the moved nodes are placed from now
  // on); under `router` only the model's stated route does, drawn or not, never the router's.
  const edges: EdgePlacement[] = [];
  for (const edge of layout.edges) {
    const stated = movedRoute(layout.routing, edge);
    if (
      stated.length > 0 &&
      routable(layout, edge) &&
      subtree.has(edge.edge.from) &&
      subtree.has(edge.edge.to)
    ) {
      edges.push({
        index: edge.index,
        route: stated.map((p) => ({
          x: snap(p.x + dx),
          y: snap(p.y + dy),
        })),
      });
    }
  }
  return { nodes, edges };
}

// liftedEdges routes the edges at the subtree under `id` lifted by (dx, dy): one within it moves
// whole, waypoints included, as movedNode writes it; one crossing its border keeps its waypoints.
export function liftedEdges(
  layout: CanvasLayout,
  id: string,
  dx: number,
  dy: number,
): PlacedEdge[] {
  const entry = layout.nodes.get(id);
  if (!entry) {
    return [];
  }
  const placed = new Map(layout.nodes);
  const subtree = new Set<string>();
  const visit = (current: PlacedNode): void => {
    subtree.add(current.node.id);
    placed.set(current.node.id, {
      ...current,
      box: { ...current.box, x: current.box.x + dx, y: current.box.y + dy },
    });
    for (const child of current.children) {
      visit(child);
    }
  };
  visit(entry);
  // A lifted pin's face is read off its owner's box, so the copies own each other.
  for (const id of subtree) {
    const copy = placed.get(id)!;
    if (copy.parent && subtree.has(copy.parent.node.id)) {
      copy.parent = placed.get(copy.parent.node.id);
    }
  }
  const out: PlacedEdge[] = [];
  for (const edge of layout.edges) {
    const from = subtree.has(edge.edge.from);
    const to = subtree.has(edge.edge.to);
    if (edge.hidden || (!from && !to)) {
      continue;
    }
    const kept = edge.rerouted ? [] : edge.route;
    const route = from && to ? edge.route.map((p) => ({ x: p.x + dx, y: p.y + dy })) : kept;
    out.push(
      routeEdge(edge.edge, edge.index, placed, new Map([[edge.index, route]])),
    );
  }
  return out;
}

// shifted is a node's stated geometry moved by (dx, dy): its size and collapse
// stay as the model has them, so a drag changes position and nothing else.
function shifted(entry: PlacedNode, dx: number, dy: number): LayoutGeometry {
  const { width, height, collapsed } = entry.node;
  const out: LayoutGeometry = {
    x: snap(entry.box.x + dx),
    y: snap(entry.box.y + dy),
  };
  if (width !== undefined && height !== undefined) {
    out.width = width;
    out.height = height;
  }
  if (collapsed) {
    out.collapsed = true;
  }
  return out;
}

/** movedWaypoint is the route with waypoint `point` of edge `index` dragged to `to`. */
export function movedWaypoint(
  layout: CanvasLayout,
  index: number,
  point: number,
  to: RenderPoint,
): Placements | undefined {
  const edge = layout.edges[index];
  if (
    !edge ||
    !steerable(layout, edge) ||
    point < 0 ||
    point >= edge.route.length
  ) {
    return undefined;
  }
  const route = edge.route.map((p, i) =>
    i === point ? { x: snap(to.x), y: snap(to.y) } : p,
  );
  return { nodes: [], edges: [{ index, route }] };
}

/** insertedWaypoint is the route with a new waypoint at `at`, splitting segment `segment` of the drawn polyline. */
export function insertedWaypoint(
  layout: CanvasLayout,
  index: number,
  segment: number,
  at: RenderPoint,
): Placements | undefined {
  const edge = layout.edges[index];
  if (
    !edge ||
    !steerable(layout, edge) ||
    segment < 0 ||
    segment >= edge.points.length - 1
  ) {
    return undefined;
  }
  // Segment i of the polyline runs from the anchor or waypoint i-1 to waypoint i, so the new one takes index i.
  const route = [
    ...edge.route.slice(0, segment),
    { x: snap(at.x), y: snap(at.y) },
    ...edge.route.slice(segment),
  ];
  return { nodes: [], edges: [{ index, route }] };
}

/** removedWaypoint is the route without waypoint `point`; no route at all once none is left. */
export function removedWaypoint(
  layout: CanvasLayout,
  index: number,
  point: number,
): Placements | undefined {
  const edge = layout.edges[index];
  if (
    !edge ||
    !steerable(layout, edge) ||
    point < 0 ||
    point >= edge.route.length
  ) {
    return undefined;
  }
  const route = edge.route.filter((_, i) => i !== point);
  return {
    nodes: [],
    edges: [{ index, route: route.length > 0 ? route : undefined }],
  };
}

/** overridesOf shows placements on the canvas before the model has them. */
export function overridesOf(placements: Placements): Overrides {
  return {
    nodes: new Map(placements.nodes.map((p) => [p.id, p.layout])),
    routes: new Map(placements.edges.map((p) => [p.index, p.route])),
  };
}
