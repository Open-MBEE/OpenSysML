// A node's and the canvas's context menu's entries; the edits are offered only on a
// rendering the server sent a palette with, which is what makes it editable.
import { admits, declaredHere, isFeature, type EditAction, type EditPalette, type RenderNode } from "../protocol";

/** What a menu entry does when chosen. */
export type MenuCommand = EditAction | { kind: "reveal"; id: string } | { kind: "related"; id: string } | { kind: "hide"; id: string };

export interface MenuItem {
  label: string;
  command?: MenuCommand;
  /** Shown but not choosable: the entry says what the node cannot have done to it. */
  disabled?: boolean;
  /** A heading that names what the menu is for; not choosable. */
  heading?: boolean;
  separator?: boolean;
}

/** What the panel can do besides editing: `related` when the server answers what relates to a node. */
export interface MenuOptions {
  related?: boolean;
}

/**
 * nodeMenu: a located node is revealed; a named node on a server answering related elements has them shown, and is hidden
 * again when the request drew it (the view's own content cannot be hidden, so that entry is greyed); one the document
 * declares is also added to, connected, renamed, moved, deleted.
 */
export function nodeMenu(node: RenderNode, palette: EditPalette | undefined, options: MenuOptions = {}): MenuItem[] {
  const items: MenuItem[] = [{ label: node.name || node.kind, heading: true }];
  if (node.origin) {
    items.push({ label: "Go to declaration", command: { kind: "reveal", id: node.id } });
  }
  if (options.related && node.fqn) {
    items.push({ label: "", separator: true });
    items.push({ label: "Show related elements…", command: { kind: "related", id: node.id } });
    items.push({ label: "Hide from diagram", command: { kind: "hide", id: node.id }, disabled: node.included !== true });
  }
  if (declaredHere(node) && palette) {
    const adds = addItems(palette, node);
    if (adds.length > 0) {
      items.push({ label: "", separator: true }, ...adds);
    }
    if (isFeature(node) && (palette.connections ?? []).length > 0) {
      items.push({ label: "Connect to…", command: { kind: "addConnection", from: node.id } });
    }
    items.push({ label: "", separator: true }, { label: "Rename…", command: { kind: "rename", id: node.id } });
    if (node.notation) {
      items.push({ label: "Move to…", command: { kind: "move", id: node.id } });
    }
    items.push({ label: "Delete…", command: { kind: "delete", id: node.id } });
  }
  return items.length > 1 ? items : [];
}

/** MAX_COMMON is how many kinds a menu offers by name before the search entry. */
export const MAX_COMMON = 4;

// What is most often declared in a node of a kind, most common first; a kind the
// diagram's palette does not offer, or the node does not admit, is passed over.
const COMMON_IN: [(kind: string) => boolean, string[]][] = [
  [(kind) => /(^| )package$/.test(kind) || kind === "namespace", ["package", "part def", "part", "requirement", "class", "feature"]],
  [(kind) => /state( def)?$/.test(kind), ["state", "entry action", "do action", "exit action"]],
  [(kind) => /^(requirement|concern)/.test(kind), ["subject", "requirement", "attribute", "constraint"]],
  [(kind) => /(^| )(use case|case|analysis|verification)( def)?$/.test(kind), ["subject", "actor", "objective", "action"]],
  [(kind) => /action( def)?$/.test(kind) || /^(behavior|step|function)$/.test(kind), ["action", "item", "fork", "decide", "step", "feature"]],
  [(kind) => /^(port|interface)/.test(kind), ["attribute", "item", "port", "feature"]],
];

// What is most often declared in anything else: the structure of a part.
const COMMON_ELSEWHERE = ["part", "port", "attribute", "item", "action", "state", "feature", "step"];

// What a model is most often begun with, on a canvas whose click names no node.
const COMMON_ON_CANVAS = ["package", "part def", "part", "action def", "port", "item", "state", "action", "class", "feature"];

/**
 * commonMembers: the few kinds most often added to node — or to the canvas, without one — of
 * those the palette offers there, most common first.
 */
export function commonMembers(palette: EditPalette, node?: RenderNode): string[] {
  const offered = new Set(offeredMembers(palette, node));
  const ranked = node ? [...(COMMON_IN.find(([matches]) => matches(node.notation ?? node.kind))?.[1] ?? []), ...COMMON_ELSEWHERE] : COMMON_ON_CANVAS;
  return [...new Set(ranked)].filter((memberKind) => offered.has(memberKind)).slice(0, MAX_COMMON);
}

// offeredMembers: the palette's kinds node admits; on the canvas, those some drawn node or the document does.
function offeredMembers(palette: EditPalette, node: RenderNode | undefined): string[] {
  return (palette.members ?? []).filter((memberKind) => (node ? admits(palette, memberKind, node) : (palette.owners?.[memberKind]?.length ?? 1) > 0));
}

// addItems: an entry for each common kind, then the search for the rest when there are any.
function addItems(palette: EditPalette, node?: RenderNode): MenuItem[] {
  const owner = node?.id;
  const common = commonMembers(palette, node);
  const items: MenuItem[] = common.map((memberKind) => ({ label: `Add ${memberKind}…`, command: { kind: "addMember", memberKind, owner } }));
  if (offeredMembers(palette, node).length > common.length) {
    items.push({ label: common.length > 0 ? "Add other…" : "Add…", command: { kind: "addMember", owner } });
  }
  return items;
}

/** canvasMenu is what a click on no node offers: the kinds a model is most often begun with, and the search for the rest. */
export function canvasMenu(palette: EditPalette | undefined): MenuItem[] {
  const items = palette ? addItems(palette) : [];
  return items.length > 0 ? [{ label: "Add to the model", heading: true }, ...items] : [];
}
