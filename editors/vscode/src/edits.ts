// How a diagram action becomes an opensysml/applyModelEdit request: owner,
// endpoint spelling, the version it is pinned to and refusal wording. No VS
// Code here, so it is unit-tested.
import {
  admits,
  type ApplyModelEditParams,
  declaredHere,
  type EdgePlacement,
  type EditPalette,
  isFeature,
  type ModelEditOperation,
  type ModelEditRefusal,
  type NodePlacement,
  type RenderEdge,
  type RenderNode,
  type RenderOrigin,
  type RenderOwner,
  type RenderRow,
  SWIMLANE_KIND,
  type WorkspaceEdit,
} from "./protocol";

/**
 * Rendering is the diagram an action is taken on: its nodes and edges, the view
 * they were drawn for (empty for a pseudo-view), the palette saying what may be
 * added and edited, and the document version they draw.
 */
export interface Rendering {
  nodes: RenderNode[];
  edges?: RenderEdge[];
  view?: string;
  /** The pseudo-view rendered (`#<kind>` or `#<kind>:<fqn>`), when the rendering is of no declared view. */
  pseudoView?: string;
  version: number;
  palette?: EditPalette;
  /** The element rows of a table-kind rendering; absent for a drawn kind. */
  rows?: RenderRow[];
}

/**
 * placementOperations turns where a gesture left nodes and edges into the layout
 * and route operations of one edit: a Layout in the view's body for a rendering
 * of a declared view, inline on the element for a pseudo-view — for an inherited
 * member drawn for the owner inheriting it, in that owner's body. An element no
 * qualified name reaches is targeted by its declaration, in the document its
 * origin names, and placed inline, since a view body cannot name it. The server
 * writes each annotation into the document that declares what holds it, this
 * one or another of the workspace. Undefined when something placed no workspace
 * document declares, since no annotation can reach it.
 */
export function placementOperations(
  rendering: Rendering,
  nodes: NodePlacement[],
  edges: EdgePlacement[],
): ModelEditOperation[] | undefined {
  const view = rendering.view || undefined;
  const operations: ModelEditOperation[] = [];
  for (const placement of nodes) {
    const node = rendering.nodes.find((candidate) => candidate.id === placement.id);
    if (node?.fqn && node.placedAs) {
      operations.push({ kind: "setLayout", target: node.placedAs.target, ...declaredIn(node.placedAs), view, layout: placement.layout });
    } else if (node?.fqn) {
      operations.push({ kind: "setLayout", target: node.fqn, ...declaredIn(node), view, ...laneHolder(rendering, node), layout: placement.layout });
    } else if (node?.declaration) {
      operations.push({ kind: "setLayout", declaration: node.declaration, ...declaredIn(node), ...laneHolder(rendering, node), layout: placement.layout });
    } else {
      return undefined;
    }
  }
  for (const placement of edges) {
    const edge = rendering.edges?.[placement.index];
    if (edge?.fqn && edge.placedAs) {
      operations.push({ kind: "setRoute", target: edge.placedAs.target, ...declaredIn(edge.placedAs), view, route: placement.route });
    } else if (edge?.fqn) {
      operations.push({ kind: "setRoute", target: edge.fqn, ...declaredIn(edge), view, route: placement.route });
    } else if (edge?.declaration) {
      operations.push({ kind: "setRoute", declaration: edge.declaration, ...declaredIn(edge), route: placement.route });
    } else {
      return undefined;
    }
  }
  return operations;
}

/** laneHolder names, for a pseudo-view, that rendering, and for a swimlane the nodes it is drawn in, outermost first and a node with no name by an empty one: a performer may have several lanes in a rendering, and the server places the one its Layout is about only when the edit names that lane's nodes. */
function laneHolder(rendering: Rendering, node: RenderNode): { within?: string[]; rendering?: string } {
  const drawnIn = !rendering.view && rendering.pseudoView ? { rendering: rendering.pseudoView } : {};
  if (node.kind !== SWIMLANE_KIND) {
    return drawnIn;
  }
  const within = ancestors(node, rendering.nodes).map((holder) => holder.fqn ?? "").reverse();
  return within.length > 0 ? { ...drawnIn, within } : drawnIn;
}

/** declaredIn names the document declaring a node or edge, and the digest of its text as rendered, when the rendering located it: the server places the target in that text or answers stale. */
function declaredIn(element: { origin?: RenderOrigin }): { declaredIn?: string; digest?: string } {
  return element.origin ? { declaredIn: element.origin.uri, digest: element.origin.digest } : {};
}

/** A node's ancestors, nearest first, ending at a root. */
export function ancestors(node: RenderNode, nodes: RenderNode[]): RenderNode[] {
  const byID = new Map(nodes.map((candidate) => [candidate.id, candidate]));
  const out: RenderNode[] = [];
  const seen = new Set<string>([node.id]);
  for (let parent = node.parent; parent && !seen.has(parent); parent = byID.get(parent)?.parent) {
    seen.add(parent);
    const found = byID.get(parent);
    if (!found) {
      break;
    }
    out.push(found);
  }
  return out;
}

/** ownerOf is the node's own declaration, else its nearest ancestor the document declares. */
export function ownerOf(node: RenderNode | undefined, nodes: RenderNode[]): RenderNode | undefined {
  if (!node) {
    return undefined;
  }
  return [node, ...ancestors(node, nodes)].find(declaredHere);
}

/** rootOwner is the rendering's one declared root, or nothing when there are several. */
export function rootOwner(nodes: RenderNode[]): RenderNode | undefined {
  const roots = nodes.filter((node) => !node.parent && declaredHere(node));
  return roots.length === 1 ? roots[0] : undefined;
}

/** DOCUMENT_ROOT stands for the document itself, which owns its top-level declarations; an edit names it by the empty owner. */
export const DOCUMENT_ROOT: RenderOwner = { fqn: "", feature: false };

/** ownersOf: the namespaces declaring node, nearest first, the document last; undefined for a node the document does not declare. */
export function ownersOf(node: RenderNode): RenderOwner[] | undefined {
  return declaredHere(node) ? [...(node.owners ?? []), DOCUMENT_ROOT] : undefined;
}

/** Destination is a namespace a move may put a node into: a drawn node, or the document itself, which no node draws. */
export interface Destination {
  fqn: string;
  node?: RenderNode;
}

/**
 * moveDestinations lists where node may be moved, in drawing order with the document last:
 * every declared node that admits its notation, but itself, what it declares and its present
 * owner; the document when it admits the notation and does not already own the node.
 */
export function moveDestinations(node: RenderNode, rendering: Rendering): Destination[] {
  if (!declaredHere(node) || node.notation === undefined) {
    return [];
  }
  const notation = node.notation;
  const owner = node.owners?.[0] ?? DOCUMENT_ROOT;
  const offered = new Set<string>([node.fqn, owner.fqn]);
  const out: Destination[] = [];
  for (const candidate of rendering.nodes) {
    if (!declaredHere(candidate) || offered.has(candidate.fqn) || !admits(rendering.palette, notation, candidate)) {
      continue;
    }
    if (
      candidate.owners?.some((owner) => owner.fqn === node.fqn) ||
      ancestors(candidate, rendering.nodes).includes(node)
    ) {
      continue;
    }
    offered.add(candidate.fqn);
    out.push({ fqn: candidate.fqn, node: candidate });
  }
  if (!offered.has(DOCUMENT_ROOT.fqn) && rendering.palette?.owners?.[notation] === undefined) {
    out.push({ fqn: DOCUMENT_ROOT.fqn });
  }
  return out;
}

/** moveOperation is the one operation that puts node into the namespace owner names; "" is the document. */
export function moveOperation(node: RenderNode, owner: string): ModelEditOperation | undefined {
  return declaredHere(node) ? { kind: "move", target: node.fqn, owner } : undefined;
}

// reparentOperations is a drop on another node as one edit: the drag's placements, then the
// move into the target; undefined unless Move to… would offer that target.
export function reparentOperations(
  rendering: Rendering,
  id: string,
  into: string,
  nodes: NodePlacement[],
  edges: EdgePlacement[],
): ModelEditOperation[] | undefined {
  const node = rendering.nodes.find((candidate) => candidate.id === id);
  const owner = rendering.nodes.find((candidate) => candidate.id === into);
  if (!node || owner?.fqn === undefined || !moveDestinations(node, rendering).some((destination) => destination.node === owner)) {
    return undefined;
  }
  const placed = placementOperations(rendering, nodes, edges);
  const move = moveOperation(node, owner.fqn);
  return placed && move ? [...placed, move] : undefined;
}

/** nameSegments splits a qualified name at `::` outside quotes: `'P::Q'::x` is two segments. */
export function nameSegments(text: string): string[] {
  const out: string[] = [];
  let start = 0;
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted && c === "\\") {
      i++;
    } else if (c === "'") {
      quoted = !quoted;
    } else if (!quoted && text.startsWith("::", i)) {
      out.push(text.slice(start, i));
      start = i + 2;
      i++;
    }
  }
  out.push(text.slice(start));
  return out;
}

/** UsageStep is an owner on the way to a node as the drawing shows it; reached marks one the document does not declare there. */
interface UsageStep extends RenderOwner {
  reached?: boolean;
}

/** drawnParent is the node a node is drawn under. */
function drawnParent(node: RenderNode, nodes: RenderNode[]): RenderNode | undefined {
  return node.parent === undefined ? undefined : nodes.find((candidate) => candidate.id === node.parent);
}

/** reachedByUsage reports a node drawn at or below an inherited one: the drawing reaches it through a usage, not where it is declared. */
function reachedByUsage(node: RenderNode, nodes: RenderNode[]): boolean {
  if (node.inherited) {
    return true;
  }
  const holder = drawnParent(node, nodes);
  return holder !== undefined && holder.fqn === node.owners?.[0]?.fqn && reachedByUsage(holder, nodes);
}

/**
 * usageOwners is ownersOf as the drawing shows the node: one drawn at or below an owner that
 * inherits it (`^out` under `a : Tank`) is reached through that owner, not through the type
 * declaring it. An owner so reached (`^core` under `a`, and what `core` declares below it) is
 * named below the owner it is drawn under (`…::a::core`), so that the same feature reached
 * through two usages is two owners.
 */
function usageOwners(node: RenderNode, nodes: RenderNode[]): UsageStep[] | undefined {
  if (!reachedByUsage(node, nodes)) {
    return ownersOf(node);
  }
  const holder = drawnParent(node, nodes);
  const above = holder && usageOwners(holder, nodes);
  if (!holder || !declaredHere(holder) || !above) {
    return undefined;
  }
  const step: UsageStep = reachedByUsage(holder, nodes)
    ? {
        fqn: `${above[0].fqn}::${localName(holder.fqn)}`,
        feature: isFeature(holder),
        visibility: holder.visibility,
        reached: true,
      }
    : {
        fqn: holder.fqn,
        feature: isFeature(holder),
        visibility: holder.visibility,
      };
  return [step, ...above];
}

/**
 * connectionOwner is the nearest namespace the document declares that both nodes are reached
 * from, drawn or not, down to the document itself; undefined when either is not declared in the
 * document.
 */
export function connectionOwner(from: RenderNode, to: RenderNode, nodes: RenderNode[]): RenderOwner | undefined {
  const fromOwners = usageOwners(from, nodes);
  const toOwners = usageOwners(to, nodes);
  if (!fromOwners || !toOwners) {
    return undefined;
  }
  const shared = new Set(toOwners.map((owner) => owner.fqn));
  const owner = fromOwners.find((step) => !step.reached && shared.has(step.fqn));
  return owner && { fqn: owner.fqn, feature: owner.feature };
}

/** describeOwner names an owner for a message: its qualified name, or the document for DOCUMENT_ROOT. */
export function describeOwner(owner: RenderOwner): string {
  return owner.fqn === "" ? "the document" : owner.fqn;
}

/** localName is the last name of a qualified one, as the notation spells it: `'fuel::out'` of `'x::y'::'fuel::out'`. */
function localName(fqn: string): string {
  const segments = nameSegments(fqn);
  return segments.at(-1) as string;
}

/**
 * endpointPath spells a node from owner's scope, chaining through a feature by `.` and
 * into any other namespace by `::` (`tank.fuelOut`; from the document, `Car::tank.fuelOut`);
 * undefined for the owner itself, for a node outside it, and for a path the notation would not
 * resolve: one chaining to a private or protected name, or starting at a private one the owner
 * only inherits.
 */
export function endpointPath(node: RenderNode, owner: RenderOwner, nodes: RenderNode[]): string | undefined {
  const owners = usageOwners(node, nodes);
  const below = owners?.findIndex((step) => step.fqn === owner.fqn) ?? -1;
  if (!owners || below < 0 || !declaredHere(node)) {
    return undefined;
  }
  const steps: UsageStep[] = [
    {
      fqn: node.fqn,
      feature: false,
      visibility: node.visibility,
      reached: reachedByUsage(node, nodes),
    },
    ...owners.slice(0, below),
  ].reverse();
  if (
    steps.some((step, i) =>
      i > 0
        ? step.visibility !== undefined
        : step.reached && step.visibility === "private",
    )
  ) {
    return undefined;
  }
  const separatorBefore = (i: number): string => {
    if (i === 0) {
      return "";
    }
    return steps[i - 1].feature ? "." : "::";
  };
  return steps.map((step, i) => separatorBefore(i) + localName(step.fqn)).join("");
}

/**
 * addableKinds lists the member kinds the palette offers in owner, in the palette's order: every kind for a
 * node but those confined to other nodes, and for the document (no owner) every kind no body confines.
 */
export function addableKinds(palette: EditPalette | undefined, owner: RenderNode | undefined): string[] {
  return (palette?.members ?? []).filter((memberKind) =>
    owner ? admits(palette, memberKind, owner) : palette?.owners?.[memberKind] === undefined,
  );
}

/**
 * addOwners lists where a new member of a kind may be declared from a click on no node, likeliest
 * first: the rendering's one declared root when it admits the kind, the namespaces declaring the
 * roots that no node draws (a tree leaves out the package it is drawn from), every other declared
 * node that admits the kind, and the document. A kind the palette confines to some bodies goes
 * only into the nodes named, since admission is known of drawn nodes alone.
 */
export function addOwners(rendering: Rendering, memberKind: string): Destination[] {
  const confined = rendering.palette?.owners?.[memberKind] !== undefined;
  const drawn: Destination[] = [];
  const offered = new Set<string>();
  for (const node of rendering.nodes) {
    if (declaredHere(node) && !offered.has(node.fqn) && admits(rendering.palette, memberKind, node)) {
      offered.add(node.fqn);
      drawn.push({ fqn: node.fqn, node });
    }
  }
  if (confined) {
    return drawn;
  }
  const undrawn: Destination[] = [];
  for (const node of rendering.nodes) {
    if (node.parent || !declaredHere(node)) {
      continue;
    }
    for (const owner of node.owners ?? []) {
      if (!offered.has(owner.fqn)) {
        offered.add(owner.fqn);
        undrawn.push({ fqn: owner.fqn });
      }
    }
  }
  const root = rootOwner(rendering.nodes);
  const first = drawn.filter((owner) => owner.node === root);
  const rest = drawn.filter((owner) => owner.node !== root);
  return [...first, ...undrawn, ...rest, { fqn: DOCUMENT_ROOT.fqn }];
}

/** defaultAddOwner is where a click on no node declares a member without asking: the one place that may hold it. */
export function defaultAddOwner(rendering: Rendering, memberKind: string): Destination | undefined {
  const owners = addOwners(rendering, memberKind);
  return owners.length === 1 ? owners[0] : undefined;
}

/** Declared is what the name box of a new member holds: its name, and a type when one follows a colon. */
export interface Declared {
  name: string;
  type?: string;
}

/**
 * parseDeclared reads `name` or `name : Type` as typed into the name box; the colon that parts them
 * is the first outside the name's quotes. A type is read only for a kind that takes one.
 */
export function parseDeclared(text: string, typed: boolean): Declared {
  const colon = typed ? typeColon(text) : -1;
  if (colon < 0) {
    return { name: text.trim() };
  }
  const type = text.slice(colon + 1).trim();
  return { name: text.slice(0, colon).trim(), type: type || undefined };
}

function typeColon(text: string): number {
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted && c === "\\") {
      i++;
    } else if (c === "'") {
      quoted = !quoted;
    } else if (!quoted && c === ":") {
      return i;
    }
  }
  return -1;
}

/** connectionTargets lists the nodes a connection from `from` may end at: each other feature the document declares that shares an owner both are spelled from. */
export function connectionTargets(from: RenderNode, nodes: RenderNode[]): RenderNode[] {
  return nodes.filter((to) => to !== from && isFeature(to) && connectionEnds(from, to, nodes) !== undefined);
}

/** connectionEnds is the owner a connection between two nodes is declared in and how it spells each end, or nothing when no owner reaches both. */
export function connectionEnds(from: RenderNode, to: RenderNode, nodes: RenderNode[]): { owner: RenderOwner; from: string; to: string } | undefined {
  const owner = connectionOwner(from, to, nodes);
  if (!owner) {
    return undefined;
  }
  const source = endpointPath(from, owner, nodes);
  const target = endpointPath(to, owner, nodes);
  return source && target ? { owner, from: source, to: target } : undefined;
}

/** What the user is told when an action names a rendering that has been replaced. */
export const REDRAWN_MESSAGE =
  "The diagram was redrawn after the action was offered on it; repeat the action on the diagram shown now.";

// offeredOn reports whether an action taken on drawing `offered` still names the panel's drawing
// `drawn`. Node ids are local to a drawing; zero is a restored drawing no render has numbered yet.
export function offeredOn(drawn: number, offered: number): boolean {
  return offered > 0 && offered === drawn;
}

// editParams pins the request to the version the operations were read from: a later
// version may spell the same names for other declarations, so it is that text or none.
export function editParams(uri: string, rendering: Rendering, operations: ModelEditOperation[]): ApplyModelEditParams {
  return { textDocument: { uri }, version: rendering.version, operations };
}

/** describeRefusal is the one-line message a refused request is reported with. */
export function describeRefusal(refused: ModelEditRefusal[]): string {
  return refused.map(describeOne).join("\n");
}

function describeOne(refusal: ModelEditRefusal): string {
  const parts = [refusal.message];
  for (const diagnostic of refusal.diagnostics ?? []) {
    parts.push(`${diagnostic.range.start.line + 1}:${diagnostic.range.start.character + 1}: ${diagnostic.message}`);
  }
  if (refusal.referring?.length) {
    parts.push(`Referenced by ${refusal.referring.join(", ")}.`);
  }
  return parts.join("\n");
}

/**
 * referrersByFile lists the declarations referring to a refused target, one per line: a
 * flat list when all are in the edited document, else grouped under the document each
 * is declared in, the edited document first. A server naming no documents is listed flat.
 */
export function referrersByFile(refused: ModelEditRefusal[], docURI: string): string[] {
  const referrers = refused.flatMap((refusal) => refusal.referrers ?? []);
  if (referrers.length === 0) {
    return refused.flatMap((refusal) => refusal.referring ?? []);
  }
  const byFile = new Map<string, string[]>([[docURI, []]]);
  for (const referrer of referrers) {
    const names = byFile.get(referrer.uri) ?? [];
    names.push(referrer.name);
    byFile.set(referrer.uri, names);
  }
  if (byFile.size === 1) {
    return byFile.get(docURI) ?? [];
  }
  const out: string[] = [];
  for (const [uri, names] of byFile) {
    if (names.length === 0) {
      continue;
    }
    out.push(uri === docURI ? "In this document:" : `In ${fileLabel(uri)}:`, ...names.map((name) => `  ${name}`));
  }
  return out;
}

/** fileLabel is the file name a URI ends in, as the user knows the document. */
export function fileLabel(uri: string): string {
  const query = uri.search(/[?#]/);
  const path = query < 0 ? uri : uri.slice(0, query);
  return decodeURIComponent(path.slice(path.lastIndexOf("/") + 1));
}

/** unopenedDocuments lists the documents an edit names that no buffer holds. */
export function unopenedDocuments(edit: WorkspaceEdit, versionOf: (uri: string) => number | undefined): string[] {
  return (edit.documentChanges ?? []).map((change) => change.textDocument.uri).filter((uri) => versionOf(uri) === undefined);
}

/**
 * staleDocuments lists the documents an edit was computed against a text of that the
 * client no longer holds: one pinned to a version the buffer has moved past, or one the
 * server read from disk (no version) that a buffer has been opened for since.
 */
export function staleDocuments(edit: WorkspaceEdit, versionOf: (uri: string) => number | undefined): string[] {
  const out: string[] = [];
  for (const change of edit.documentChanges ?? []) {
    const { uri, version } = change.textDocument;
    const held = versionOf(uri);
    if (held !== undefined && held !== version) {
      out.push(uri);
    }
  }
  return out;
}

/** describeStale is the one-line message an edit whose other documents moved on is reported with. */
export function describeStale(stale: string[]): string {
  return `${stale.map(fileLabel).join(", ")} changed while the edit was computed; it is not applied, so repeat the action.`;
}

/** Characters a backslash may escape in an unrestricted name (KerML §8.2.2). */
const ESCAPABLE = new Set(["b", "t", "n", "f", "r", '"', "'", "\\"]);

/**
 * validName says why a name cannot be declared, or nothing when it can. It
 * checks the token shape only; the server decides reserved words.
 */
export function validName(name: string): string | undefined {
  const text = name.trim();
  if (text === "") {
    return "A name is required.";
  }
  if (/^[A-Za-z_]\w*$/.test(text)) {
    return undefined;
  }
  if (!text.startsWith("'")) {
    return "A name is an identifier, or any text in single quotes.";
  }
  for (let i = 1; i < text.length; i++) {
    const c = text[i];
    if (c === "\\") {
      i++;
      if (i === text.length || !ESCAPABLE.has(text[i])) {
        return String.raw`A backslash in a quoted name escapes one of b t n f r " ' \.`;
      }
    } else if (c === "\n" || c === "\r") {
      break;
    } else if (c === "'") {
      if (i === 1) {
        return "A quoted name needs some text between the quotes.";
      }
      return i === text.length - 1
        ? undefined
        : String.raw`A quoted name ends at its closing quote; escape a quote inside as \'.`;
    }
  }
  return "A quoted name needs a closing quote on the same line.";
}
