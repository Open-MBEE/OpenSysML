// Places the nodes a model does not place: by the language server's Graphviz, as the DOT and draw.io forms
// are, the panel routing the edges round the boxes; without one, by ELK, which routes the edges itself.
import ELK from "elkjs/lib/elk.bundled.js";
import type { ElkExtendedEdge, ElkNode } from "elkjs/lib/elk-api";

import type {
  LayoutBox,
  LayoutGeometry,
  LayoutParams,
  RenderNode,
  RenderPoint,
  RenderResult,
} from "../protocol";
import {
  CONTAINER_PAD,
  GAP,
  glyphSize,
  featureMemberships,
  headerSize,
  labelLines,
  MARGIN,
  PLACEABLE_KINDS,
  FONT_SIZE,
  PORT_SIZE,
  portKind,
  portName,
  shapeOfNode,
  snap,
  type Side,
  simpleNames,
} from "./layout";

export interface AutoLayout {
  /** Absolute canvas geometry (x, y, width, height) for every node the layout placed. */
  nodes: Map<string, LayoutGeometry>;
  /** By edge index: ELK's orthogonal polyline in absolute canvas coordinates, source anchor first, target anchor last; none under Graphviz, whose edges the panel routes. */
  routes: Map<number, RenderPoint[]>;
  /** ELK's port positions as sides and proportional offsets on their nodes; a port node pinned on its owner's border by its own id. */
  ports: Map<string, { side: Side; offset: number }>;
}

/** Above this many nodes the grid stays: laying out a migrated model must not hang the panel. */
export const AUTO_LAYOUT_LIMIT = 600;

const elk = new ELK();

// PACK_ASPECT_RATIO is the width to height a container packs its unwired children toward.
const PACK_ASPECT_RATIO = 2.5;
const ORDER_STEP = 100000;
// How far below its node the name of a port on the south side reaches: portLabelPlacement's baseline.
const UNWIRED_PORT_REACH = PORT_SIZE / 2 + FONT_SIZE;

/** Places a drawing's boxes with the server's Graphviz layout; undefined where it has none to give. */
export type PlaceBoxes = (graph: LayoutParams) => Promise<Record<string, LayoutBox> | undefined>;

/** How autoLayout treats the model's own placements, and what places the boxes. */
export interface AutoLayoutOptions {
  /** Lay every node and edge out afresh, ignoring the model's Layout and Route annotations, as the panel's Auto layout command does. */
  free?: boolean;
  /** The server's Graphviz layout, used ahead of ELK; absent where no server is asked, as on the landing page. */
  place?: PlaceBoxes;
}

/** The room Graphviz leaves between neighbouring boxes: a lane each side for the panel's router, and one between. */
export const GRAPHVIZ_GAP = GAP * 1.5;

/** The least room Graphviz leaves between ranks, where the edges turn and their labels are written. */
export const GRAPHVIZ_RANK_GAP = GAP * 2;

/**
 * autoLayout lays the rendering out with the server's Graphviz where it answers, else with ELK,
 * or returns undefined when the kind has no editable canvas, the rendering is too large, or both fail.
 */

export async function autoLayout(
  result: RenderResult,
  options: AutoLayoutOptions = {},
): Promise<AutoLayout | undefined> {
  if (
    !PLACEABLE_KINDS.has(result.kind) ||
    (result.nodes?.length ?? 0) === 0 ||
    result.nodes!.length > AUTO_LAYOUT_LIMIT
  ) {
    return undefined;
  }
  const free = options.free === true;
  if (options.place !== undefined) {
    try {
      const laid = await layOutWithGraphviz(result, free, options.place);
      if (laid !== undefined) {
        return laid;
      }
    } catch (err) {
      console.warn(
        `Graphviz layout failed, laying out with ELK: ${err instanceof Error ? err.message : String(err)}`,
      );
    }
  }
  try {
    return await layOut(result, free);
  } catch (err) {
    console.warn(
      `auto layout failed: ${err instanceof Error ? err.message : String(err)}`,
    );
    return undefined;
  }
}

// Hierarchy is a rendering's nodes as the layout nests them.
interface Hierarchy {
  nodes: RenderNode[];
  byId: Map<string, RenderNode>;
  /** Each node's children by its id, the roots under undefined. */
  children: Map<string | undefined, RenderNode[]>;
  /** A port with nothing under it and no pin of its own, that the model leaves unplaced, is a pin on its owner's border, not a node inside it. */
  pinOnBorder(node: RenderNode): boolean;
  /** A node's children laid out inside it: all of them but the pins on its border. */
  nested(node: RenderNode): RenderNode[];
}

function hierarchyOf(result: RenderResult, free: boolean): Hierarchy {
  const nodes = result.nodes ?? [];
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const children = new Map<string | undefined, RenderNode[]>();
  for (const node of nodes) {
    const parent =
      node.parent !== undefined &&
      node.parent !== node.id &&
      byId.has(node.parent)
        ? node.parent
        : undefined;
    const siblings = children.get(parent) ?? [];
    siblings.push(node);
    children.set(parent, siblings);
  }
  const pinOnBorder = (node: RenderNode): boolean =>
    portKind(node.kind) &&
    (children.get(node.id) ?? []).length === 0 &&
    (node.ports ?? []).length === 0 &&
    node.parent !== undefined &&
    node.parent !== node.id &&
    byId.has(node.parent) &&
    (free || node.x === undefined || node.y === undefined);
  const nested = (node: RenderNode): RenderNode[] =>
    (children.get(node.id) ?? []).filter((kid) => !pinOnBorder(kid));
  return { nodes, byId, children, pinOnBorder, nested };
}

// graphvizDirection is the way a kind flows when its view states none: a case rightward and the rest downward,
// as the server's forms do, but an interconnection rightward, so its connectors pass beside container headers.
function graphvizDirection(kind: string): string {
  return kind === "case" || kind === "interconnection" ? "LR" : "TB";
}

// layOutWithGraphviz has the server's Graphviz place the boxes at the sizes the panel draws them, leaving the
// routes and port sides to the panel. Undefined is a server with no Graphviz to lay out with.
async function layOutWithGraphviz(
  result: RenderResult,
  free: boolean,
  place: PlaceBoxes,
): Promise<AutoLayout | undefined> {
  const { nodes, byId, children, pinOnBorder, nested } = hierarchyOf(result, free);
  const names = simpleNames(nodes);
  const memberships = featureMemberships(result);
  const laidNodes = nodes.filter((node) => !pinOnBorder(node));
  const direction = result.direction ?? graphvizDirection(result.kind);
  // A port's name is written sideways from its box: toward the box beside it in its rank, where the ranks run downward.
  const sideways = direction === "TB" || direction === "BT";
  const beside = (node: RenderNode): number => {
    const ports = [...(node.ports ?? []), ...(children.get(node.id) ?? []).filter(pinOnBorder)];
    const widest = Math.max(0, ...ports.map((port) => glyphSize(portName(port)).width));
    return sideways && widest > 0 ? widest + PORT_SIZE : 0;
  };
  const graph: LayoutParams = {
    direction,
    nodes: laidNodes.map((node) => {
      const label = headerSize(shapeOfNode(node), labelLines(node, result.shown, names, memberships.get(node.id)));
      // A leaf of stated size is laid out at it; a container is sized by its header and grows round its members.
      const size =
        !free && node.width !== undefined && node.height !== undefined && nested(node).length === 0
          ? { width: node.width, height: node.height }
          : label;
      const parent = node.parent !== undefined && node.parent !== node.id && byId.has(node.parent) ? node.parent : undefined;
      return {
        id: node.id,
        ...(parent === undefined ? {} : { parent }),
        width: size.width,
        height: size.height,
        ...(beside(node) === 0 ? {} : { beside: beside(node) }),
        ...(node.rank === undefined ? {} : { rank: node.rank }),
      };
    }),
    edges: [],
    gap: GRAPHVIZ_GAP,
    rankGap: GRAPHVIZ_RANK_GAP,
    pad: CONTAINER_PAD,
  };
  // The names of two wired ports facing each other across a rank are written between their boxes.
  let widestName = 0;
  const named = (id: string, portId: string | undefined): void => {
    const node = byId.get(id);
    const port = node?.ports?.find((candidate) => candidate.id === portId);
    const name = port !== undefined ? portName(port) : node !== undefined && pinOnBorder(node) ? node.name : "";
    widestName = Math.max(widestName, glyphSize(name).width);
  };
  // An edge at a pin on a border ranks the pin's owner.
  const end = (id: string): string | undefined => {
    const node = byId.get(id);
    return node === undefined ? undefined : pinOnBorder(node) ? node.parent : node.id;
  };
  for (const edge of result.edges ?? []) {
    const from = end(edge.from);
    const to = end(edge.to);
    if (from !== undefined && to !== undefined && from !== to) {
      graph.edges.push({ from, to });
      named(edge.from, edge.fromPort);
      named(edge.to, edge.toPort);
    }
  }
  if (widestName > 0) {
    graph.rankGap = Math.max(GRAPHVIZ_RANK_GAP, 2 * (widestName + PORT_SIZE) + GAP / 2);
  }
  const boxes = await place(graph);
  if (boxes === undefined) {
    return undefined;
  }
  const placed = new Map<string, LayoutGeometry>();
  for (const node of laidNodes) {
    const box = boxes[node.id];
    if (box === undefined) {
      throw new Error(`the layout places no ${node.id}`);
    }
    const geometry: LayoutGeometry = {
      x: snap(box.x + MARGIN),
      y: snap(box.y + MARGIN),
      width: snap(box.width),
      height: snap(box.height),
    };
    if (node.collapsed) {
      geometry.collapsed = true;
    }
    placed.set(node.id, geometry);
  }
  const routes = new Map<number, RenderPoint[]>();
  if (!free) {
    reconcile(result, children, placed, routes);
  }
  return { nodes: placed, routes, ports: new Map() };
}

// layOut hands ELK the nodes, nested as the model owns them, and the edges, and reads back absolute canvas
// geometry: ELK's node coordinates are relative to their parent, its edge sections to the root.
async function layOut(result: RenderResult, free: boolean): Promise<AutoLayout> {
  const { nodes, byId, children, pinOnBorder, nested } = hierarchyOf(result, free);
  // An edge end is the port it names on the node, else the node itself when that is a pin on a border.
  const endPort = (node: RenderNode, portId: string | undefined): string | undefined => {
    if (node.ports?.some((port) => port.id === portId)) return portId;
    return pinOnBorder(node) ? node.id : undefined;
  };
  const options = spacingOptions();
  // A tree or an action flow runs downward. ELK transposes a compound's size under any direction
  // but RIGHT here, so the layered pass runs rightward over the transposed graph instead.
  const down = result.kind === "tree" || result.kind === "action";
  const turned = <T extends { width: number; height: number }>(size: T, turn: boolean): T =>
    turn ? { ...size, width: size.height, height: size.width } : size;
  const edges: ElkExtendedEdge[] = [];
  const portEndpoints: Array<{ nodeId: string; portId: string }> = [];
  (result.edges ?? []).forEach((edge, index) => {
    if (edge.from === edge.to || !byId.has(edge.from) || !byId.has(edge.to)) {
      return;
    }
    const from = byId.get(edge.from)!;
    const to = byId.get(edge.to)!;
    const fromPort = endPort(from, edge.fromPort);
    const toPort = endPort(to, edge.toPort);
    edges.push({
      id: `e${index}`,
      sources: [fromPort ?? edge.from],
      targets: [toPort ?? edge.to],
    });
    if (fromPort !== undefined) {
      portEndpoints.push({ nodeId: fromPort === from.id ? from.parent! : from.id, portId: fromPort });
    }
    if (toPort !== undefined) {
      portEndpoints.push({ nodeId: toPort === to.id ? to.parent! : to.id, portId: toPort });
    }
  });
  const connectedPorts = new Map<string, Set<string>>();
  for (const { nodeId, portId } of portEndpoints) {
    const ports = connectedPorts.get(nodeId) ?? new Set<string>();
    ports.add(portId);
    connectedPorts.set(nodeId, ports);
  }
  const wired = new Set(
    edges.flatMap((edge) => [...edge.sources, ...edge.targets]),
  );
  for (const { nodeId } of portEndpoints) {
    wired.add(nodeId);
  }
  // unwired reports whether no edge reaches a node or anything inside it.
  const unwired = (node: RenderNode): boolean =>
    !wired.has(node.id) && (children.get(node.id) ?? []).every(unwired);
  // packed is each container of unwired children laid out alone by rectpacking: layered
  // stacks them in one column, and cannot size such a container while its ports have no side.
  const packed = new Map<string, ElkNode>();
  const names = simpleNames(result.nodes ?? []);
  const memberships = featureMemberships(result);
  // unwiredPort reports a node drawing a port or a border pin that no laid edge reaches.
  const unwiredPort = (node: RenderNode): boolean =>
    [...(node.ports ?? []), ...(children.get(node.id) ?? []).filter(pinOnBorder)].some(
      (port) => !connectedPorts.get(node.id)?.has(port.id),
    );
  const stated = (node: RenderNode): boolean => !free && node.width !== undefined && node.height !== undefined;
  // boxed reports a node inside a box of stated size, which clips what does not fit it.
  const boxed = (node: RenderNode): boolean => {
    const parent = node.parent === undefined || node.parent === node.id ? undefined : byId.get(node.parent);
    return parent !== undefined && (stated(parent) || boxed(parent));
  };
  const elkNode = (node: RenderNode, packing = false): ElkNode => {
    const label =
      headerSize(shapeOfNode(node), labelLines(node, result.shown, names, memberships.get(node.id)));
    // A stated size is the box ELK lays the node's siblings out around; its label is the padding above its children.
    const size = stated(node) ? { width: node.width!, height: node.height! } : label;
    const kids = nested(node);
    const alone = packed.get(node.id);
    const order = (children.get(node.parent) ?? []).indexOf(node);
    // Rectpacking has no direction, so only the layered pass is transposed.
    const turn = down && !packing;
    const box = turned(alone ? { width: alone.width ?? 0, height: alone.height ?? 0 } : size, turn);
    const least = turned(size, turn);
    const out: ElkNode = { id: node.id, width: box.width, height: box.height };
    // Interactive crossing minimization sorts siblings by the centers of their input
    // positions, so the seeds stand far enough apart that no node's size can reorder them.
    out.x = out.y = order * ORDER_STEP;
    const pins = (children.get(node.id) ?? [])
      .filter(pinOnBorder)
      .map((pin) => ({ id: pin.id, name: pin.name }));
    const ports = [...(node.ports ?? []), ...pins].filter((port) =>
      connectedPorts.get(node.id)?.has(port.id),
    );
    if (ports.length > 0) {
      out.ports = ports.map((port) => {
        const label = turned(glyphSize(port.name), turn);
        return {
          id: port.id,
          width: PORT_SIZE,
          height: PORT_SIZE,
          layoutOptions: { "elk.port.borderOffset": String(-PORT_SIZE / 2) },
          labels: [
            { text: port.name, width: label.width, height: label.height },
          ],
        };
      });
    }
    if (kids.length > 0 && !alone) {
      out.children = kids.map((kid) => elkNode(kid, packing));
      // A port no edge reaches is drawn on its node's south side with its name below, out of
      // ELK's sight, so the padding under such a member holds the name clear of the border. A node
      // in a box of stated size takes none: grown past that box it would not be drawn at all.
      const foot =
        !boxed(node) && kids.some(unwiredPort) ? UNWIRED_PORT_REACH + CONTAINER_PAD / 2 : CONTAINER_PAD;
      // A container's label sits above its children, so the top padding is its height.
      out.layoutOptions = {
        ...options,
        ...(packing
          ? {
              "elk.algorithm": "rectpacking",
              "elk.aspectRatio": `${PACK_ASPECT_RATIO}`,
            }
          : {}),
        "elk.padding": turn
          ? `[top=${CONTAINER_PAD},left=${label.height},bottom=${CONTAINER_PAD},right=${foot}]`
          : `[top=${label.height},left=${CONTAINER_PAD},bottom=${foot},right=${CONTAINER_PAD}]`,
        "elk.nodeSize.constraints": "MINIMUM_SIZE",
        "elk.nodeSize.minimum": `(${least.width},${least.height})`,
      };
    }
    if (ports.length > 0) {
      out.layoutOptions = {
        ...out.layoutOptions,
        "elk.portConstraints": "FREE",
        "elk.portLabels.placement": "OUTSIDE",
      };
    }
    return out;
  };
  const packable = (node: RenderNode): boolean => {
    const kids = nested(node);
    return kids.length > 0 && kids.every(unwired);
  };
  for (const node of nodes) {
    const parent =
      node.parent === undefined ? undefined : byId.get(node.parent);
    if (packable(node) && !(parent && packable(parent))) {
      // The container's own ports stay out of this pass; the layered pass places them.
      const { ports: _ports, ...graph } = elkNode(node, true);
      packed.set(node.id, await elk.layout(graph));
    }
  }
  const laid = await elk.layout({
    id: "__root__",
    layoutOptions: {
      ...options,
      "elk.algorithm": "layered",
      "elk.hierarchyHandling": "INCLUDE_CHILDREN",
      // Edge section coordinates come back relative to the root, like a node's
      // geometry relative to its parent, so they read as canvas coordinates.
      "org.eclipse.elk.json.edgeCoords": "ROOT",
    },
    children: (children.get(undefined) ?? []).map((node) => elkNode(node)),
    edges,
  });
  const placed = new Map<string, LayoutGeometry>();
  const ports = new Map<string, { side: Side; offset: number }>();
  // walk reads a laid graph back; turn says its coordinates are transposed, as the layered pass's are when down.
  const walk = (node: ElkNode, ox: number, oy: number, turn: boolean): void => {
    for (const laidChild of node.children ?? []) {
      const child = turn
        ? {
            ...laidChild,
            x: laidChild.y,
            y: laidChild.x,
            width: laidChild.height,
            height: laidChild.width,
            ports: laidChild.ports?.map((port) => ({ ...port, x: port.y, y: port.x, width: port.height, height: port.width })),
          }
        : laidChild;
      const x = ox + (child.x ?? 0);
      const y = oy + (child.y ?? 0);
      const geometry: LayoutGeometry = {
        x: snap(x + MARGIN),
        y: snap(y + MARGIN),
        width: snap(child.width ?? 0),
        height: snap(child.height ?? 0),
      };
      if (byId.get(child.id)?.collapsed) {
        geometry.collapsed = true;
      }
      placed.set(child.id, geometry);
      for (const port of child.ports ?? []) {
        const width = child.width ?? 0;
        const height = child.height ?? 0;
        const x = (port.x ?? 0) + (port.width ?? PORT_SIZE) / 2;
        const y = (port.y ?? 0) + (port.height ?? PORT_SIZE) / 2;
        const sides: Array<{
          side: Side;
          distance: number;
          along: number;
          extent: number;
        }> = [
          { side: "north", distance: Math.abs(y), along: x, extent: width },
          {
            side: "east",
            distance: Math.abs(width - x),
            along: y,
            extent: height,
          },
          {
            side: "south",
            distance: Math.abs(height - y),
            along: x,
            extent: width,
          },
          { side: "west", distance: Math.abs(x), along: y, extent: height },
        ];
        const nearest = sides.reduce(
          (best, candidate) =>
            candidate.distance < best.distance ? candidate : best,
          sides[0],
        );
        const offset =
          nearest.extent > 0
            ? Math.max(0, Math.min(1, nearest.along / nearest.extent))
            : 0.5;
        ports.set(port.id, { side: nearest.side, offset });
      }
      const alone = packed.get(child.id);
      walk(alone ?? child, x, y, turn && alone === undefined);
    }
  };
  walk(laid, 0, 0, down);
  const routes = new Map<number, RenderPoint[]>();
  for (const edge of laid.edges ?? []) {
    const index = Number(edge.id.slice(1));
    if (!free && (result.edges?.[index]?.route?.length ?? 0) > 0) {
      continue;
    }
    const points: RenderPoint[] = [];
    for (const section of edge.sections ?? []) {
      points.push(
        section.startPoint,
        ...(section.bendPoints ?? []),
        section.endPoint,
      );
    }
    if (points.length >= 2) {
      routes.set(
        index,
        points.map((point) => ({
          x: snap((down ? point.y : point.x) + MARGIN),
          y: snap((down ? point.x : point.y) + MARGIN),
        })),
      );
    }
  }
  if (!free) {
    reconcile(result, children, placed, routes);
  }
  return { nodes: placed, routes, ports };
}

// reconcile moves each placed node's subtree to the model's place (outermost first), keeps routes
// inside it and drops those crossing its border; then unplaced containers grow to cover their
// children, their own routes dropped.
function reconcile(
  result: RenderResult,
  children: Map<string | undefined, RenderNode[]>,
  placed: Map<string, LayoutGeometry>,
  routes: Map<number, RenderPoint[]>,
): void {
  const nodes = result.nodes ?? [];
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const depth = (node: RenderNode): number => depthOf(node, byId);
  for (const node of nodes
    .filter((n) => n.x !== undefined && n.y !== undefined && placed.has(n.id))
    .sort((a, b) => depth(a) - depth(b))) {
    const geometry = placed.get(node.id)!;
    const dx = node.x! - geometry.x;
    const dy = node.y! - geometry.y;
    const inside = subtreeOf(node.id, children);
    for (const id of inside) {
      // A pin on a border is not placed as a node; it follows its owner's box.
      const moved = id === node.id ? undefined : placed.get(id);
      if (moved === undefined) {
        continue;
      }
      moved.x += dx;
      moved.y += dy;
    }
    geometry.x = node.x!;
    geometry.y = node.y!;
    if (node.width !== undefined) {
      geometry.width = node.width;
    }
    if (node.height !== undefined) {
      geometry.height = node.height;
    }
    shiftRoutes(routes, result.edges!, inside, dx, dy);
  }
  const names = simpleNames(result.nodes ?? []);
  const memberships = featureMemberships(result);
  for (const node of nodes
    .filter(
      (n) =>
        placed.has(n.id) &&
        (n.x === undefined || n.y === undefined),
    )
    .sort((a, b) => depth(b) - depth(a))) {
    const kids = (children.get(node.id) ?? []).filter((child) =>
      placed.has(child.id),
    );
    if (kids.length === 0) {
      continue;
    }
    const geometry = placed.get(node.id)!;
    const header =
      headerSize(shapeOfNode(node), labelLines(node, result.shown, names, memberships.get(node.id)));
    let left = geometry.x;
    let top = geometry.y;
    let right = geometry.x + (geometry.width ?? 0);
    let bottom = geometry.y + (geometry.height ?? 0);
    for (const child of kids) {
      const box = placed.get(child.id)!;
      left = Math.min(left, box.x - CONTAINER_PAD);
      top = Math.min(top, box.y - header.height);
      right = Math.max(right, box.x + (box.width ?? 0) + CONTAINER_PAD);
      bottom = Math.max(bottom, box.y + (box.height ?? 0) + CONTAINER_PAD);
    }
    if (
      left === geometry.x &&
      top === geometry.y &&
      right - left === geometry.width &&
      bottom - top === geometry.height
    ) {
      continue;
    }
    geometry.x = left;
    geometry.y = top;
    geometry.width = right - left;
    geometry.height = bottom - top;
    // The box moved, so routes anchored on its old border are dropped; layoutCanvas re-routes them around the boxes.
    for (const [index] of routes) {
      const edge = result.edges![index];
      if (edge.from === node.id || edge.to === node.id) {
        routes.delete(index);
      }
    }
  }
}

// depthOf counts the placed ancestors above a node.
function depthOf(node: RenderNode, byId: Map<string, RenderNode>): number {
  let d = 0;
  let at = node;
  while (
    at.parent !== undefined &&
    at.parent !== at.id &&
    byId.has(at.parent)
  ) {
    d++;
    at = byId.get(at.parent)!;
  }
  return d;
}

// subtreeOf is a node's id with those of everything nested under it.
function subtreeOf(id: string, children: Map<string | undefined, RenderNode[]>): Set<string> {
  const inside = new Set([id]);
  const stack = [id];
  while (stack.length > 0) {
    for (const child of children.get(stack.pop()!) ?? []) {
      if (!inside.has(child.id)) {
        inside.add(child.id);
        stack.push(child.id);
      }
    }
  }
  return inside;
}

// shiftRoutes moves the routes within a moved subtree by (dx, dy) and drops those crossing its border.
function shiftRoutes(
  routes: Map<number, RenderPoint[]>,
  edges: NonNullable<RenderResult["edges"]>,
  inside: Set<string>,
  dx: number,
  dy: number,
): void {
  for (const [index, points] of routes) {
    const edge = edges[index];
    const from = inside.has(edge.from);
    const to = inside.has(edge.to);
    if (from && to) {
      routes.set(
        index,
        points.map((point) => ({
          x: snap(point.x + dx),
          y: snap(point.y + dy),
        })),
      );
    } else if (from || to) {
      routes.delete(index);
    }
  }
}

// spacingOptions is shared by the root and every compound node so nested
// layers have the same direction, edge routing, and label-friendly gaps.
function spacingOptions(): Record<string, string> {
  return {
    "elk.edgeRouting": "ORTHOGONAL",
    "elk.direction": "RIGHT",
    // Siblings in a layer keep the model's declaration order (seeded through the input positions)
    // rather than whatever crossing minimization settles on, so a diagram reads as the model is written.
    "elk.layered.crossingMinimization.strategy": "INTERACTIVE",
    "elk.spacing.nodeNode": `${GAP}`,
    "elk.layered.spacing.nodeNodeBetweenLayers": `${GAP * 2}`,
    "elk.spacing.edgeNode": `${GAP / 2}`,
    "elk.layered.spacing.edgeNodeBetweenLayers": `${GAP / 2}`,
    "elk.spacing.componentComponent": `${GAP}`,
  };
}
