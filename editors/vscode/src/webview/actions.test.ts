import assert from "node:assert/strict";
import { test } from "node:test";

import type { EditPalette, RenderNode } from "../protocol";
import { canvasMenu, commonMembers, MAX_COMMON, nodeMenu } from "./actions";

const palette: EditPalette = {};
const origin = { uri: "file:///m.sysml", range: { start: { line: 0, character: 0 }, end: { line: 0, character: 4 } }, digest: "d0" };
const declared: RenderNode = { id: "n1", kind: "part", name: "tank", type: "", detail: "", fqn: "Vehicle::Car::tank", declaredHere: true, notation: "part", origin };
const imported: RenderNode = { id: "n2", kind: "part", name: "wheel", type: "Wheel", detail: "", origin };
const unlocated: RenderNode = { id: "n3", kind: "part", name: "ghost", type: "", detail: "" };
// A node another workspace document declares: named for a layout, not the document's own.
const foreign: RenderNode = { ...declared, id: "n4", declaredHere: undefined, origin: { ...origin, uri: "file:///parts.sysml" } };

test("nodeMenu offers the full set on a node the document declares", () => {
  const items = nodeMenu(declared, palette);
  assert.deepEqual(items[0], { label: "tank", heading: true });
  assert.deepEqual(
    items.filter((item) => item.command).map((item) => [item.label, item.command]),
    [
      ["Go to declaration", { kind: "reveal", id: "n1" }],
      ["Rename…", { kind: "rename", id: "n1" }],
      ["Move to…", { kind: "move", id: "n1" }],
      ["Delete…", { kind: "delete", id: "n1" }],
    ],
  );
  assert.equal(items.filter((item) => item.separator).length, 1);
});

// The tree palette of a SysML document, as the server lists it: every kind, alphabetical.
const tree: EditPalette = {
  members: ["action", "action def", "attribute", "attribute def", "item", "package", "part", "part def", "port", "port def", "requirement", "state", "subject"],
  connections: ["connection", "flow"],
  typed: ["action", "attribute", "item", "part", "port", "requirement", "state", "subject"],
  owners: { subject: ["r1"] },
};
const labels = (items: { label: string; separator?: boolean }[]) => items.filter((item) => !item.separator).map((item) => item.label);

test("nodeMenu offers a part its four commonest members, then the search and one connect entry", () => {
  const items = nodeMenu(declared, tree);
  assert.deepEqual(labels(items), ["tank", "Go to declaration", "Add part…", "Add port…", "Add attribute…", "Add item…", "Add other…", "Connect to…", "Rename…", "Move to…", "Delete…"]);
  assert.deepEqual(items.find((item) => item.label === "Add port…")?.command, { kind: "addMember", memberKind: "port", owner: "n1" });
  assert.deepEqual(items.find((item) => item.label === "Add other…")?.command, { kind: "addMember", owner: "n1" });
  assert.deepEqual(items.find((item) => item.label === "Connect to…")?.command, { kind: "addConnection", from: "n1" });
});

test("nodeMenu never lists more than the common kinds by name, however many the palette offers", () => {
  for (const kind of ["package", "part def", "state def", "action", "requirement def", "use case def", "port def", "enum def"]) {
    const named = labels(nodeMenu({ ...declared, kind, notation: kind }, tree)).filter((label) => label.startsWith("Add ") && label !== "Add other…");
    assert.ok(named.length > 0 && named.length <= MAX_COMMON, `${kind}: ${named.join(", ")}`);
  }
});

test("commonMembers follow the kind of the node added to", () => {
  const of = (kind: string, id = "n1") => commonMembers(tree, { ...declared, id, kind, notation: kind });
  assert.deepEqual(of("package"), ["package", "part def", "part", "requirement"]);
  assert.deepEqual(of("part def"), ["part", "port", "attribute", "item"]);
  assert.deepEqual(of("state def"), ["state", "part", "port", "attribute"]);
  assert.deepEqual(of("action def"), ["action", "item", "part", "port"]);
  assert.deepEqual(of("port def"), ["attribute", "item", "port", "part"]);
  // A subject is offered only in the body the palette admits one in.
  assert.deepEqual(of("requirement", "r1"), ["subject", "requirement", "attribute", "part"]);
  assert.deepEqual(of("requirement"), ["requirement", "attribute", "part", "port"]);
  assert.deepEqual(commonMembers(tree), ["package", "part def", "part", "action def"]);
});

test("commonMembers keep to what the diagram's kind offers", () => {
  const state: EditPalette = { members: ["state"], connections: ["succession", "transition"], typed: ["state"] };
  const stateNode = { ...declared, kind: "state", notation: "state" };
  assert.deepEqual(commonMembers(state, stateNode), ["state"]);
  // One kind needs no search.
  assert.deepEqual(labels(nodeMenu(stateNode, state)), ["tank", "Go to declaration", "Add state…", "Connect to…", "Rename…", "Move to…", "Delete…"]);
  assert.deepEqual(labels(canvasMenu(state)), ["Add to the model", "Add state…"]);
});

test("a palette of kinds none of which is common still offers the search", () => {
  const odd: EditPalette = { members: ["metadata def", "rendering"], connections: [] };
  assert.deepEqual(labels(nodeMenu(declared, odd)), ["tank", "Go to declaration", "Add…", "Rename…", "Move to…", "Delete…"]);
  assert.deepEqual(canvasMenu(odd).map((item) => item.command ?? item.label), ["Add to the model", { kind: "addMember", owner: undefined }]);
});

test("canvasMenu offers what a model is begun with, and nothing on a rendering that is not editable", () => {
  const items = canvasMenu(tree);
  assert.deepEqual(labels(items), ["Add to the model", "Add package…", "Add part def…", "Add part…", "Add action def…", "Add other…"]);
  assert.deepEqual(items[1].command, { kind: "addMember", memberKind: "package", owner: undefined });
  assert.deepEqual(canvasMenu(undefined), []);
  assert.deepEqual(canvasMenu({}), []);
});

test("nodeMenu connects a usage alone: a definition or package is no end of a connection", () => {
  for (const kind of ["part def", "package", "class"]) {
    assert.ok(!labels(nodeMenu({ ...declared, kind, notation: kind }, tree)).includes("Connect to…"), kind);
  }
  assert.ok(labels(nodeMenu({ ...declared, kind: "feature", notation: "feature" }, tree)).includes("Connect to…"));
});

test("nodeMenu offers no addition on a palette listing no kinds", () => {
  const found = labels(nodeMenu(declared, { owners: { subject: ["n1"] } }));
  assert.ok(!found.some((label) => label.startsWith("Add") || label === "Connect to…"), found.join(", "));
});

// A server that gives no notation cannot say what a moved node asks its owner to admit.
test("nodeMenu only reveals a node another document declares, whatever its name", () => {
  const commands = nodeMenu(foreign, palette).filter((item) => item.command).map((item) => item.command);
  assert.deepEqual(commands, [{ kind: "reveal", id: "n4" }]);
});

test("nodeMenu offers no move on a node without a notation", () => {
  const { notation: _, ...unnotated } = declared;
  const commands = nodeMenu(unnotated, palette).filter((item) => item.command).map((item) => item.command?.kind);
  assert.deepEqual(commands, ["reveal", "rename", "delete"]);
});

test("nodeMenu only reveals a node the document does not declare", () => {
  const commands = nodeMenu(imported, palette).filter((item) => item.command).map((item) => item.command);
  assert.deepEqual(commands, [{ kind: "reveal", id: "n2" }]);
});

test("nodeMenu is empty for a node with nothing to do", () => {
  assert.deepEqual(nodeMenu(unlocated, palette), []);
});

test("nodeMenu offers no edits without a palette", () => {
  const commands = nodeMenu(declared, undefined).filter((item) => item.command).map((item) => item.command);
  assert.deepEqual(commands, [{ kind: "reveal", id: "n1" }]);
});


test("nodeMenu offers related elements on a named node when the server answers them, hiding only what the panel included", () => {
  const plain = nodeMenu(imported, undefined, { related: true });
  assert.ok(!plain.some((item) => item.label === "Show related elements…"), "a node with no fqn has nothing to look up by");
  const own = nodeMenu(declared, undefined, { related: true });
  assert.deepEqual(own.slice(1), [
    { label: "Go to declaration", command: { kind: "reveal", id: "n1" } },
    { label: "", separator: true },
    { label: "Show related elements…", command: { kind: "related", id: "n1" } },
    { label: "Hide from diagram", command: { kind: "hide", id: "n1" }, disabled: true },
  ]);
  const included = nodeMenu({ ...declared, included: true }, undefined, { related: true });
  assert.deepEqual(included.at(-1), { label: "Hide from diagram", command: { kind: "hide", id: "n1" }, disabled: false });
  assert.ok(!nodeMenu(declared, undefined).some((item) => item.label === "Hide from diagram"), "a server without the request offers neither entry");
});
