// The hero's diagrams as OpenSysML itself draws them: the DOT form RenderView writes, the
// text `sysml -render -render-form dot` prints, laid out and drawn by Graphviz in the page.
import { Graphviz } from "@hpcc-js/wasm-graphviz";

const SVG_NS = "http://www.w3.org/2000/svg";

/** An edge of the rendering, as RenderView lists it. */
export interface GraphEdge {
  from: string;
  to: string;
}

/** A DOT rendering drawn: Graphviz's `g.graph`, its nodes and edges marked for the page. */
export interface GraphDrawing {
  /** The drawing, in Graphviz's points; the token and the assigned values are drawn inside it. */
  group: SVGGElement;
  width: number;
  height: number;
}

let loading: Promise<Graphviz> | undefined;

/** loadGraphviz starts Graphviz once; every scene's layouts share it. */
export function loadGraphviz(): Promise<Graphviz> {
  loading ??= Graphviz.load().catch((error: unknown) => {
    loading = undefined;
    throw error;
  });
  return loading;
}

/** layoutDot is the SVG Graphviz's `dot` engine draws of a DOT rendering. */
export async function layoutDot(dot: string): Promise<string> {
  return (await loadGraphviz()).dot(dot, "svg");
}

// endpoint is a node id as an edge's title names it, less the port and compass point.
function endpoint(name: string): string {
  const colon = name.indexOf(":");
  return colon < 0 ? name : name.slice(0, colon);
}

/** edgeEnds reads the ends of an edge from the title Graphviz gives its group: `n1->n2`, `n1:out->n2:in`. */
export function edgeEnds(title: string): GraphEdge | undefined {
  const arrow = title.indexOf("->");
  if (arrow < 0) {
    return undefined;
  }
  return { from: endpoint(title.slice(0, arrow)), to: endpoint(title.slice(arrow + 2)) };
}

/**
 * edgeIndices matches the edges Graphviz drew, by their titles in drawing order, to RenderView's:
 * each drawn edge takes the first not yet taken with its ends, so parallel edges keep their
 * order; -1 for one the rendering does not list.
 */
export function edgeIndices(titles: readonly string[], edges: readonly GraphEdge[]): number[] {
  const taken = new Set<number>();
  return titles.map((title) => {
    const ends = edgeEnds(title);
    const index = ends === undefined ? -1 : edges.findIndex((edge, i) => !taken.has(i) && edge.from === ends.from && edge.to === ends.to);
    if (index >= 0) {
      taken.add(index);
    }
    return index;
  });
}

function titleOf(group: Element): string {
  const title = group.querySelector(":scope > title");
  const text = title?.textContent ?? "";
  // The title is Graphviz's id for the element, which a browser would show as a tooltip.
  title?.remove();
  return text;
}

/**
 * graphDrawing marks Graphviz's SVG of a DOT rendering the way the page animates it: each node's
 * group carries the rendering's node id and its outline the class `shape`, each edge's group the
 * index RenderView lists it at and its path the class `line`.
 */
export function graphDrawing(svgText: string, edges: readonly GraphEdge[], doc: Document = document): GraphDrawing {
  const parsed = new DOMParser().parseFromString(svgText, "image/svg+xml");
  const source = parsed.documentElement;
  const graph = source.querySelector("g.graph");
  if (source.localName !== "svg" || graph === null) {
    throw new Error("Graphviz drew no graph");
  }
  const [, , width, height] = (source.getAttribute("viewBox") ?? "").split(/\s+/u).map(Number);
  if (!(width > 0) || !(height > 0)) {
    throw new Error("Graphviz drew a graph of no size");
  }
  const group = doc.importNode(graph, true) as unknown as SVGGElement;
  titleOf(group);
  for (const cluster of group.querySelectorAll<SVGGElement>(":scope > g.cluster")) {
    cluster.dataset.opensysmlId = titleOf(cluster).replace(/^cluster_/u, "");
    cluster.classList.add("opensysml-cluster");
  }
  for (const node of group.querySelectorAll<SVGGElement>(":scope > g.node")) {
    node.dataset.opensysmlId = titleOf(node);
    node.classList.add("opensysml-node");
    node.querySelector("polygon, ellipse, path")?.classList.add("shape");
  }
  const drawn = [...group.querySelectorAll<SVGGElement>(":scope > g.edge")];
  const indices = edgeIndices(drawn.map(titleOf), edges);
  drawn.forEach((edge, i) => {
    edge.classList.add("opensysml-edge");
    if (indices[i] >= 0) {
      edge.dataset.edge = String(indices[i]);
    }
    edge.querySelector("path")?.classList.add("line");
  });
  return { group, width, height };
}

/** emptyDrawing stands in until Graphviz has drawn the first rendering. */
export function emptyDrawing(doc: Document = document): GraphDrawing {
  return { group: doc.createElementNS(SVG_NS, "g"), width: 1, height: 1 };
}
