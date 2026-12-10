import assert from "node:assert/strict";
import path from "node:path";
import { test } from "node:test";

import type { LayoutBox, LayoutParams, RenderEdge, RenderNode, RenderPoint, RenderResult } from "../protocol";
import { AUTO_LAYOUT_LIMIT, autoLayout, GRAPHVIZ_GAP, GRAPHVIZ_RANK_GAP, type AutoLayout, type PlaceBoxes } from "./autolayout";
import { loadAvoid } from "./avoid";
import { GAP, glyphSize, labelSize, layoutCanvas, MARGIN, PORT_SIZE, movedNode, nodeExtent, overridesOf, portFace, portLabelPlacement, type Box } from "./layout";

const origin = { uri: "file:///m.sysml", range: { start: { line: 0, character: 0 }, end: { line: 0, character: 4 } }, digest: "d0" };

function node(id: string, name: string, extra: Partial<RenderNode> = {}): RenderNode {
  return { id, kind: "part", name, type: "", detail: "", fqn: `M::${name}`, origin, ...extra };
}

function edge(from: string, to: string, extra: Partial<RenderEdge> = {}): RenderEdge {
  return { from, to, label: "", kind: "connection", fqn: `M::${from}${to}`, ...extra };
}

function rendering(nodes: RenderNode[], edges: RenderEdge[] = [], extra: Partial<RenderResult> = {}): RenderResult {
  return {
    view: "M::V",
    kind: "tree",
    stated: "",
    form: "mermaid",
    artifact: "",
    nodes,
    edges,
    notices: [],
    version: 7,
    ...extra,
  };
}

// boxOf is a node's placed geometry as a box; ELK always states a size.
function boxOf(laid: AutoLayout, id: string): Box {
  const geometry = laid.nodes.get(id);
  assert.ok(geometry?.width !== undefined && geometry.height !== undefined);
  return { x: geometry.x, y: geometry.y, width: geometry.width, height: geometry.height };
}

function disjoint(a: Box, b: Box): boolean {
  return a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y;
}

// onBorder is the point lying on the box's edge, give or take a pixel of snapping.
function onBorder(point: RenderPoint, box: Box): boolean {
  const withinX = point.x >= box.x - 1 && point.x <= box.x + box.width + 1;
  const withinY = point.y >= box.y - 1 && point.y <= box.y + box.height + 1;
  const onX = Math.abs(point.x - box.x) <= 1 || Math.abs(point.x - box.x - box.width) <= 1;
  const onY = Math.abs(point.y - box.y) <= 1 || Math.abs(point.y - box.y - box.height) <= 1;
  return (withinX && onY) || (withinY && onX);
}

function orthogonal(points: RenderPoint[]): boolean {
  return points.every((point, i) => i === 0 || point.x === points[i - 1].x || point.y === points[i - 1].y);
}

test("autoLayout packs children no edge reaches into rows inside their container, whose ports stay free", async () => {
  const kids = ["k1", "k2", "k3", "k4", "k5", "k6"].map((id) => node(id, id, { parent: "box" }));
  const box = node("box", "box", { ports: [{ id: "box.p", name: "p" }] });
  const result = rendering(
    [box, ...kids, node("far", "far")],
    [edge("box", "far", { fromPort: "box.p" })],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const container = boxOf(laid, "box");
  const boxes = kids.map((kid) => boxOf(laid, kid.id));
  assert.ok(new Set(boxes.map((b) => b.y)).size > 1, "children should take more than one row");
  assert.ok(new Set(boxes.map((b) => b.x)).size > 1, "children should take more than one column");
  for (const [i, a] of boxes.entries()) {
    assert.ok(a.x >= container.x && a.x + a.width <= container.x + container.width, `${kids[i].id} inside across`);
    assert.ok(a.y > container.y && a.y + a.height <= container.y + container.height, `${kids[i].id} inside down`);
    for (const b of boxes.slice(i + 1)) {
      assert.ok(disjoint(a, b));
    }
  }
  assert.ok(disjoint(container, boxOf(laid, "far")));
  assert.ok(laid.ports.get("box.p"), "the container's port should be placed by the layered pass");
  assert.ok(orthogonal(laid.routes.get(0) ?? []));
});

test("autoLayout lays a chain out in layers downward and routes its edges orthogonally", async () => {
  const result = rendering([node("a", "a"), node("b", "b"), node("c", "c")], [edge("a", "b"), edge("b", "c")]);
  const laid = await autoLayout(result);
  assert.ok(laid);
  const a = boxOf(laid, "a");
  const b = boxOf(laid, "b");
  const c = boxOf(laid, "c");
  assert.ok(a.y < b.y && b.y < c.y);
  for (const box of [a, b, c]) {
    assert.ok(box.width > 0 && box.height > 0);
  }
  assert.ok(disjoint(a, b) && disjoint(b, c) && disjoint(a, c));
  const routes = [laid.routes.get(0)!, laid.routes.get(1)!];
  assert.ok(routes.every((route) => route.length >= 2));
  assert.ok(routes.every(orthogonal));
  assert.ok(onBorder(routes[0][0], a) && onBorder(routes[0].at(-1)!, b));
  assert.ok(onBorder(routes[1][0], b) && onBorder(routes[1].at(-1)!, c));
});

test("autoLayout holds a container's children inside it and reports absolute edge points", async () => {
  const result = rendering(
    [node("p", "p"), node("a", "a", { parent: "p" }), node("b", "b", { parent: "p" }), node("c", "c")],
    [edge("a", "c"), edge("b", "c")],
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const p = boxOf(laid, "p");
  const a = boxOf(laid, "a");
  const b = boxOf(laid, "b");
  const c = boxOf(laid, "c");
  for (const child of [a, b]) {
    assert.ok(child.x >= p.x && child.x + child.width <= p.x + p.width);
    assert.ok(child.y >= p.y && child.y + child.height <= p.y + p.height);
  }
  const horizontalGap = Math.max(b.x - (a.x + a.width), a.x - (b.x + b.width));
  const verticalGap = Math.max(b.y - (a.y + a.height), a.y - (b.y + b.height));
  assert.ok(horizontalGap >= GAP || verticalGap >= GAP);
  // The routes are absolute canvas coordinates: they end on c's border directly.
  for (const route of [laid.routes.get(0)!, laid.routes.get(1)!]) {
    assert.ok(onBorder(route.at(-1)!, c));
  }
});

test("autoLayout keeps siblings in a layer in declaration order", async () => {
  const laidOut = async (order: string[]) => {
    const result = rendering(
      [...order.map((id) => node(id, id)), node("hub", "hub")],
      order.map((id) => edge(id, "hub")),
      { kind: "interconnection" },
    );
    const laid = await autoLayout(result);
    assert.ok(laid);
    return order.map((id) => boxOf(laid, id).y);
  };
  const forward = await laidOut(["a", "b", "c"]);
  assert.ok(forward[0] < forward[1] && forward[1] < forward[2], `a, b, c top to bottom: ${forward}`);
  const backward = await laidOut(["c", "b", "a"]);
  assert.ok(backward[0] < backward[1] && backward[1] < backward[2], `c, b, a top to bottom: ${backward}`);
});

test("autoLayout leaves a routed edge and a self-loop alone", async () => {
  const route = [{ x: 40, y: 40 }];
  const result = rendering(
    [node("a", "a"), node("b", "b"), node("c", "c")],
    [edge("a", "b", { route }), edge("b", "c"), edge("c", "c")],
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  assert.equal(laid.routes.has(0), false);
  assert.ok(laid.routes.has(1));
  assert.equal(laid.routes.has(2), false);
});

test("autoLayout with free ignores the model's placements and routes an edge the model routed", async () => {
  const drawing = rendering(
    [node("a", "a", { x: 1000, y: 1000 }), node("b", "b", { x: 10, y: 10 }), node("c", "c")],
    [
      { from: "a", to: "b", label: "", kind: "connection", route: [{ x: 5000, y: 5000 }] },
      { from: "b", to: "c", label: "", kind: "connection" },
    ],
  );
  const held = (await autoLayout(drawing))!;
  const free = (await autoLayout(drawing, { free: true }))!;
  // Held to the model, a moves to its stated place and its routed edge is left alone.
  assert.deepEqual([held.nodes.get("a")!.x, held.nodes.get("a")!.y], [1000, 1000]);
  assert.equal(held.routes.has(0), false);
  // Free of it, a is laid out with the others and every edge has ELK's route.
  assert.ok(free.nodes.get("a")!.x < 1000 && free.nodes.get("a")!.y < 1000);
  assert.ok(free.routes.has(0) && free.routes.has(1));
  assert.ok(free.nodes.get("a")!.y < free.nodes.get("b")!.y && free.nodes.get("b")!.y < free.nodes.get("c")!.y);
});

test("autoLayout lays a case diagram out, its cases and roles apart", async () => {
  const drawing = rendering(
    [node("c", "Charge", { kind: "use case" }), node("d", "driver", { kind: "actor" })],
    [edge("d", "c", { kind: "association" })],
    { kind: "case" },
  );
  const laid = (await autoLayout(drawing))!;
  assert.ok(laid, "a case diagram is laid out");
  assert.ok(disjoint(boxOf(laid, "c"), boxOf(laid, "d")));
});

test("autoLayout declines a kind with no canvas and a rendering over the limit", async () => {
  assert.equal(await autoLayout(rendering([node("a", "a")], [], { kind: "sequence" })), undefined);
  const many = Array.from({ length: AUTO_LAYOUT_LIMIT + 1 }, (_, i) => node(`n${i}`, `n${i}`));
  assert.equal(await autoLayout(rendering(many)), undefined);
});

test("autoLayout lays an interconnection out left to right", async () => {
  const result = rendering([node("a", "a"), node("b", "b")], [edge("a", "b")], { kind: "interconnection" });
  const laid = await autoLayout(result);
  assert.ok(laid);
  assert.ok(boxOf(laid, "a").x < boxOf(laid, "b").x);
});

test("autoLayout moves an unplaced subtree with the container the model places", async () => {
  const result = rendering(
    [node("p", "p", { x: 500, y: 400, width: 300, height: 200 }), node("a", "a", { parent: "p" }), node("b", "b", { parent: "p" })],
    [edge("a", "b")],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const p = boxOf(laid, "p");
  assert.deepEqual(p, { x: 500, y: 400, width: 300, height: 200 });
  for (const child of [boxOf(laid, "a"), boxOf(laid, "b")]) {
    assert.ok(child.x >= p.x && child.x + child.width <= p.x + p.width);
    assert.ok(child.y >= p.y && child.y + child.height <= p.y + p.height);
  }
  for (const point of laid.routes.get(0)!) {
    assert.ok(point.x >= p.x && point.x <= p.x + p.width && point.y >= p.y && point.y <= p.y + p.height);
  }
});

test("autoLayout grows an unplaced container around a child the model places elsewhere", async () => {
  const result = rendering(
    [node("q", "q"), node("a", "a", { parent: "q", x: 700, y: 50 }), node("b", "b"), node("c", "c")],
    [edge("q", "b"), edge("a", "b"), edge("c", "b")],
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const q = boxOf(laid, "q");
  const a = boxOf(laid, "a");
  assert.deepEqual([a.x, a.y], [700, 50]);
  assert.ok(a.x >= q.x && a.x + a.width <= q.x + q.width);
  assert.ok(a.y >= q.y && a.y + a.height <= q.y + q.height);
  // The grown box's own route is dropped so the edge anchors on its new border.
  assert.equal(laid.routes.has(0), false);
  // So is a route at the placed child, which the model positions.
  assert.equal(laid.routes.has(1), false);
  assert.ok(laid.routes.has(2));
});

test("autoLayout drops the route of an edge crossing a placed container's border", async () => {
  const result = rendering(
    [node("p", "p", { x: 500, y: 400, width: 300, height: 200 }), node("a", "a", { parent: "p" }), node("c", "c")],
    [edge("a", "c")],
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  assert.equal(laid.routes.has(0), false);
});

test("autoLayout places edge ports on opposite sides and routes to their faces", async () => {
  const result = rendering(
    [
      node("a", "a", { ports: [{ id: "a.api", name: "api" }] }),
      node("b", "b", { ports: [{ id: "b.api", name: "api" }] }),
    ],
    [edge("a", "b", { fromPort: "a.api", toPort: "b.api" })],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const aPlacement = laid.ports.get("a.api");
  const bPlacement = laid.ports.get("b.api");
  assert.ok(aPlacement);
  assert.ok(bPlacement);
  assert.notEqual(aPlacement.side, bPlacement.side);

  const canvas = layoutCanvas(result, {}, laid);
  const a = canvas.nodes.get("a")!;
  const b = canvas.nodes.get("b")!;
  const aPort = a.ports.find(({ port }) => port.id === "a.api")!;
  const bPort = b.ports.find(({ port }) => port.id === "b.api")!;
  assert.deepEqual([aPort.side, aPort.offset], [aPlacement.side, aPlacement.offset]);
  assert.deepEqual([bPort.side, bPort.offset], [bPlacement.side, bPlacement.offset]);
  const [start, end] = [canvas.edges[0].points[0], canvas.edges[0].points.at(-1)!];
  const startFace = portFace(a.box, aPort);
  const endFace = portFace(b.box, bPort);
  assert.deepEqual(start, startFace);
  assert.deepEqual(end, endFace);
});

test("autoLayout keeps an unconnected port on the south after laying out connected ports", async () => {
  const result = rendering(
    [
      node("sender", "sender", {
        ports: [
          { id: "out1", name: "out1" },
          { id: "spare", name: "spare" },
        ],
      }),
      node("receiver", "receiver", { ports: [{ id: "in1", name: "in1" }] }),
    ],
    [edge("sender", "receiver", { fromPort: "out1", toPort: "in1" })],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  assert.ok(laid.ports.has("out1"));
  assert.ok(laid.ports.has("in1"));
  assert.equal(laid.ports.has("spare"), false);

  const canvas = layoutCanvas(result, {}, laid);
  const senderPorts = canvas.nodes.get("sender")!.ports;
  const receiverPorts = canvas.nodes.get("receiver")!.ports;
  const out1 = senderPorts.find(({ port }) => port.id === "out1")!;
  const spare = senderPorts.find(({ port }) => port.id === "spare")!;
  const in1 = receiverPorts.find(({ port }) => port.id === "in1")!;
  assert.equal(spare.side, "south");
  assert.equal(out1.side, laid.ports.get("out1")!.side);
  assert.equal(in1.side, laid.ports.get("in1")!.side);
});

test("autoLayout lays a leaf port node out as a pin on its owner's border, and the pin follows a stated box", async () => {
  const result = rendering(
    [
      node("rig", "Rig", { kind: "part def" }),
      node("a", "a", { parent: "rig", x: 10, y: 10, width: 120, height: 60 }),
      node("p1", "p1", { kind: "port", parent: "a" }),
      node("p2", "p2", { kind: "port", parent: "a" }),
      node("b", "b", { parent: "rig" }),
      node("q", "q", { kind: "port", parent: "b" }),
    ],
    [edge("p1", "q")],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  assert.equal(laid.nodes.has("p1"), false, "a pin is not a node ELK places");
  assert.equal(laid.nodes.has("q"), false);
  assert.ok(laid.ports.get("p1"), "the connected port is an ELK port of its owner");
  assert.ok(laid.ports.get("q"));
  assert.equal(laid.ports.has("p2"), false, "an unwired port takes the default side");

  const canvas = layoutCanvas(result, {}, laid);
  const a = canvas.nodes.get("a")!;
  const b = canvas.nodes.get("b")!;
  assert.deepEqual(a.box, { x: 10, y: 10, width: 120, height: 60 });
  for (const [id, owner] of [["p1", a], ["p2", a], ["q", b]] as const) {
    const pin = canvas.nodes.get(id)!;
    assert.ok(pin.snapped, `${id} is pinned`);
    const centre = { x: pin.box.x + pin.box.width / 2, y: pin.box.y + pin.box.height / 2 };
    assert.ok(onBorder(centre, owner.box), `${id} at ${JSON.stringify(centre)} lies on ${JSON.stringify(owner.box)}`);
  }
  assert.equal(b.box.height, labelSize(b.lines).height, "the owner's box holds no port inside it");
  const [start, end] = [canvas.edges[0].points[0], canvas.edges[0].points.at(-1)!];
  assert.deepEqual(start, portFace(a.box, canvas.nodes.get("p1")!.snapped!));
  assert.deepEqual(end, portFace(b.box, canvas.nodes.get("q")!.snapped!));
});

test("autoLayout lays an unplaced sibling out clear of a stated box, not of the box ELK would have sized", async () => {
  const result = rendering(
    [
      node("rig", "Rig", { kind: "part def" }),
      node("a", "a", { parent: "rig", x: 10, y: 10, width: 300, height: 200 }),
      node("inner", "inner", { parent: "a" }),
      node("p1", "p1", { kind: "port", parent: "a" }),
      node("b", "b", { parent: "rig" }),
      node("q", "q", { kind: "port", parent: "b" }),
    ],
    [edge("p1", "q")],
    { kind: "interconnection" },
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const canvas = layoutCanvas(result, {}, laid);
  const a = canvas.nodes.get("a")!;
  const b = canvas.nodes.get("b")!;
  assert.deepEqual(a.box, { x: 10, y: 10, width: 300, height: 200 });
  assert.ok(disjoint(a.box, b.box), `b at ${JSON.stringify(b.box)} overlaps a at ${JSON.stringify(a.box)}`);
  assert.equal(canvas.nodes.get("inner")!.clipped, false);
});

// A tree whose root owns nested members beside a second root, as a view draws an exposed
// element with what another expose admits: every box stays out of the boxes it is not nested in.
{
  const comment = (id: string, name: string, parent?: string): RenderNode =>
    node(id, name, { kind: "comment", shape: "note", parent });
  const cases: Array<{ name: string; nodes: RenderNode[]; edges: RenderEdge[] }> = [
    {
      name: "an attribute beside a part nesting parts",
      nodes: [
        node("z", "A::z"),
        node("zp", "zp", { parent: "z" }),
        node("zpp", "zpp", { parent: "zp" }),
        node("dp", "dp", { parent: "z", inherited: true }),
        node("a2", "A::y::a2", { kind: "attribute" }),
      ],
      edges: [
        edge("z", "zp", { kind: "composition" }),
        edge("z", "dp", { kind: "composition" }),
        edge("zp", "zpp", { kind: "composition" }),
      ],
    },
    {
      name: "a comment beside a part nesting annotated parts",
      nodes: [
        node("z", "A::z"),
        node("za", "za", { kind: "attribute", parent: "z" }),
        comment("cza", "cza", "za"),
        node("zp", "zp", { parent: "z" }),
        node("zpp", "zpp", { parent: "zp" }),
        comment("czpp", "czpp", "zpp"),
        comment("czp", "czp", "zp"),
        node("zpdoc", "", { kind: "doc", shape: "note", parent: "zp" }),
        node("dp", "dp", { parent: "z", inherited: true }),
        comment("cdp", "cdp", "dp"),
        comment("cz", "cz", "z"),
        comment("cy", "A::y::cy"),
      ],
      edges: [
        edge("z", "za", { kind: "reference" }),
        edge("z", "zp", { kind: "composition" }),
        edge("z", "dp", { kind: "composition" }),
        edge("cz", "z", { kind: "anchor" }),
        edge("cza", "za", { kind: "anchor" }),
        edge("zp", "zpp", { kind: "composition" }),
        edge("czp", "zp", { kind: "anchor" }),
        edge("zpdoc", "zp", { kind: "anchor" }),
        edge("czpp", "zpp", { kind: "anchor" }),
        edge("cdp", "dp", { kind: "anchor" }),
      ],
    },
  ];
  for (const { name, nodes, edges } of cases) {
    test(`autoLayout keeps a tree's root clear of another root's container and its members: ${name}`, async () => {
      const result = rendering(nodes, edges);
      const laid = await autoLayout(result);
      assert.ok(laid, name);
      const drawn = layoutCanvas(result, {}, laid).nodes;
      const ancestors = (id: string): Set<string> => {
        const up = new Set<string>();
        for (let at = drawn.get(id)?.parent; at !== undefined; at = at.parent) {
          up.add(at.node.id);
        }
        return up;
      };
      for (const a of nodes) {
        const box = drawn.get(a.id)!.box;
        for (const b of nodes) {
          if (a.id === b.id) {
            continue;
          }
          const other = drawn.get(b.id)!.box;
          if (ancestors(a.id).has(b.id)) {
            const inside =
              box.x >= other.x && box.y >= other.y && box.x + box.width <= other.x + other.width && box.y + box.height <= other.y + other.height;
            assert.ok(inside, `${name}: ${a.name} ${JSON.stringify(box)} lies outside ${b.name} ${JSON.stringify(other)}, which owns it`);
          } else if (!ancestors(b.id).has(a.id)) {
            assert.ok(disjoint(box, other), `${name}: ${a.name} ${JSON.stringify(box)} overlaps ${b.name} ${JSON.stringify(other)}`);
          }
        }
      }
    });
  }
}

test("autoLayout keeps the name of a member's unconnected port inside the member's owner", async () => {
  const result = rendering(
    [
      node("descender", "Lander::descender"),
      node("tank", "tank", { parent: "descender", inherited: true }),
      node("capacity", "capacity", { kind: "attribute", parent: "tank", inherited: true }),
      node("outlet", "outlet", { kind: "port", parent: "tank", inherited: true }),
      node("antenna", "antenna", { parent: "descender", ports: [{ id: "downlink", name: "downlink" }] }),
    ],
    [edge("descender", "tank", { kind: "composition" }), edge("descender", "antenna", { kind: "composition" })],
  );
  const laid = await autoLayout(result);
  assert.ok(laid);
  const drawn = layoutCanvas(result, {}, laid).nodes;
  const owner = drawn.get("descender")!.box;
  // The tank's port is a pin snapped to its border, the antenna's a port of its own.
  assert.ok(drawn.get("outlet")!.snapped, "the outlet is a pin on the tank's border");
  assert.equal(drawn.get("antenna")!.ports.length, 1);
  for (const id of ["outlet", "antenna"]) {
    const reach = nodeExtent(drawn.get(id)!);
    assert.ok(
      reach.y + reach.height < owner.y + owner.height,
      `${id}'s port name reaches ${reach.y + reach.height}, past its owner's border at ${owner.y + owner.height}`,
    );
  }
});

test("a member of a box of stated size is drawn where it fits without room for a port's name", async () => {
  const result = rendering([
    node("outer", "outer", { x: 40, y: 40, width: 160, height: 178 }),
    node("inner", "inner", { parent: "outer" }),
    node("leaf", "leaf", { parent: "inner", ports: [{ id: "p", name: "p" }] }),
  ]);
  const laid = await autoLayout(result);
  assert.ok(laid);
  const drawn = layoutCanvas(result, {}, laid).nodes;
  for (const id of ["inner", "leaf"]) {
    assert.equal(drawn.get(id)!.clipped, false, `${id} is drawn`);
  }
});

test("a drag's preview keeps a framed view's canvas where it is while the node stays inside it", async () => {
  const result = rendering([node("a", "a"), node("b", "b")], [], {
    frame: { name: "V::v", exposes: ["expose A::a", "expose A::b"] },
  });
  const laid = await autoLayout(result);
  assert.ok(laid);
  const layout = layoutCanvas(result, {}, laid);
  const top = layout.nodes.get("a")!.box.y;
  assert.ok(top > 1, "the dragged node has room above it on the canvas");
  for (const dy of [-1, 1 - top]) {
    const moved = overridesOf(movedNode(layout, "a", 0, dy)!);
    assert.deepEqual(
      layoutCanvas(result, { ...moved, held: layout }, laid).origin,
      layout.origin,
      `a drag of ${dy} moves the canvas under the pointer`,
    );
    assert.ok(layoutCanvas(result, moved, laid).origin.y < layout.origin.y, "the dropped node's canvas has the frame's band above it");
  }
});

test("a port node with pins of its own is drawn as a box, so a connector to its pin has an end to reach", async () => {
  const result = rendering(
    [
      node("a", "a"),
      node("p", "p", { kind: "port", parent: "a", ports: [{ id: "p.q", name: "q", inherited: true }] }),
      node("b", "b"),
      node("r", "r", { kind: "port", parent: "b" }),
    ],
    [edge("p", "r", { fromPort: "p.q" })],
    { kind: "interconnection" },
  );
  for (const laid of [await autoLayout(result), undefined]) {
    const canvas = layoutCanvas(result, {}, laid);
    const p = canvas.nodes.get("p")!;
    assert.equal(p.snapped, undefined, "p holds a pin, so it is no pin itself");
    assert.deepEqual(p.ports.map(({ port }) => port.id), ["p.q"]);
    const a = canvas.nodes.get("a")!.box;
    assert.ok(
      p.box.x >= a.x && p.box.y >= a.y && p.box.x + p.box.width <= a.x + a.width && p.box.y + p.box.height <= a.y + a.height,
      "p's box lies inside a",
    );
    assert.ok(canvas.nodes.get("r")!.snapped, "r, a port with nothing of its own, stays a pin");
  }
});

// graphvizGrid stands in for the server's Graphviz: it records the drawing asked for and
// answers every node a box at its own size, the nodes in a column a gap apart.
function graphvizGrid(asked: LayoutParams[]): PlaceBoxes {
  return async (graph) => {
    asked.push(graph);
    const boxes: Record<string, LayoutBox> = {};
    graph.nodes.forEach((sent, i) => {
      boxes[sent.id] = { x: 10, y: i * 200, width: sent.width, height: sent.height };
    });
    return boxes;
  };
}

test("autoLayout sends the server's Graphviz the boxes as drawn, nested, ranked and wired owner to owner", async () => {
  const result = rendering(
    [
      node("box", "box"),
      node("in", "in", { parent: "box", rank: 2 }),
      node("pin", "pin", { kind: "port", parent: "in" }),
      node("out", "out", { x: 400, y: 300, width: 150, height: 90 }),
      node("stray", "stray", { parent: "gone" }),
    ],
    [edge("pin", "out"), edge("in", "in"), edge("pin", "in"), edge("out", "nowhere")],
    { kind: "interconnection" },
  );
  const asked: LayoutParams[] = [];
  const laid = await autoLayout(result, { place: graphvizGrid(asked) });
  assert.ok(laid);
  assert.equal(asked.length, 1);
  const [graph] = asked;
  assert.equal(graph.direction, "LR");
  assert.equal(graph.gap, GRAPHVIZ_GAP);
  assert.equal(
    graph.rankGap,
    Math.max(GRAPHVIZ_RANK_GAP, 2 * (glyphSize("pin").width + PORT_SIZE) + GAP / 2),
    "the ranks leave room for the wired pin's name and one facing it",
  );
  assert.deepEqual(
    graph.nodes.map((sent) => [sent.id, sent.parent, sent.rank]),
    [["box", undefined, undefined], ["in", "box", 2], ["out", undefined, undefined], ["stray", undefined, undefined]],
    "a pin on a border is its owner's to place, an unknown parent a root",
  );
  const sizes = new Map(graph.nodes.map((sent) => [sent.id, sent]));
  assert.deepEqual([sizes.get("out")!.width, sizes.get("out")!.height], [150, 90], "a leaf of stated size is laid out at it");
  assert.ok(sizes.get("in")!.width > 0 && sizes.get("in")!.height > 0);
  assert.deepEqual(graph.edges, [{ from: "in", to: "out" }], "an edge at a pin ranks its owner; a loop and a dangling edge rank nothing");
  // The model's place wins over the layout's, as it does over ELK's.
  assert.deepEqual(boxOf(laid, "out"), { x: 400, y: 300, width: 150, height: 90 });
  assert.equal(laid.nodes.has("pin"), false);
  assert.equal(laid.routes.size, 0, "the panel routes the edges round Graphviz's boxes");
  assert.equal(laid.ports.size, 0);
});

test("autoLayout follows a view's stated direction, else runs a case and an interconnection rightward and the rest downward, and sets the model's places aside when free", async () => {
  const placedNode = node("a", "a", { x: 400, y: 300, width: 150, height: 90 });
  const asked: LayoutParams[] = [];
  const place = graphvizGrid(asked);
  await autoLayout(rendering([placedNode], [], { kind: "interconnection", direction: "RL" }), { place });
  assert.equal(asked[0].rankGap, GRAPHVIZ_RANK_GAP, "no port's name is written between the ranks");
  await autoLayout(rendering([placedNode], [], { kind: "case" }), { place });
  await autoLayout(rendering([placedNode], [], { kind: "interconnection" }), { place });
  await autoLayout(rendering([placedNode], [], { kind: "state" }), { place });
  const free = await autoLayout(rendering([placedNode, node("b", "b", { collapsed: true })], [], { kind: "tree" }), { place, free: true });
  assert.deepEqual(asked.map((graph) => graph.direction), ["RL", "LR", "LR", "TB", "TB"]);
  assert.ok(free);
  const label = asked[4].nodes[0];
  assert.deepEqual(boxOf(free, "a"), { x: 10 + MARGIN, y: MARGIN, width: Math.round(label.width), height: Math.round(label.height) });
  assert.notEqual(label.width, 150, "a free layout sizes the node by its label");
  assert.equal(free.nodes.get("b")!.collapsed, true);
  assert.equal(free.nodes.get("b")!.y, 200 + MARGIN);
});

// The server's Graphviz keeps a box clear by its `beside` on each side along its rank, as this stand-in does:
// without it the boxes of a rank stand a gap apart, less than a port's name is long.
test("a box with a named port keeps room for the name beside a sibling in the same rank", async () => {
  const drawn = (direction: string): RenderResult =>
    rendering(
      [node("antenna", "antenna", { ports: [{ id: "antenna.downlink", name: "downlink" }] }), node("count", "count")],
      [edge("antenna", "count", { fromPort: "antenna.downlink" })],
      { kind: "interconnection", direction },
    );
  const asked: LayoutParams[] = [];
  const inARank: PlaceBoxes = async (graph) => {
    asked.push(graph);
    const boxes: Record<string, LayoutBox> = {};
    let x = 0;
    for (const sent of graph.nodes) {
      x += sent.beside ?? 0;
      boxes[sent.id] = { x, y: 0, width: sent.width, height: sent.height };
      x += sent.width + (sent.beside ?? 0) + graph.gap;
    }
    return boxes;
  };
  const result = drawn("TB");
  const laid = await autoLayout(result, { place: inARank });
  assert.ok(laid);
  assert.deepEqual(
    asked[0].nodes.map((sent) => sent.beside),
    [glyphSize("downlink").width + PORT_SIZE, undefined],
    "the box asks for room for its port's name, the box without a port for none",
  );
  const canvas = layoutCanvas(result, {}, laid);
  const antenna = canvas.nodes.get("antenna")!;
  const count = canvas.nodes.get("count")!.box;
  assert.equal(antenna.ports[0].side, "east", "the port faces the box beside it");
  const name = portLabelPlacement(antenna.box, antenna.ports[0]).bounds;
  assert.ok(name.x + name.width <= count.x, `the name, to ${name.x + name.width}, stops short of the box at ${count.x}`);
  // Rightward ranks put no box beside another along the line a name is written on.
  assert.ok(await autoLayout(drawn("LR"), { place: inARank }));
  assert.deepEqual(asked[1].nodes.map((sent) => sent.beside), [undefined, undefined]);
});

test("autoLayout lays out with ELK where the server has no Graphviz, fails, or places too little", async () => {
  const result = rendering([node("a", "a"), node("b", "b")], [edge("a", "b")], { kind: "interconnection" });
  const warn = console.warn;
  const warnings: string[] = [];
  console.warn = (message: string) => warnings.push(message);
  try {
    for (const place of [
      async () => undefined,
      async () => {
        throw new Error("dot crashed");
      },
      async () => ({ a: { x: 0, y: 0, width: 10, height: 10 } }),
    ] satisfies PlaceBoxes[]) {
      const laid = await autoLayout(result, { place });
      assert.ok(laid);
      assert.equal(laid.routes.size, 1, "ELK routes the edge it lays out");
      assert.ok(disjoint(boxOf(laid, "a"), boxOf(laid, "b")));
    }
  } finally {
    console.warn = warn;
  }
  assert.deepEqual(warnings, [
    "Graphviz layout failed, laying out with ELK: dot crashed",
    "Graphviz layout failed, laying out with ELK: the layout places no b",
  ]);
});

test("a rendering Graphviz placed draws its edges routed round the boxes and its ports facing their far ends", async () => {
  const result = rendering(
    [node("a", "a", { ports: [{ id: "a.p", name: "p" }] }), node("b", "b")],
    [edge("a", "b", { fromPort: "a.p" })],
    { kind: "interconnection" },
  );
  const asked: LayoutParams[] = [];
  const laid = await autoLayout(result, { place: graphvizGrid(asked) });
  assert.ok(laid);
  const nameWidth = glyphSize("p").width;
  assert.equal(asked[0].rankGap, Math.max(GRAPHVIZ_RANK_GAP, 2 * (nameWidth + PORT_SIZE) + GAP / 2), "the ranks leave room for two facing port names");
  const canvas = layoutCanvas(result, {}, laid);
  const a = canvas.nodes.get("a")!;
  const b = canvas.nodes.get("b")!;
  assert.ok(b.box.y >= a.box.y + a.box.height + 100, "b is drawn below a, where the layout put it");
  assert.equal(a.ports[0].side, "south");
});

// The server's Graphviz keeps a box ranked beside a container GRAPHVIZ_GAP from its border. That is the
// room the router needs between two facing pins: with a pad alone it finds none clear of the container, or none at all.
test("an edge between facing pins of a container and the box Graphviz puts beside it is routed between them", async () => {
  await loadAvoid(path.resolve("node_modules/libavoid-js/dist/libavoid.wasm"));
  const result = rendering(
    [
      node("all", "All", { kind: "part def" }),
      node("box", "box", { parent: "all" }),
      node("bus", "bus", { kind: "port", parent: "box" }),
      node("in", "in", { parent: "box" }),
      node("above", "above", { parent: "all" }),
      node("cmd", "cmd", { kind: "port", parent: "above" }),
    ],
    [edge("bus", "cmd")],
    { kind: "interconnection" },
  );
  const beside: PlaceBoxes = async (graph) => {
    const size = (id: string): { width: number; height: number } => graph.nodes.find((sent) => sent.id === id)!;
    // The box stands off to the side of the container's pin, so the edge runs along the channel between them.
    const above = { x: 220, y: 100, ...size("above") };
    const box = { x: 16, y: above.y + above.height + graph.gap, width: 300, height: 200 };
    return {
      all: { x: 0, y: 0, width: box.width + 32, height: box.y + box.height + 16 },
      above,
      box,
      in: { x: box.x + 16, y: box.y + 100, ...size("in") },
    };
  };
  const laid = await autoLayout(result, { place: beside });
  assert.ok(laid);
  const canvas = layoutCanvas(result, {}, laid);
  const [wire] = canvas.edges;
  assert.equal(wire.rerouted, true, "the router finds the edge a route");
  const [box, above] = [canvas.nodes.get("box")!.box, canvas.nodes.get("above")!.box];
  assert.equal(box.y - (above.y + above.height), GRAPHVIZ_GAP);
  assert.ok(orthogonal(wire.points), "the route turns at right angles");
  for (const point of wire.points) {
    assert.ok(point.y >= above.y + above.height - PORT_SIZE && point.y <= box.y + PORT_SIZE, "the route stays between the two boxes");
  }
});
