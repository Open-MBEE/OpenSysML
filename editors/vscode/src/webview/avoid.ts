// Routes edges orthogonally around the shapes with libavoid's WASM router; every
// route it finds is the panel's own, never written to the model by drawing it.
import { AvoidLib } from "libavoid-js";

import { GAP, portCenter, portFace, PORT_SIZE, snap, type Box, type PortPosition } from "./geometry";
import type { RenderPoint } from "../protocol";

export const CLEARANCE = GAP / 2;
export const NUDGING = 8;
export const MIN_JOG = 16;
export const EXCLUSIVE_PIN_LIMIT = 12;

export function portExitReach(sharing: number): number {
  return CLEARANCE + NUDGING * Math.max(0, sharing - 1);
}

type Avoid = ReturnType<typeof AvoidLib.getInstance>;
type ShapeRef = InstanceType<Avoid["ShapeRef"]>;
type ConnRef = InstanceType<Avoid["ConnRef"]>;

const PIN_CLASS = 1;

let avoid: Avoid | undefined;
let loading: Promise<void> | undefined;
let reported = false;

// reportAvoidFailure logs the router's first failure and no more.
export function reportAvoidFailure(context: string, error: unknown): void {
  if (reported) {
    return;
  }
  reported = true;
  console.error(`libavoid ${context}:`, error);
}

// loadAvoid brings the WASM router up once; repeat calls share the one load.
export function loadAvoid(wasmUrl: string): Promise<void> {
  loading ??= AvoidLib.load(wasmUrl).then(() => {
    avoid = AvoidLib.getInstance();
  });
  return loading;
}

export interface AvoidEdge {
  index: number;
  from: string;
  to: string;
  fromPort?: string;
  toPort?: string;
}

export interface AvoidPort extends PortPosition {
  id: string;
  /** A point on the border itself, with no port square straddling it: an owner's header meets a member's edge there. */
  flush?: boolean;
}

export interface AvoidShape {
  box: Box;
  ports?: AvoidPort[];
}

interface ShapePins {
  shape: ShapeRef;
  ports: Map<string, number>;
}

/** Holds a shape's routing-clearance bounds and its raw interior. */
export interface RoutingObstacle {
  routing: Box;
  raw: Box;
}

/** The route libavoid finds for each edge, by edge index; undefined when the router is not loaded or the pass fails. */
export function avoidRoutes(
  shapes: Map<string, AvoidShape>,
  edges: AvoidEdge[],
  /** Routes stay inside bounds. */
  bounds?: Box,
): Map<number, RenderPoint[]> | undefined {
  if (!avoid) {
    return undefined;
  }
  const api = avoid;
  const router = new api.Router(api.OrthogonalRouting);
  try {
    router.setRoutingParameter(api.idealNudgingDistance, NUDGING);
    router.setRoutingParameter(api.segmentPenalty, 50);
    router.setRoutingOption(api.nudgeSharedPathsWithCommonEndPoint, true);
    router.setRoutingOption(api.performUnifyingNudgingPreprocessingStep, true);

    const usable = edges.filter((edge) => shapes.has(edge.from) && shapes.has(edge.to));
    const hasPortEnds = usable.some((edge) =>
      shapes.get(edge.from)?.ports?.some((port) => port.id === edge.fromPort) ||
      shapes.get(edge.to)?.ports?.some((port) => port.id === edge.toPort),
    );
    router.setRoutingParameter(api.shapeBufferDistance, CLEARANCE);
    // Shape-connected nudging moves crowded port endpoints away from their faces.
    router.setRoutingOption(api.nudgeOrthogonalSegmentsConnectedToShapes, !hasPortEnds);
    const counts = new Map([...shapes.keys()].map((id) => [id, 0]));
    for (const edge of usable) {
      counts.set(edge.from, counts.get(edge.from)! + 1);
      counts.set(edge.to, counts.get(edge.to)! + 1);
    }
    const refs = new Map<string, ShapePins>();
    let nextPortClass = PIN_CLASS + 1;
    const peers = new Map<string, Set<string>>();
    for (const edge of usable) {
      peers.set(edge.from, (peers.get(edge.from) ?? new Set()).add(edge.to));
      peers.set(edge.to, (peers.get(edge.to) ?? new Set()).add(edge.from));
    }
    for (const [id, shape] of shapes) {
      // A pin within the clearance of a shape this one has no edge to has no way out but through it.
      const walls = [...shapes]
        .filter(([other]) => other !== id && peers.get(id)?.has(other) !== true)
        .map(([, other]) => routingObstacle(other).routing);
      refs.set(
        id,
        addShape(api, router, shape, (counts.get(id) ?? 0) <= EXCLUSIVE_PIN_LIMIT, () => nextPortClass++, walls),
      );
    }
    if (bounds) {
      addBoundsFrames(api, router, bounds);
    }

    const connectors: Array<{ index: number; connector: ConnRef; edge: AvoidEdge }> = [];
    for (const edge of usable) {
      const source = refs.get(edge.from)!;
      const target = refs.get(edge.to)!;
      const sourceEnd = new api.ConnEnd(source.shape, source.ports.get(edge.fromPort ?? "") ?? PIN_CLASS);
      const targetEnd = new api.ConnEnd(target.shape, target.ports.get(edge.toPort ?? "") ?? PIN_CLASS);
      let connector: ConnRef;
      try {
        connector = new api.ConnRef(router, sourceEnd, targetEnd);
      } finally {
        api.destroy(sourceEnd);
        api.destroy(targetEnd);
      }
      connector.setRoutingType(api.ConnType_Orthogonal);
      connectors.push({ index: edge.index, connector, edge });
    }

    router.processTransaction();

    const routes = new Map<number, RenderPoint[]>();
    for (const { index, connector, edge } of connectors) {
      // The display route's points are borrowed from the WASM heap, never destroyed.
      const displayRoute = connector.displayRoute();
      const points: RenderPoint[] = [];
      for (let i = 0; i < displayRoute.size(); i++) {
        const point = displayRoute.get_ps(i);
        points.push({ x: point.x, y: point.y });
      }
      const source = refs.get(edge.from)!;
      const target = refs.get(edge.to)!;
      const sourceShapeData = shapes.get(edge.from)!;
      const targetShapeData = shapes.get(edge.to)!;
      const hasPort =
        (edge.fromPort !== undefined && source.ports.has(edge.fromPort)) ||
        (edge.toPort !== undefined && target.ports.has(edge.toPort));
      // With no path between the ends libavoid draws a straight line between them; that is no route.
      const route = cleanRoute(points, hasPort);
      if (route && orthogonal(route)) {
        const sourcePort = sourceShapeData.ports?.find((port) => port.id === edge.fromPort);
        const targetPort = targetShapeData.ports?.find((port) => port.id === edge.toPort);
        if (sourcePort) {
          alignPortFace(route, 0, 1, sourceShapeData.box, sourcePort);
        }
        if (targetPort) {
          alignPortFace(route, route.length - 1, route.length - 2, targetShapeData.box, targetPort);
        }
        routes.set(index, route);
      }
    }
    const obstacles = new Map<string, RoutingObstacle>();
    for (const [id, shape] of shapes) {
      obstacles.set(id, routingObstacle(shape));
    }
    const ends = new Map<number, [string, string]>();
    for (const edge of usable) {
      ends.set(edge.index, [edge.from, edge.to]);
    }
    return straightenJogs(routes, obstacles, ends, bounds);
  } catch (error) {
    reportAvoidFailure("routing failed", error);
    return undefined;
  } finally {
    api.destroy(router);
  }
}

interface OrthogonalSegment {
  axis: "horizontal" | "vertical";
  direction: -1 | 1;
  length: number;
}

interface JogShift {
  points: [number, number];
  movedSegment: number;
  changedSegment: number;
  mergedSegment: [number, number];
  delta: RenderPoint;
}

/** Straightens short Z-jogs without losing clearance or adding wire crossings. */
export function straightenJogs(
  routes: Map<number, RenderPoint[]>,
  obstacles: Map<string, RoutingObstacle>,
  ends: Map<number, [string, string]>,
  bounds?: Box,
): Map<number, RenderPoint[]> {
  const straightened = new Map<number, RenderPoint[]>();
  for (const [index, route] of routes) {
    straightened.set(index, route.map(({ x, y }) => ({ x, y })));
  }

  while (true) {
    let changed = false;
    for (const [index, route] of straightened) {
      for (let jog = 1; jog + 2 < route.length; jog++) {
        const shifts = jogShifts(route, jog);
        shifts.sort(
          (first, second) =>
            segmentLength(route[first.movedSegment], route[first.movedSegment + 1]) -
            segmentLength(route[second.movedSegment], route[second.movedSegment + 1]),
        );
        for (const shift of shifts) {
          const candidate = shiftedRoute(route, shift);
          if (!candidate || !legalShift(index, route, candidate, shift, { routes: straightened, obstacles, ends, bounds })) {
            continue;
          }
          straightened.set(index, compactRoute(candidate));
          changed = true;
          break;
        }
        if (changed) {
          break;
        }
      }
      if (changed) {
        break;
      }
    }
    if (!changed) {
      return straightened;
    }
  }
}

function jogShifts(route: RenderPoint[], jog: number): JogShift[] {
  const previous = orthogonalSegment(route[jog - 1], route[jog]);
  const short = orthogonalSegment(route[jog], route[jog + 1]);
  const next = orthogonalSegment(route[jog + 1], route[jog + 2]);
  if (
    !previous ||
    !short ||
    !next ||
    short.length >= MIN_JOG ||
    previous.axis !== next.axis ||
    previous.axis === short.axis ||
    previous.direction !== next.direction
  ) {
    return [];
  }

  const delta = { x: route[jog + 1].x - route[jog].x, y: route[jog + 1].y - route[jog].y };
  const shifts: JogShift[] = [];
  if (jog > 1) {
    shifts.push({
      points: [jog - 1, jog],
      movedSegment: jog - 1,
      changedSegment: jog - 2,
      mergedSegment: [jog - 1, jog + 2],
      delta,
    });
  }
  if (jog + 2 < route.length - 1) {
    shifts.push({
      points: [jog + 1, jog + 2],
      movedSegment: jog + 1,
      changedSegment: jog + 2,
      mergedSegment: [jog - 1, jog + 2],
      delta: { x: -delta.x, y: -delta.y },
    });
  }
  return shifts;
}

function shiftedRoute(route: RenderPoint[], shift: JogShift): RenderPoint[] {
  return route.map((point, index) =>
    shift.points.includes(index)
      ? { x: point.x + shift.delta.x, y: point.y + shift.delta.y }
      : { x: point.x, y: point.y },
  );
}

/** A RoutingScene is what a jog must respect: the other routes, the obstacles, each route's ends and the bounds. */
interface RoutingScene {
  routes: Map<number, RenderPoint[]>;
  obstacles: Map<string, RoutingObstacle>;
  ends: Map<number, [string, string]>;
  bounds?: Box;
}

function legalShift(
  index: number,
  route: RenderPoint[],
  candidate: RenderPoint[],
  shift: JogShift,
  scene: RoutingScene,
): boolean {
  const { bounds } = scene;
  if (bounds && shift.points.some((point) => !inside(candidate[point], bounds))) {
    return false;
  }
  for (const segmentIndex of [shift.movedSegment, shift.changedSegment]) {
    const before = orthogonalSegment(route[segmentIndex], route[segmentIndex + 1]);
    const after = orthogonalSegment(candidate[segmentIndex], candidate[segmentIndex + 1]);
    if (!before || !after || before.axis !== after.axis || before.direction !== after.direction) {
      return false;
    }
    if (
      (segmentIndex === 0 || segmentIndex === route.length - 2) &&
      after.length < Math.min(before.length, CLEARANCE)
    ) {
      return false;
    }
    if (crossesObstacle(index, candidate[segmentIndex], candidate[segmentIndex + 1], scene.obstacles, scene.ends)) {
      return false;
    }
    for (const [otherIndex, other] of scene.routes) {
      if (
        otherIndex !== index &&
        other.slice(1).some((point, otherSegment) =>
          lanesTooClose(
            candidate[segmentIndex],
            candidate[segmentIndex + 1],
            other[otherSegment],
            point,
          ),
        )
      ) {
        return false;
      }
    }
  }
  const [mergeStart, mergeEnd] = shift.mergedSegment;
  const merged = orthogonalSegment(candidate[mergeStart], candidate[mergeEnd]);
  if (!merged) {
    return false;
  }
  if (
    bounds &&
    (!inside(candidate[mergeStart], bounds) || !inside(candidate[mergeEnd], bounds))
  ) {
    return false;
  }
  if (crossesObstacle(index, candidate[mergeStart], candidate[mergeEnd], scene.obstacles, scene.ends)) {
    return false;
  }
  if (
    (mergeStart === 0 &&
      merged.length < Math.min(segmentLength(route[0], route[1]), CLEARANCE)) ||
    (mergeEnd === route.length - 1 &&
      merged.length < Math.min(segmentLength(route.at(-2)!, route.at(-1)!), CLEARANCE))
  ) {
    return false;
  }
  for (const [otherIndex, other] of scene.routes) {
    if (
      otherIndex !== index &&
      other.slice(1).some((point, otherSegment) =>
        lanesTooClose(
          candidate[mergeStart],
          candidate[mergeEnd],
          other[otherSegment],
          point,
        ),
      )
    ) {
      return false;
    }
  }
  return !addsCrossings(index, route, candidate, scene.routes);
}

function crossesObstacle(
  route: number,
  a: RenderPoint,
  b: RenderPoint,
  obstacles: Map<string, RoutingObstacle>,
  ends: Map<number, [string, string]>,
): boolean {
  const routeEnds: string[] = ends.get(route) ?? [];
  for (const [id, obstacle] of obstacles) {
    const box = routeEnds.includes(id) ? obstacle.raw : obstacle.routing;
    if (crossesInterior(a, b, box)) {
      return true;
    }
  }
  return false;
}

function addsCrossings(
  index: number,
  route: RenderPoint[],
  candidate: RenderPoint[],
  routes: Map<number, RenderPoint[]>,
): boolean {
  for (const [otherIndex, other] of routes) {
    if (otherIndex !== index && properCrossings(candidate, other) > properCrossings(route, other)) {
      return true;
    }
  }
  return false;
}

function properCrossings(route: RenderPoint[], other: RenderPoint[]): number {
  let crossings = 0;
  for (let first = 1; first < route.length; first++) {
    for (let second = 1; second < other.length; second++) {
      if (properlyCrosses(route[first - 1], route[first], other[second - 1], other[second])) {
        crossings++;
      }
    }
  }
  return crossings;
}

function properlyCrosses(a: RenderPoint, b: RenderPoint, c: RenderPoint, d: RenderPoint): boolean {
  const first = orthogonalSegment(a, b);
  const second = orthogonalSegment(c, d);
  if (!first || !second || first.axis === second.axis) {
    return false;
  }
  const horizontalStart = first.axis === "horizontal" ? a : c;
  const horizontalEnd = first.axis === "horizontal" ? b : d;
  const verticalStart = first.axis === "vertical" ? a : c;
  const verticalEnd = first.axis === "vertical" ? b : d;
  const x = verticalStart.x;
  const y = horizontalStart.y;
  return (
    x > Math.min(horizontalStart.x, horizontalEnd.x) &&
    x < Math.max(horizontalStart.x, horizontalEnd.x) &&
    y > Math.min(verticalStart.y, verticalEnd.y) &&
    y < Math.max(verticalStart.y, verticalEnd.y)
  );
}

function orthogonalSegment(a: RenderPoint, b: RenderPoint): OrthogonalSegment | undefined {
  if (a.x === b.x && a.y !== b.y) {
    return { axis: "vertical", direction: Math.sign(b.y - a.y) as -1 | 1, length: Math.abs(b.y - a.y) };
  }
  if (a.y === b.y && a.x !== b.x) {
    return { axis: "horizontal", direction: Math.sign(b.x - a.x) as -1 | 1, length: Math.abs(b.x - a.x) };
  }
  return undefined;
}

function segmentLength(a: RenderPoint, b: RenderPoint): number {
  return Math.abs(b.x - a.x) + Math.abs(b.y - a.y);
}

function inside(point: RenderPoint, bounds: Box): boolean {
  return (
    point.x >= bounds.x &&
    point.y >= bounds.y &&
    point.x <= bounds.x + bounds.width &&
    point.y <= bounds.y + bounds.height
  );
}

function crossesInterior(a: RenderPoint, b: RenderPoint, box: Box): boolean {
  if (a.y === b.y) {
    return (
      a.y > box.y &&
      a.y < box.y + box.height &&
      Math.max(Math.min(a.x, b.x), box.x) < Math.min(Math.max(a.x, b.x), box.x + box.width)
    );
  }
  return (
    a.x > box.x &&
    a.x < box.x + box.width &&
    Math.max(Math.min(a.y, b.y), box.y) < Math.min(Math.max(a.y, b.y), box.y + box.height)
  );
}

function lanesTooClose(a: RenderPoint, b: RenderPoint, c: RenderPoint, d: RenderPoint): boolean {
  const first = orthogonalSegment(a, b);
  const second = orthogonalSegment(c, d);
  if (!first || !second || first.axis !== second.axis) {
    return false;
  }
  if (first.axis === "horizontal") {
    return (
      Math.abs(a.y - c.y) < NUDGING &&
      Math.min(Math.max(a.x, b.x), Math.max(c.x, d.x)) >
        Math.max(Math.min(a.x, b.x), Math.min(c.x, d.x))
    );
  }
  return (
    Math.abs(a.x - c.x) < NUDGING &&
    Math.min(Math.max(a.y, b.y), Math.max(c.y, d.y)) >
      Math.max(Math.min(a.y, b.y), Math.min(c.y, d.y))
  );
}

/** Removes zero-length and same-direction collinear points from an orthogonal route. */
export function compactRoute(route: RenderPoint[]): RenderPoint[] {
  const compacted: RenderPoint[] = [];
  for (const point of route) {
    if (compacted.at(-1)?.x === point.x && compacted.at(-1)?.y === point.y) {
      continue;
    }
    while (compacted.length >= 2) {
      const previous = orthogonalSegment(compacted.at(-2)!, compacted.at(-1)!);
      const next = orthogonalSegment(compacted.at(-1)!, point);
      if (!previous || !next || previous.axis !== next.axis || previous.direction !== next.direction) {
        break;
      }
      compacted.pop();
    }
    compacted.push(point);
  }
  return compacted;
}

function addBoundsFrames(
  api: Avoid,
  router: InstanceType<Avoid["Router"]>,
  bounds: Box,
): ShapeRef[] {
  const thickness = Math.max(bounds.width, bounds.height, CLEARANCE);
  const horizontalWidth = bounds.width + 2 * thickness;
  const verticalHeight = bounds.height + 2 * thickness;
  const frames: Box[] = [
    {
      x: bounds.x - thickness,
      y: bounds.y - CLEARANCE - thickness,
      width: horizontalWidth,
      height: thickness,
    },
    {
      x: bounds.x - thickness,
      y: bounds.y + bounds.height + CLEARANCE,
      width: horizontalWidth,
      height: thickness,
    },
    {
      x: bounds.x - CLEARANCE - thickness,
      y: bounds.y - thickness,
      width: thickness,
      height: verticalHeight,
    },
    {
      x: bounds.x + bounds.width + CLEARANCE,
      y: bounds.y - thickness,
      width: thickness,
      height: verticalHeight,
    },
  ];
  return frames.map((box) => {
    const center = new api.Point(box.x + box.width / 2, box.y + box.height / 2);
    const rectangle = new api.Rectangle(center, box.width, box.height);
    try {
      return new api.ShapeRef(router, rectangle);
    } finally {
      api.destroy(rectangle);
      api.destroy(center);
    }
  });
}

// portPoint is where a connector meets a port: the square's outer face, or the border itself at a flush pin.
function portPoint(box: Box, port: AvoidPort): RenderPoint {
  return port.flush === true ? portCenter(box, port) : portFace(box, port);
}

// squaresOn reports a side with a port square on it, which the routing box grows over.
function squaresOn(shapeData: AvoidShape, side: PortPosition["side"]): boolean {
  return shapeData.ports?.some((port) => port.side === side && port.flush !== true) ?? false;
}

function shapeRoutingBox(shapeData: AvoidShape): Box {
  const box = shapeData.box;
  const portsOn = (side: PortPosition["side"]) => squaresOn(shapeData, side);
  const westGrowth = portsOn("west") ? PORT_SIZE / 2 : 0;
  const eastGrowth = portsOn("east") ? PORT_SIZE / 2 : 0;
  const northGrowth = portsOn("north") ? PORT_SIZE / 2 : 0;
  const southGrowth = portsOn("south") ? PORT_SIZE / 2 : 0;
  return {
    x: box.x - westGrowth,
    y: box.y - northGrowth,
    width: box.width + westGrowth + eastGrowth,
    height: box.height + northGrowth + southGrowth,
  };
}

/** Builds the routing geometry shared by libavoid and route simplification. */
export function routingObstacle(shapeData: AvoidShape): RoutingObstacle {
  const box = shapeRoutingBox(shapeData);
  return {
    routing: {
      x: box.x - CLEARANCE,
      y: box.y - CLEARANCE,
      width: box.width + 2 * CLEARANCE,
      height: box.height + 2 * CLEARANCE,
    },
    raw: shapeData.box,
  };
}

export interface RoutingPinPosition {
  id?: string;
  side: PortPosition["side"];
  x: number;
  y: number;
}

/** Computes bounded libavoid portions for a shape's generic and named pins. */
export function routingPinPositions(shapeData: AvoidShape): RoutingPinPosition[] {
  const box = shapeData.box;
  const routingBox = shapeRoutingBox(shapeData);
  const offsets = [0.25, 0.5, 0.75] as const;
  const generic: RoutingPinPosition[] = [
    ...offsets.map((offset) => ({ side: "north" as const, x: box.x + box.width * offset, y: box.y })),
    ...offsets.map((offset) => ({
      side: "east" as const,
      x: box.x + box.width,
      y: box.y + box.height * offset,
    })),
    ...offsets.map((offset) => ({
      side: "south" as const,
      x: box.x + box.width * offset,
      y: box.y + box.height,
    })),
    ...offsets.map((offset) => ({ side: "west" as const, x: box.x, y: box.y + box.height * offset })),
  ];
  const named = (shapeData.ports ?? []).map((port) => ({
    id: port.id,
    side: port.side,
    ...portPoint(box, port),
  }));
  const portion = (value: number): number => Math.max(0, Math.min(1, value));
  const genericPins = generic.map(({ side, x, y }) => {
    switch (side) {
      case "north":
        return {
          side,
          x: portion((x - routingBox.x) / routingBox.width),
          y: squaresOn(shapeData, side)
            ? portion((box.y - routingBox.y) / routingBox.height)
            : 0,
        };
      case "east":
        return {
          side,
          x: squaresOn(shapeData, side)
            ? portion((box.x + box.width - routingBox.x) / routingBox.width)
            : 1,
          y: portion((y - routingBox.y) / routingBox.height),
        };
      case "south":
        return {
          side,
          x: portion((x - routingBox.x) / routingBox.width),
          y: squaresOn(shapeData, side)
            ? portion((box.y + box.height - routingBox.y) / routingBox.height)
            : 1,
        };
      case "west":
        return {
          side,
          x: squaresOn(shapeData, side)
            ? portion((box.x - routingBox.x) / routingBox.width)
            : 0,
          y: portion((y - routingBox.y) / routingBox.height),
        };
    }
  });
  const namedPins = named.map(({ id, side, x, y }) => {
    switch (side) {
      case "north":
        return { id, side, x: portion((x - routingBox.x) / routingBox.width), y: 0 };
      case "east":
        return { id, side, x: 1, y: portion((y - routingBox.y) / routingBox.height) };
      case "south":
        return { id, side, x: portion((x - routingBox.x) / routingBox.width), y: 1 };
      case "west":
        return { id, side, x: 0, y: portion((y - routingBox.y) / routingBox.height) };
    }
  });
  // libavoid attaches to neither of two pins at one point: a generic pin
  // under a named one (a flush pin at a quarter, half or three quarters) goes.
  const uncovered = genericPins.filter(
    (pin) => !namedPins.some((named) => named.side === pin.side && named.x === pin.x && named.y === pin.y),
  );
  return [...uncovered, ...namedPins];
}

function strictlyInside(point: RenderPoint, box: Box): boolean {
  return point.x > box.x && point.x < box.x + box.width && point.y > box.y && point.y < box.y + box.height;
}

// addShape is a box as a routing obstacle, with twelve proportional pins spread
// over its sides for connectors to attach at.
function addShape(
  api: Avoid,
  router: InstanceType<Avoid["Router"]>,
  shapeData: AvoidShape,
  exclusive: boolean,
  allocatePortClass: () => number,
  walls: Box[],
): ShapePins {
  const routingBox = shapeRoutingBox(shapeData);
  const center = new api.Point(routingBox.x + routingBox.width / 2, routingBox.y + routingBox.height / 2);
  const rectangle = new api.Rectangle(center, routingBox.width, routingBox.height);
  let shape: ShapeRef;
  try {
    shape = new api.ShapeRef(router, rectangle);
  } finally {
    api.destroy(rectangle);
    api.destroy(center);
  }

  const direction = {
    north: api.ConnDirUp,
    east: api.ConnDirRight,
    south: api.ConnDirDown,
    west: api.ConnDirLeft,
  };
  const ports = new Map<string, number>();
  const pins = routingPinPositions(shapeData);
  const walled = (pin: RoutingPinPosition): boolean =>
    pin.id === undefined &&
    walls.some((wall) =>
      strictlyInside({ x: routingBox.x + pin.x * routingBox.width, y: routingBox.y + pin.y * routingBox.height }, wall),
    );
  const open = pins.filter((pin) => !walled(pin));
  // A shape walled in on every side keeps its pins: the router has to attach somewhere.
  for (const pinPosition of open.some((pin) => pin.id === undefined) ? open : pins) {
    const named = pinPosition.id !== undefined;
    const classId = named ? allocatePortClass() : PIN_CLASS;
    const pin = new api.ShapeConnectionPin(
      shape,
      classId,
      pinPosition.x,
      pinPosition.y,
      true,
      0,
      direction[pinPosition.side],
    );
    pin.setExclusive(named ? false : exclusive);
    if (pinPosition.id !== undefined) {
      ports.set(pinPosition.id, classId);
    }
  }
  return { shape, ports };
}

// cleanRoute keeps port-face coordinates exact and drops doubled points and mid-segment bends.
function cleanRoute(points: RenderPoint[], preservePortFaces = false): RenderPoint[] | undefined {
  const normalized: RenderPoint[] = [];
  for (const point of points) {
    const next = preservePortFaces ? { x: point.x, y: point.y } : { x: snap(point.x), y: snap(point.y) };
    const last = normalized.at(-1);
    if (last?.x !== next.x || last?.y !== next.y) {
      normalized.push(next);
    }
  }
  const clean: RenderPoint[] = [];
  for (const point of normalized) {
    while (clean.length >= 2 && collinear(clean.at(-2)!, clean.at(-1)!, point)) {
      clean.pop();
    }
    const last = clean.at(-1);
    if (last?.x !== point.x || last?.y !== point.y) {
      clean.push(point);
    }
  }
  return clean.length >= 2 ? clean : undefined;
}

function alignPortFace(route: RenderPoint[], pointIndex: number, adjacentIndex: number, box: Box, port: AvoidPort): void {
  const face = portPoint(box, port);
  route[pointIndex] = face;
  const adjacent = route[adjacentIndex];
  const vertical = port.side === "north" || port.side === "south";
  const actual = vertical ? adjacent.x : adjacent.y;
  const expected = vertical ? face.x : face.y;
  const tolerance = Number.EPSILON * Math.max(1, Math.abs(actual), Math.abs(expected)) * 4;
  if (Math.abs(actual - expected) <= tolerance) {
    route[adjacentIndex] = vertical ? { ...adjacent, x: expected } : { ...adjacent, y: expected };
  }
}

function orthogonal(points: RenderPoint[]): boolean {
  return points.every((point, i) => i === 0 || point.x === points[i - 1].x || point.y === points[i - 1].y);
}

function collinear(a: RenderPoint, b: RenderPoint, c: RenderPoint): boolean {
  return (a.x === b.x && b.x === c.x) || (a.y === b.y && b.y === c.y);
}
