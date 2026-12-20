// Draws a laid-out rendering as SVG. Every node is a group carrying its rendering
// id, every edge a group carrying its index, and the handles a route is edited by
// carry the edge and the waypoint or segment they stand on; the panel script
// reads those attributes off whatever the pointer lands on.
import type { RenderPoint } from "../protocol";
import {
  ACTOR_GLYPH,
  CanvasLayout,
  EDGE_LABEL_RISE,
  edgeExtent,
  FONT_SIZE,
  FRAME_LINE,
  FRAME_PAD,
  frameBoxes,
  labelLineClass,
  DOT_KINDS,
  liftedEdges,
  MARGIN,
  movable,
  nodeExtent,
  nodeMark,
  pinArrow,
  PlacedEdge,
  PlacedNode,
  portBox,
  portCenter,
  portLabelPlacement,
  PORT_SIZE,
  proxyLabelPlacement,
  portName,
  SECTION_KINDS,
  steerable,
  type PlacedPort,
} from "./layout";

const SVG = "http://www.w3.org/2000/svg";
const LINE_HEIGHT = 18;
const LABEL_PAD_X = 12;
const LABEL_PAD_Y = 8;
const CORNER = 6;
/** The radius of a waypoint handle, and of the smaller handle a segment grows one from. */
export const WAYPOINT_RADIUS = 5;
const SEGMENT_RADIUS = 3.5;

const CLASSIFIER_KINDS = new Set([
  "class", "classifier", "subclassifier", "datatype", "struct", "assoc",
  "assoc struct", "behavior", "function", "predicate", "metaclass", "type",
]);

/**
 * drawCanvas is the SVG of a layout: nodes in tree order under their owners, then
 * edges, then handles.
 */
export function drawCanvas(layout: CanvasLayout): SVGSVGElement {
  const svg = element("svg", {
    xmlns: SVG,
    width: String(layout.width),
    height: String(layout.height),
    viewBox: `${layout.origin.x} ${layout.origin.y} ${layout.width} ${layout.height}`,
    class: "opensysml-canvas",
    "font-size": String(FONT_SIZE),
  });
  svg.append(markers());
  if (layout.frame) {
    svg.append(drawFrame(layout));
  }
  const nodes = element("g", { class: "nodes" });
  for (const root of layout.roots) {
    drawNode(nodes, root, layout);
  }
  svg.append(nodes);
  const edges = element("g", { class: "edges" });
  const handles = element("g", { class: "handles" });
  for (const edge of layout.edges) {
    if (edge.hidden) {
      continue;
    }
    edges.append(drawEdge(edge));
    if (steerable(layout, edge)) {
      handles.append(drawHandles(edge));
    }
  }
  svg.append(edges, handles);
  return svg;
}

// liftNode floats a node, its descendants and the edges at them by (dx, dy) over a canvas that
// stays put, the groups moved marked `lifted`; the canvas grows right and down to keep them in view.
export function liftNode(svg: SVGSVGElement, layout: CanvasLayout, id: string, dx: number, dy: number): void {
  const entry = layout.nodes.get(id);
  if (!entry) {
    return;
  }
  let right = layout.origin.x + layout.width;
  let bottom = layout.origin.y + layout.height;
  const lift = (current: PlacedNode): void => {
    const group = svg.querySelector<SVGGElement>(`g.opensysml-node[data-opensysml-id="${cssEscape(current.node.id)}"]`);
    if (group) {
      group.setAttribute("transform", `translate(${dx} ${dy})`);
      group.classList.add("lifted");
      group.parentElement?.append(group);
      const extent = nodeExtent(current);
      right = Math.max(right, extent.x + extent.width + dx + MARGIN);
      bottom = Math.max(bottom, extent.y + extent.height + dy + MARGIN);
    }
    for (const child of current.children) {
      lift(child);
    }
  };
  lift(entry);
  for (const edge of liftedEdges(layout, id, dx, dy)) {
    const drawn = drawEdge(edge);
    drawn.classList.add("lifted");
    svg.querySelector(`g.opensysml-edge[data-edge="${edge.index}"]`)?.replaceWith(drawn);
    if (steerable(layout, edge)) {
      const handles = drawHandles(edge);
      handles.classList.add("lifted");
      svg.querySelector(`g.edge-handles[data-edge="${edge.index}"]`)?.replaceWith(handles);
    }
    const extent = edgeExtent(edge);
    right = Math.max(right, extent.x + extent.width + MARGIN);
    bottom = Math.max(bottom, extent.y + extent.height + MARGIN);
  }
  const width = right - layout.origin.x;
  const height = bottom - layout.origin.y;
  // The canvas is drawn at its viewBox's size times the zoom; growing keeps that zoom.
  const zoom = Number(svg.getAttribute("width")) / layout.width || 1;
  svg.setAttribute("width", String(width * zoom));
  svg.setAttribute("height", String(height * zoom));
  svg.setAttribute("viewBox", `${layout.origin.x} ${layout.origin.y} ${width} ${height}`);
}

/** cssEscape quotes an id for an attribute selector, since CSS.escape is not in every webview host. */
export function cssEscape(value: string): string {
  return value.replace(/["\\]/g, String.raw`\$&`);
}

// markers are the SysML v2 §8.2.3 arrowheads drawEdge ends edges in (see the
// docs' notation table); the defs also hold Cameo's pale-yellow fill gradient.
function markers(): SVGDefsElement {
  const defs = element("defs", {});
  const gradient = element("linearGradient", { id: "cameo-fill", x1: "0", y1: "0", x2: "0", y2: "1" });
  gradient.append(
    element("stop", { offset: "0", "stop-color": "#FFFFCC" }),
    element("stop", { offset: "1", "stop-color": "#FFFFF2" }),
  );
  defs.append(gradient);
  const filled = element("marker", {
    id: "arrow", viewBox: "0 0 10 10", refX: "9", refY: "5",
    markerWidth: "9", markerHeight: "9", orient: "auto-start-reverse",
  });
  filled.append(element("path", { d: "M 0 0 L 10 5 L 0 10 z", class: "arrow-fill" }));
  const open = element("marker", {
    id: "arrow-open", viewBox: "0 0 10 10", refX: "9", refY: "5",
    markerWidth: "9", markerHeight: "9", orient: "auto-start-reverse",
  });
  open.append(element("path", { d: "M 0 0 L 10 5 L 0 10", class: "arrow-line" }));
  const triangle = element("marker", {
    id: "triangle-hollow", viewBox: "0 0 12 12", refX: "11", refY: "6",
    markerWidth: "12", markerHeight: "12", orient: "auto-start-reverse",
  });
  triangle.append(element("path", { d: "M 0.5 0.5 L 11.5 6 L 0.5 11.5 z", class: "arrow-hollow" }));
  // The typing's dots sit at the triangle's base, the redefinition's bar across the line behind it.
  const triangleDots = element("marker", {
    id: "triangle-dots", viewBox: "0 0 18 12", refX: "17", refY: "6",
    markerWidth: "18", markerHeight: "12", orient: "auto-start-reverse",
  });
  triangleDots.append(
    element("path", { d: "M 6.5 0.5 L 17.5 6 L 6.5 11.5 z", class: "arrow-hollow" }),
    element("circle", { cx: "3", cy: "3", r: "1.6", class: "arrow-fill" }),
    element("circle", { cx: "3", cy: "9", r: "1.6", class: "arrow-fill" }),
  );
  const triangleBar = element("marker", {
    id: "triangle-bar", viewBox: "0 0 16 12", refX: "15", refY: "6",
    markerWidth: "16", markerHeight: "12", orient: "auto-start-reverse",
  });
  triangleBar.append(
    element("path", { d: "M 4.5 0.5 L 15.5 6 L 4.5 11.5 z", class: "arrow-hollow" }),
    element("path", { d: "M 1.5 1 L 1.5 11", class: "arrow-line" }),
  );
  // A diamond sits at the edge's start, pointing along it: orient="auto" keeps
  // its x axis on the line's direction and refX="0" puts its near corner on the node.
  const diamondFilled = element("marker", {
    id: "diamond-filled", viewBox: "0 0 14 8", refX: "0", refY: "4",
    markerWidth: "14", markerHeight: "8", orient: "auto",
  });
  diamondFilled.append(element("path", { d: "M 0 4 L 7 0 L 14 4 L 7 8 z", class: "arrow-fill" }));
  const diamondHollow = element("marker", {
    id: "diamond-hollow", viewBox: "0 0 14 8", refX: "0", refY: "4",
    markerWidth: "14", markerHeight: "8", orient: "auto",
  });
  diamondHollow.append(element("path", { d: "M 0.5 4 L 7 0.5 L 13.5 4 L 7 7.5 z", class: "arrow-hollow" }));
  const circlePlus = element("marker", {
    id: "circle-plus", viewBox: "0 0 12 12", refX: "0", refY: "6",
    markerWidth: "12", markerHeight: "12", orient: "auto",
  });
  circlePlus.append(
    element("circle", { cx: "6", cy: "6", r: "5", class: "arrow-hollow" }),
    element("path", { d: "M 1 6 L 11 6 M 6 1 L 6 11", class: "arrow-line" }),
  );
  // A reference subsetting's hollow triangle, with the notation's four dots behind its base.
  const triangleFourDots = element("marker", {
    id: "triangle-four-dots", viewBox: "0 0 20 12", refX: "19", refY: "6",
    markerWidth: "20", markerHeight: "12", orient: "auto-start-reverse",
  });
  triangleFourDots.append(element("path", { d: "M 8.5 0.5 L 19.5 6 L 8.5 11.5 z", class: "arrow-hollow" }));
  for (const [cx, cy] of [[2, 4], [6, 4], [2, 8], [6, 8]]) {
    triangleFourDots.append(element("circle", { cx: String(cx), cy: String(cy), r: "1.2", class: "arrow-fill" }));
  }
  // A portion's three-quarter circle at the occurrence end, its missing quarter
  // facing along the line, and a membership's hollow circle at the namespace end.
  const portion = element("marker", {
    id: "portion", viewBox: "0 0 12 12", refX: "6", refY: "6",
    markerWidth: "12", markerHeight: "12", orient: "auto",
  });
  portion.append(element("path", { d: "M 6 6 L 10 2 A 5.66 5.66 0 1 0 10 10 z", class: "arrow-fill" }));
  const circleHollow = element("marker", {
    id: "circle-hollow", viewBox: "0 0 12 12", refX: "0", refY: "6",
    markerWidth: "12", markerHeight: "12", orient: "auto",
  });
  circleHollow.append(element("circle", { cx: "6", cy: "6", r: "5", class: "arrow-hollow" }));
  defs.append(filled, open, triangle, triangleDots, triangleBar, diamondFilled, diamondHollow, circlePlus, triangleFourDots, portion, circleHollow);
  return defs;
}

// drawNode appends a node's group to parent: its shape, its label, then its children
// so they draw over it; a port pinned on its owner's border is drawn as that pin. The group
// is marked movable when a Layout can name the node, and included when the panel rather
// than the view drew the node. A node clipped by its owner's stated size is not drawn.
function drawNode(parent: SVGElement, entry: PlacedNode, layout: CanvasLayout): void {
  if (!entry.clipped) {
    parent.append(nodeGroup(entry, layout));
  }
  for (const child of entry.children) {
    drawNode(parent, child, layout);
  }
}

// nodeGroup is a node's own drawing: its shape and label, or the pin it is drawn as.
function nodeGroup(entry: PlacedNode, layout: CanvasLayout): SVGGElement {
  const group = element("g", {
    class: `opensysml-node${movable(layout, entry) ? " movable" : ""}${entry.node.included ? " included" : ""}`,
    "data-opensysml-id": entry.node.id,
    "data-kind": entry.node.kind,
  });
  if (entry.snapped && entry.parent) {
    group.append(...pinGraphic(entry.parent.box, entry.snapped, entry.parent));
    return group;
  }
  const { box } = entry;
  if (entry.lifeline !== undefined) {
    group.append(element("line", {
      x1: String(box.x + box.width / 2), y1: String(box.y + box.height),
      x2: String(box.x + box.width / 2), y2: String(entry.lifeline), class: "lifeline",
    }));
    // A port on the lifeline's border has a lifeline of its own for the messages at it.
    for (const port of entry.ports) {
      const center = portCenter(box, port);
      group.append(element("line", {
        x1: String(center.x), y1: String(center.y + PORT_SIZE / 2),
        x2: String(center.x), y2: String(entry.lifeline), class: "lifeline",
      }));
    }
  }
  group.append(shape(entry));
  if (DOT_KINDS.has(entry.node.kind) && entry.node.name !== "") {
    // The n-ary dot's name stands beside it, as the notation's cdot-label.
    const text = element("text", { x: String(box.x + box.width + LABEL_PAD_X), y: String(box.y + box.height / 2 + FONT_SIZE / 3), class: "label head" });
    text.textContent = entry.node.name;
    group.append(text);
  }
  if (entry.node.arrow !== undefined) {
    group.append(itemArrow(entry));
  }
  const mark = entry.shape === "box" ? nodeMark(entry.node.kind) : "";
  if (mark !== "") {
    group.append(markGraphic(box, mark));
  }
  // A proxy on a lifeline is labelled beside its point (§8.2.3.9 proxy-label).
  const proxy = entry.parent?.lifeline !== undefined;
  if (entry.lines.length > 0) {
    const placement = proxyLabelPlacement(entry);
    const glyphWidth = entry.shape === "actor" ? ACTOR_GLYPH.width + LABEL_PAD_X : 0;
    const labelX = proxy ? placement.x : box.x + LABEL_PAD_X + glyphWidth;
    const text = element("text", { x: String(labelX), y: String(proxy ? placement.y : box.y + LABEL_PAD_Y), class: "label" });
    entry.lines.forEach((line, i) => {
      let dy = 0;
      if (!proxy) {
        dy = i === 0 ? LINE_HEIGHT * 0.8 : LINE_HEIGHT;
      }
      const span = element("tspan", {
        x: String(labelX),
        dy: String(dy),
        class: labelLineClass(entry.lines, i),
      });
      span.textContent = line;
      text.append(span);
    });
    group.append(text);
  }
  for (const port of entry.ports) {
    group.append(drawPort(box, port, entry));
  }
  if (entry.collapsed) {
    const mark = element("text", { x: String(box.x + box.width - LABEL_PAD_X), y: String(box.y + LABEL_PAD_Y + LINE_HEIGHT * 0.8), class: "collapsed", "text-anchor": "end" });
    mark.textContent = "+";
    group.append(mark);
  }
  return group;
}

function drawPort(box: PlacedNode["box"], port: PlacedPort, entry: PlacedNode): SVGGElement {
  const group = element("g", { class: "port", "data-port": port.port.id }) as SVGGElement;
  group.append(...pinGraphic(box, port, entry));
  return group;
}

// pinGraphic is a pin on entry's box: its name as a title, its square on the border and its label beside it.
function pinGraphic(box: PlacedNode["box"], port: PlacedPort, entry: PlacedNode): SVGElement[] {
  const square = portBox(box, port);
  const label = portLabelPlacement(box, port);
  const title = element("title", {});
  title.textContent = port.port.type ? `${portName(port.port)} : ${port.port.type}` : portName(port.port);
  const classes = ["port-shape"];
  if (entry.shape === "box") {
    classes.push(boxClass(entry.node.kind));
    if (entry.children.length > 0) {
      classes.push("container");
    }
  } else {
    classes.push("filled");
  }
  const rect = element("rect", {
    x: String(square.x),
    y: String(square.y),
    width: String(PORT_SIZE),
    height: String(PORT_SIZE),
    class: classes.join(" "),
  });
  if (port.port.direction) {
    rect.setAttribute("rx", String(PIN_CORNER));
  }
  if (entry.node.fill !== undefined) {
    rect.style.setProperty("--node-fill", entry.node.fill);
  }
  if (entry.node.border !== undefined) {
    rect.style.setProperty("--node-border", entry.node.border);
  }
  const text = element("text", {
    x: String(label.x),
    y: String(label.y),
    "text-anchor": label.anchor,
    class: "port-label",
  });
  text.textContent = portName(port.port);
  const arrow = pinArrow(port.port.direction, port.side);
  if (arrow === "") {
    return [title, rect, text];
  }
  const glyph = element("text", {
    x: String(square.x + PORT_SIZE / 2),
    y: String(square.y + PORT_SIZE * 0.8),
    "text-anchor": "middle",
    class: "pin-arrow",
  });
  glyph.textContent = arrow;
  return [title, rect, glyph, text];
}

// PIN_CORNER rounds a pin's corners, as the notation's parameter pins are drawn.
const PIN_CORNER = 2;

// MARK_WIDTH and MARK_HEIGHT size the figure in a node's top-left corner.
const MARK_WIDTH = 12;
const MARK_HEIGHT = 9;

// markGraphic is the small filled figure in a box's top-left corner: the send
// action's pentagon pointing out of the node, the accept action's notched flag.
function markGraphic(box: PlacedNode["box"], mark: "send" | "accept"): SVGElement {
  const x = box.x + 4;
  const y = box.y + 4;
  const w = MARK_WIDTH;
  const h = MARK_HEIGHT;
  const points = mark === "send"
    ? `${x},${y} ${x + w * 0.7},${y} ${x + w},${y + h / 2} ${x + w * 0.7},${y + h} ${x},${y + h}`
    : `${x},${y} ${x + w},${y} ${x + w},${y + h} ${x},${y + h} ${x + w * 0.3},${y + h / 2}`;
  return element("polygon", { points, class: `shape filled mark ${mark}` });
}

// shape is the outline a node is drawn with: a box for an element, square-cornered
// for a definition; a symbol for a control node. Each colour a palette gave the node
// rides along as a custom property, for the looks that draw them.
function shape(entry: PlacedNode): SVGElement {
  const outline = outlineOf(entry);
  const { fill, border } = entry.node;
  if (fill !== undefined) {
    outline.style.setProperty("--node-fill", fill);
  }
  if (border !== undefined) {
    outline.style.setProperty("--node-border", border);
  }
  const lineWidth = entry.node.style?.lineWidth;
  if (lineWidth !== undefined && lineWidth > 0) {
    // A symbol drawn as a group has its strokes on its parts, which the stylesheet sets one by one.
    for (const stroked of outline.tagName === "g" ? outline.querySelectorAll<SVGElement>(".shape") : [outline]) {
      stroked.style.setProperty("stroke-width", `${lineWidth}px`);
    }
  }
  return outline;
}

function outlineOf(entry: PlacedNode): SVGElement {
  const { x, y, width, height } = entry.box;
  const cx = x + width / 2;
  const cy = y + height / 2;
  switch (entry.shape) {
    case "point":
      return element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2), class: "shape filled" });
    case "circle":
      return element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2), class: "shape filled" });
    case "ring": {
      const group = element("g", { class: "shape" });
      group.append(
        element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2), class: "shape" }),
        element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2 - 5), class: "shape filled" }),
      );
      return group;
    }
    case "cross": {
      // The terminate node: a circle crossed by an X (§8.2.3.17 terminate-node).
      const group = element("g", { class: "shape" });
      const arm = width / 2 / Math.SQRT2;
      group.append(
        element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2), class: "shape" }),
        element("line", { x1: String(cx - arm), y1: String(cy - arm), x2: String(cx + arm), y2: String(cy + arm), class: "shape" }),
        element("line", { x1: String(cx - arm), y1: String(cy + arm), x2: String(cx + arm), y2: String(cy - arm), class: "shape" }),
      );
      return group;
    }
    case "stadium":
      return element("rect", {
        x: String(x), y: String(y), width: String(width), height: String(height),
        rx: String(height / 2), class: "shape stadium",
      });
    case "actor": {
      // The UML actor stick figure, drawn beside its name (§8.2.3.10).
      const gx = x + LABEL_PAD_X + ACTOR_GLYPH.width / 2;
      const gy = y + (height - ACTOR_GLYPH.height) / 2;
      const group = element("g", { class: "shape actor" });
      group.append(
        element("circle", { cx: String(gx), cy: String(gy + 4), r: "4", class: "shape" }),
        element("line", { x1: String(gx), y1: String(gy + 8), x2: String(gx), y2: String(gy + 17), class: "shape" }),
        element("line", { x1: String(gx - 6), y1: String(gy + 12), x2: String(gx + 6), y2: String(gy + 12), class: "shape" }),
        element("line", { x1: String(gx), y1: String(gy + 17), x2: String(gx - 5), y2: String(gy + ACTOR_GLYPH.height), class: "shape" }),
        element("line", { x1: String(gx), y1: String(gy + 17), x2: String(gx + 5), y2: String(gy + ACTOR_GLYPH.height), class: "shape" }),
      );
      return group;
    }
    case "diamond":
      return element("polygon", {
        points: `${cx},${y} ${x + width},${cy} ${cx},${y + height} ${x},${cy}`,
        class: "shape",
      });
    case "bar":
      return element("rect", { x: String(x), y: String(y), width: String(width), height: String(height), class: "shape filled" });
    case "history": {
      const group = element("g", { class: "shape" });
      const letter = element("text", { x: String(cx), y: String(cy + FONT_SIZE / 3), "text-anchor": "middle", class: "label head" });
      letter.textContent = entry.node.kind === "deep history" ? "H*" : "H";
      group.append(element("circle", { cx: String(cx), cy: String(cy), r: String(width / 2), class: "shape" }), letter);
      return group;
    }
    case "box": {
      const classes = ["shape", entry.node.arrow !== undefined ? "item" : boxClass(entry.node.kind)];
      if (entry.children.length > 0) {
        classes.push("container");
      }
      const attrs: Record<string, string> = {
        x: String(x), y: String(y), width: String(width), height: String(height),
        class: classes.join(" "),
      };
      if (classes[1] !== "definition" && classes[1] !== "section") {
        attrs.rx = String(CORNER);
      }
      return element("rect", attrs);
    }
  }
}

// boxClass is what a box is drawn as, the way the PlantUML form stereotypes it; the
// looks pick corner and border by it, a definition alone square in every look.
function boxClass(kind: string): "package" | "definition" | "region" | "section" | "usage" {
  if (kind.split(" ").includes("package")) {
    return "package";
  }
  if (kind === "region" || kind === "swimlane") {
    return "region";
  }
  if (SECTION_KINDS.has(kind)) {
    return "section";
  }
  if (kind.endsWith(" def") || CLASSIFIER_KINDS.has(kind)) {
    return "definition";
  }
  return "usage";
}

// itemArrow is the arrow under an item box's text (§8.2.3.16): a filled head for a flow, an open
// one for a message, pointing right toward the connection line's second end or left toward its first.
function itemArrow(entry: PlacedNode): SVGElement {
  const { x, y, width, height } = entry.box;
  const inset = LABEL_PAD_X + 2;
  const baseline = y + height - LABEL_PAD_Y - LINE_HEIGHT / 2;
  const [x1, x2] = entry.node.arrow === "left" ? [x + width - inset, x + inset] : [x + inset, x + width - inset];
  const marker = entry.node.kind === "message" ? "url(#arrow-open)" : "url(#arrow)";
  return element("line", { x1: String(x1), y1: String(baseline), x2: String(x2), y2: String(baseline), class: "arrow-line item-arrow", "marker-end": marker });
}

// drawEdge is an edge's polyline with the arrowhead its kind takes and its label
// at the midpoint. A specialization or typing points its hollow triangle at the
// general end; a composition or reference wears its diamond at the owner end,
// where the edge starts, and no arrowhead at the part it leads to. A kind of
// more than one word is classed with hyphens (`succession-flow`).
function drawEdge(edge: PlacedEdge): SVGGElement {
  const group = element("g", { class: `opensysml-edge ${edge.edge.kind.replaceAll(" ", "-")}`, "data-edge": String(edge.index) });
  const attrs: Record<string, string> = { points: polyline(edge.points), class: "line" };
  switch (edge.edge.kind) {
    case "flow":
    case "succession flow":
      attrs["marker-end"] = "url(#arrow)";
      break;
    case "require":
    case "assume":
    case "assert":
    case "frame":
    case "event":
    case "expose":
    case "message":
      attrs["marker-end"] = "url(#arrow-open)";
      break;
    case "reference subsetting":
      attrs["marker-end"] = "url(#triangle-four-dots)";
      break;
    case "portion":
      attrs["marker-start"] = "url(#portion)";
      break;
    case "unowned membership":
      attrs["marker-start"] = "url(#circle-hollow)";
      break;
    case "connection":
    case "binding":
    case "association":
    case "anchor":
    case "dependency client":
      break;
    case "specialization":
    case "subsetting":
      attrs["marker-end"] = "url(#triangle-hollow)";
      break;
    case "typing":
      attrs["marker-end"] = "url(#triangle-dots)";
      break;
    case "redefinition":
      attrs["marker-end"] = "url(#triangle-bar)";
      break;
    case "composition":
      attrs["marker-start"] = "url(#diamond-filled)";
      break;
    case "reference":
      attrs["marker-start"] = "url(#diamond-hollow)";
      break;
    case "containment":
      attrs["marker-start"] = "url(#circle-plus)";
      break;
    default:
      attrs["marker-end"] = "url(#arrow-open)";
  }
  const line = element("polyline", attrs);
  const lineWidth = edge.edge.style?.lineWidth;
  if (lineWidth !== undefined && lineWidth > 0) {
    line.style.setProperty("stroke-width", `${lineWidth}px`);
  }
  group.append(line);
  if (edge.edge.label !== "") {
    const text = element("text", {
      x: String(edge.label.x), y: String(edge.label.y - EDGE_LABEL_RISE), "text-anchor": "middle", class: "edge-label",
    });
    text.textContent = edge.edge.label;
    group.append(text);
  }
  return group;
}

// drawHandles are the handles a steerable edge is edited by: one on each waypoint
// to drag it, and one on the middle of each segment that a drag grows a waypoint from.
function drawHandles(edge: PlacedEdge): SVGGElement {
  const group = element("g", { class: "edge-handles", "data-edge": String(edge.index) });
  for (let i = 1; i < edge.points.length; i++) {
    const a = edge.points[i - 1];
    const b = edge.points[i];
    group.append(element("circle", {
      cx: String((a.x + b.x) / 2), cy: String((a.y + b.y) / 2), r: String(SEGMENT_RADIUS),
      class: "segment", "data-edge": String(edge.index), "data-segment": String(i - 1),
    }));
  }
  edge.route.forEach((point, i) => {
    group.append(element("circle", {
      cx: String(point.x), cy: String(point.y), r: String(WAYPOINT_RADIUS),
      class: "waypoint", "data-edge": String(edge.index), "data-point": String(i),
    }));
  });
  return group;
}

function polyline(points: RenderPoint[]): string {
  return points.map((p) => `${p.x},${p.y}`).join(" ");
}

/**
 * drawFrame is the view frame round the canvas: the frame rectangle, the name compartment
 * `«view» name : type` as the tab at its top-left corner, and the info compartments at the
 * other corners: exposes top right, filters bottom left, the view's annotations bottom right.
 */
function drawFrame(layout: CanvasLayout): SVGGElement {
  const frame = layout.frame!;
  const boxes = frameBoxes(frame);
  const group = element("g", { class: "opensysml-frame" });
  const { x, y } = layout.origin;
  const pad = FRAME_PAD;
  group.append(
    element("rect", { x: String(x), y: String(y), width: String(layout.width), height: String(layout.height), fill: "none", stroke: "currentColor", "stroke-width": "0.5" }),
  );
  const tabWidth = Math.min(layout.width, boxes.tab.width);
  const tabHeight = boxes.tab.height;
  const tab = element("path", {
    d: `M${x} ${y + tabHeight} V${y} H${x + tabWidth} V${y + tabHeight - pad} L${x + tabWidth - pad} ${y + tabHeight} Z`,
    fill: "none",
    stroke: "currentColor",
    "stroke-width": "0.5",
  });
  const label = element("text", { x: String(x + pad), y: String(y + pad + FONT_SIZE), class: "frame-name" });
  const keyword = element("tspan", { class: "keyword", "font-style": "italic", "font-size": String(FONT_SIZE - 3) });
  keyword.textContent = "«view» ";
  const bold = element("tspan", { "font-weight": "bold" });
  bold.textContent = boxes.name;
  label.append(keyword, bold);
  group.append(tab, label);
  const compartments: Array<[string[] | undefined, { width: number; height: number }, "tr" | "bl" | "br"]> = [
    [frame.exposes, boxes.exposes, "tr"],
    [frame.filters, boxes.filters, "bl"],
    [frame.annotations, boxes.annotations, "br"],
  ];
  for (const [lines, { width, height }, corner] of compartments) {
    if (!lines || lines.length === 0) {
      continue;
    }
    const left = corner === "bl" ? x : x + layout.width - width;
    const top = corner === "tr" ? y : y + layout.height - height;
    const text = element("text", { x: String(left + pad), y: String(top + pad + FONT_SIZE - 3), class: `frame-${corner}`, "font-size": String(FONT_SIZE - 3) });
    lines.forEach((content, i) => {
      const span = element("tspan", { x: String(left + pad), dy: i === 0 ? "0" : String(FRAME_LINE) });
      span.textContent = content;
      text.append(span);
    });
    group.append(text);
  }
  return group;
}

function element<K extends keyof SVGElementTagNameMap>(tag: K, attrs: Record<string, string>): SVGElementTagNameMap[K] {
  const out = document.createElementNS(SVG, tag);
  for (const [name, value] of Object.entries(attrs)) {
    out.setAttribute(name, value);
  }
  return out;
}
