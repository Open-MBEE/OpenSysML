// The landing page's hero: a scene's model as OpenSysML shows it. A diagram scene is the engine's
// DOT form of the view, drawn by Graphviz in the page and animated by the trace of the run.
import type { RenderPoint } from "../protocol";
import type { Box } from "../webview/layout";
import type { Connection } from "@openmbee/opensysml/browser";
import { connectModule, moduleUrls } from "./connect";
import { debugSteps, runAction, runClock, stateIdOf, type Assignment, type BehaviorRun, type DebugStep, type LandingModel } from "./model";
import { download, exportFrame, exportSvg, rasterSize, rasterize } from "./export";
import { emptyDrawing, graphDrawing, layoutDot, type GraphDrawing } from "./graphviz";
import { mountPlot } from "./plot";
import { quantityText } from "./present";
import { SCENES, chooseScene, type Scene, type SceneAction, type SceneClock, type SceneDiagram } from "./scene";
import { message, mountShell, shortName, type Mounted, type MountOptions } from "./shell";
import { mountTable } from "./table";
import { wireTabs } from "./tabs";
import { ZOOM_STEP, pannedView, pinchedView, refittedView, zoomOf, zoomedView, type View } from "./zoom";

const SVG_NS = "http://www.w3.org/2000/svg";
/** How far a pointer travels before a press on the zoomed stage becomes a pan. */
const DRAG_SLOP = 4;
const MAX_SCALE = 1.6;
const HOP = 1000;

declare global {
  interface Window {
    /** Mounts the hero on `root`, opening on `scene` when given, else on one chosen for the visit. */
    osmlMountDiagram?(root: HTMLElement, scene?: Scene): void;
    __osmlDiagram?: Mounted;
    document$?: { subscribe(next: () => void): { unsubscribe(): void } };
  }
}

// mount draws a scene as a diagram: the engine's DOT form of the view, drawn by Graphviz.
function mount(root: HTMLElement, scene: Scene, form: SceneDiagram, options: MountOptions): Mounted {
  const hero = root.closest<HTMLElement>(".osml-hero") ?? root;
  const stage = root.querySelector<HTMLElement>("[data-osml-stage]")!;
  const runBtn = root.querySelector<HTMLButtonElement>("[data-osml-run]")!;
  const debugBtn = root.querySelector<HTMLButtonElement>("[data-osml-debug]")!;
  const downloadBtn = root.querySelector<HTMLButtonElement>("[data-osml-download]")!;
  const zoomBar = stage.querySelector<HTMLElement>("[data-osml-zoom]")!;
  const zoomInBtn = zoomBar.querySelector<HTMLButtonElement>("[data-osml-zoom-in]")!;
  const zoomOutBtn = zoomBar.querySelector<HTMLButtonElement>("[data-osml-zoom-out]")!;
  const zoomFitBtn = zoomBar.querySelector<HTMLButtonElement>("[data-osml-zoom-fit]")!;
  const debugPanel = root.querySelector<HTMLElement>("[data-osml-debugger]")!;
  const backBtn = debugPanel.querySelector<HTMLButtonElement>("[data-osml-step-back]")!;
  const playBtn = debugPanel.querySelector<HTMLButtonElement>("[data-osml-play]")!;
  const stepBtn = debugPanel.querySelector<HTMLButtonElement>("[data-osml-step]")!;
  const speedSel = debugPanel.querySelector<HTMLSelectElement>("[data-osml-speed]")!;
  const nowEl = debugPanel.querySelector<HTMLElement>("[data-osml-debug-now]")!;
  const traceEl = debugPanel.querySelector<HTMLOListElement>("[data-osml-debug-trace]")!;
  debugBtn.setAttribute("aria-expanded", "false");
  debugBtn.textContent = "Debug the run";
  debugPanel.hidden = true;
  traceEl.replaceChildren();
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  const ac = new AbortController();
  const { signal } = ac;
  const on = <K extends keyof HTMLElementEventMap>(
    target: HTMLElement | Document | Window | SVGElement,
    type: K,
    listener: (event: HTMLElementEventMap[K]) => void,
  ): void => target.addEventListener(type, listener as EventListener, { signal });

  const svg = document.createElementNS(SVG_NS, "svg");
  svg.setAttribute("class", "osml-diagram");
  svg.setAttribute("role", "group");
  svg.setAttribute("aria-label", scene.description);
  // Zoomed in, the drawing is clipped to the stage so it does not run over the hero's copy.
  const clip = document.createElementNS(SVG_NS, "clipPath");
  clip.id = "osml-stage-clip";
  const clipRect = document.createElementNS(SVG_NS, "rect");
  clip.append(clipRect);
  const defs = document.createElementNS(SVG_NS, "defs");
  defs.append(clip);
  const viewport = document.createElementNS(SVG_NS, "g");
  const content = document.createElementNS(SVG_NS, "g");
  viewport.append(content);
  svg.append(defs, viewport);
  hero.append(svg);

  const shell = mountShell(root, scene, options, {
    adopt,
    busy: () => rerunning !== undefined,
    reset: () => undefined,
    reprogram: () => forgetRun(),
    syncControls: () => syncDebugControls(),
  });
  const { status, engine, runnable } = shell;
  let model = shell.model;
  let drawing: GraphDrawing = emptyDrawing();
  let view: View = { x: 0, y: 0, scale: 1 };
  // The view that shows the whole diagram, and the stage it fills, in hero pixels; `view` zooms from it.
  let fitView: View = view;
  let stageBox: Box = { x: 0, y: 0, width: 0, height: 0 };
  let generation = 0;
  let laidOut = false;
  let liveNode: string | undefined;
  let liveEdge: number | undefined;
  let token: SVGCircleElement | undefined;

  const idOf = (state: string): string | undefined => stateIdOf(model, state);

  // fit centres the diagram in the stage, scaled to the stage's width up to MAX_SCALE,
  // and keeps the visitor's zoom relative to that.
  function fit(): void {
    const heroRect = hero.getBoundingClientRect();
    const stageRect = stage.getBoundingClientRect();
    const scale = Math.min(MAX_SCALE, stageRect.width / drawing.width);
    const height = Math.ceil(drawing.height * scale);
    if (stage.style.height !== `${height}px`) {
      stage.style.height = `${height}px`;
    }
    const sized = stage.getBoundingClientRect();
    const nextStage = { x: sized.left - heroRect.left, y: sized.top - heroRect.top, width: sized.width, height: sized.height };
    const nextFit = {
      scale,
      x: nextStage.x + (nextStage.width - drawing.width * scale) / 2,
      y: nextStage.y,
    };
    view = stageBox.width > 0 ? refittedView(view, fitView, stageBox, nextFit, nextStage) : nextFit;
    fitView = nextFit;
    stageBox = nextStage;
  }

  function zoom(): number {
    return zoomOf(view, fitView);
  }

  // applyView draws the content at `view`, clipped to the stage once zoomed in.
  function applyView(): void {
    content.setAttribute("transform", `translate(${view.x} ${view.y}) scale(${view.scale})`);
    const zoomed = zoom() > 1 + 1e-6;
    clipRect.setAttribute("x", String(stageBox.x));
    clipRect.setAttribute("y", String(stageBox.y));
    clipRect.setAttribute("width", String(stageBox.width));
    clipRect.setAttribute("height", String(stageBox.height));
    if (zoomed) {
      viewport.setAttribute("clip-path", `url(#${clip.id})`);
    } else {
      viewport.removeAttribute("clip-path");
    }
    stage.classList.toggle("osml-schematic__stage--zoomed", zoomed);
    zoomBar.hidden = !laidOut;
    zoomInBtn.disabled = zoomedView(view, fitView, stageBox, view.scale * ZOOM_STEP, stageCentre()).scale === view.scale;
    zoomOutBtn.disabled = !zoomed;
    zoomFitBtn.disabled = !zoomed;
  }

  function stageCentre(): RenderPoint {
    return { x: stageBox.x + stageBox.width / 2, y: stageBox.y + stageBox.height / 2 };
  }

  function setView(next: View): void {
    if (next.x === view.x && next.y === view.y && next.scale === view.scale) {
      return;
    }
    view = next;
    applyView();
  }

  // heroPoint is a pointer's position in hero pixels, the space `view` is in.
  function heroPoint(event: { clientX: number; clientY: number }): RenderPoint {
    const rect = hero.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  }

  function inStage(at: RenderPoint): boolean {
    return (
      at.x >= stageBox.x && at.x <= stageBox.x + stageBox.width && at.y >= stageBox.y && at.y <= stageBox.y + stageBox.height
    );
  }

  function groupOf(id: string): SVGGElement | null {
    return content.querySelector<SVGGElement>(`g.opensysml-node[data-opensysml-id="${CSS.escape(id)}"]`);
  }

  function syncClasses(): void {
    for (const group of content.querySelectorAll<SVGGElement>("g.opensysml-node")) {
      group.classList.toggle("is-live", group.dataset.opensysmlId === liveNode);
    }
    for (const group of content.querySelectorAll<SVGGElement>("g.opensysml-edge")) {
      group.classList.toggle("is-live", liveEdge !== undefined && Number(group.dataset.edge) === liveEdge);
    }
  }

  // The values an action run has assigned so far, each written under the node that assigned it.
  let shownValues: readonly Assignment[] = [];

  function syncValues(): void {
    for (const label of content.querySelectorAll("text.osml-value")) {
      label.remove();
    }
    for (const value of shownValues) {
      const id = idOf(value.at);
      const shape = id === undefined ? null : groupOf(id)?.querySelector<SVGGraphicsElement>(".shape");
      if (!shape) {
        continue;
      }
      const box = shape.getBBox();
      const label = document.createElementNS(SVG_NS, "text");
      label.setAttribute("class", "osml-value");
      label.setAttribute("x", String(box.x + box.width / 2));
      label.setAttribute("y", String(box.y + box.height + 14));
      label.setAttribute("text-anchor", "middle");
      label.textContent = `${value.feature} = ${value.value}`;
      shape.parentElement?.append(label);
    }
  }

  function showValues(values: readonly Assignment[]): void {
    shownValues = values;
    syncValues();
  }

  // draw shows the drawing at the fitted view, with whatever the run has lit and written on it.
  function draw(): void {
    content.replaceChildren(drawing.group);
    if (token) {
      drawing.group.append(token);
    }
    applyView();
    syncClasses();
    syncValues();
  }

  function settle(): void {
    if (!laidOut) {
      return;
    }
    fit();
    applyView();
  }

  // relayOut has Graphviz lay out the model's DOT form and draws it; a newer model's layout supersedes an older one's.
  function relayOut(): void {
    const mine = ++generation;
    const shown = model;
    void layoutDot(shown.dot).then(
      (svgText) => {
        if (mine !== generation || signal.aborted) {
          return;
        }
        drawing = graphDrawing(svgText, shown.render.edges);
        laidOut = true;
        root.classList.add("osml-schematic--drawn");
        fit();
        draw();
      },
      (error: unknown) => {
        if (mine === generation) {
          status(`Graphviz could not draw the diagram (${message(error)}).`, true);
        }
      },
    );
  }

  // ---- the model ----

  // adopt redraws a model the shell read.
  function adopt(next: LandingModel): void {
    model = next;
    shownValues = [];
    relayOut();
    forgetRun();
  }

  // forgetRun drops a debugger run that belongs to another model or program; an open panel runs afresh.
  function forgetRun(): void {
    if (debugPanel.hidden) {
      run = undefined;
      showValues([]);
    } else if (rerunning === undefined) {
      void rerun(-1);
    } else {
      rerunStale = true;
    }
  }

  // ---- zooming and panning ----

  hero.addEventListener(
    "wheel",
    (event) => {
      const at = heroPoint(event);
      if (!laidOut || !(event.ctrlKey || event.metaKey) || !inStage(at)) {
        return;
      }
      event.preventDefault();
      const notches = event.deltaMode === WheelEvent.DOM_DELTA_PIXEL ? event.deltaY / 100 : event.deltaY;
      setView(zoomedView(view, fitView, stageBox, view.scale * Math.pow(ZOOM_STEP, -notches), at));
    },
    { signal, passive: false },
  );
  on(zoomInBtn, "click", () => setView(zoomedView(view, fitView, stageBox, view.scale * ZOOM_STEP, stageCentre())));
  on(zoomOutBtn, "click", () => setView(zoomedView(view, fitView, stageBox, view.scale / ZOOM_STEP, stageCentre())));
  on(zoomFitBtn, "click", () => setView(fitView));

  // A press on the stage pans the zoomed view; two fingers pinch it.
  const fingers = new Map<number, RenderPoint>();
  let pan: { view: View; fingers: Map<number, RenderPoint>; moved: boolean } | undefined;
  const restartPan = (): void => {
    pan = fingers.size > 0 ? { view, fingers: new Map(fingers), moved: pan?.moved ?? false } : undefined;
    stage.classList.toggle("osml-schematic__stage--panning", pan?.moved === true);
  };
  on(stage, "pointerdown", (event) => {
    if (!laidOut || event.button !== 0 || zoomBar.contains(event.target as Node)) {
      return;
    }
    fingers.set(event.pointerId, heroPoint(event));
    stage.setPointerCapture(event.pointerId);
    restartPan();
    if (zoom() > 1 || fingers.size > 1) {
      event.preventDefault();
    }
  });
  on(stage, "pointermove", (event) => {
    const from = pan?.fingers.get(event.pointerId);
    if (!pan || !from) {
      return;
    }
    const to = heroPoint(event);
    fingers.set(event.pointerId, to);
    const ids = [...pan.fingers.keys()];
    if (ids.length >= 2) {
      const pair = (points: Map<number, RenderPoint>): [RenderPoint, RenderPoint] => [points.get(ids[0])!, points.get(ids[1])!];
      pan.moved = true;
      setView(pinchedView(pan.view, fitView, stageBox, pair(pan.fingers), pair(fingers)));
    } else if (zoom() > 1) {
      if (!pan.moved && Math.hypot(to.x - from.x, to.y - from.y) < DRAG_SLOP) {
        return;
      }
      pan.moved = true;
      setView(pannedView(pan.view, fitView, stageBox, to.x - from.x, to.y - from.y));
    }
    stage.classList.toggle("osml-schematic__stage--panning", pan.moved);
  });
  const liftFinger = (event: PointerEvent): void => {
    if (fingers.delete(event.pointerId)) {
      restartPan();
    }
  };
  on(stage, "pointerup", liftFinger);
  on(stage, "pointercancel", liftFinger);

  // ---- saving the drawing ----

  on(downloadBtn, "click", async () => {
    if (!laidOut) {
      return;
    }
    downloadBtn.disabled = true;
    try {
      const extent = content.getBBox();
      const frame = exportFrame({ origin: { x: extent.x, y: extent.y }, width: extent.width, height: extent.height });
      const size = rasterSize(frame);
      const heroStyle = getComputedStyle(hero);
      const backdrop = {
        from: heroStyle.getPropertyValue("--osml-hero-from").trim() || "#1a237e",
        to: heroStyle.getPropertyValue("--osml-hero-to").trim() || "#303f9f",
      };
      const exported = exportSvg(content, frame, size, backdrop, (element) => element === token);
      download(await rasterize(exported), form.pngName);
    } catch (error: unknown) {
      status(`Could not save the diagram: ${message(error)}.`, true);
    } finally {
      downloadBtn.disabled = false;
    }
  });

  // ---- running the model ----

  function delay(ms: number): Promise<void> {
    return new Promise((resolve) => setTimeout(resolve, ms));
  }

  // Each move of the token takes a new motion number; an older travel stops where it is.
  let motion = 0;

  function travel(index: number, forward: boolean, duration = HOP): Promise<void> {
    const mine = ++motion;
    return new Promise((resolve) => {
      let began: number | undefined;
      const step = (now: number): void => {
        const line = content.querySelector<SVGGeometryElement>(`g.opensysml-edge[data-edge="${index}"] .line`);
        if (signal.aborted || mine !== motion || !line || !token) {
          resolve();
          return;
        }
        began ??= now;
        const t = Math.min(1, (now - began) / duration);
        const eased = t < 0.5 ? 2 * t * t : 1 - Math.pow(-2 * t + 2, 2) / 2;
        const at = line.getPointAtLength(line.getTotalLength() * (forward ? eased : 1 - eased));
        token.setAttribute("cx", String(at.x));
        token.setAttribute("cy", String(at.y));
        if (t < 1) {
          requestAnimationFrame(step);
        } else {
          resolve();
        }
      };
      requestAnimationFrame(step);
    });
  }

  function showToken(): SVGCircleElement {
    if (!token) {
      token = document.createElementNS(SVG_NS, "circle");
      token.setAttribute("class", "osml-token");
      token.setAttribute("r", "7");
      drawing.group.append(token);
    }
    token.style.display = "";
    return token;
  }

  function dropToken(): void {
    motion++;
    token?.remove();
    token = undefined;
  }

  function edgeBetween(from: string | undefined, to: string | undefined): number {
    return model.render.edges.findIndex(
      (edge) => (edge.from === from && edge.to === to) || (edge.from === to && edge.to === from),
    );
  }

  on(runBtn, "click", () => {
    if (shell.running) {
      return;
    }
    pause();
    shell.setRunning(true);
    status("Loading the engine and reading the model…");
    void (async () => {
      try {
        const current = await runnable();
        if (!current) {
          return;
        }
        const program = behaviorOf();
        await (program.kind === "clock" ? runClocked(program, current) : runActed(program, current));
      } catch (error) {
        status(`The engine could not run the model (${message(error)}). The diagram still works.`, true);
      } finally {
        shell.setRunning(false);
        if (!debugPanel.hidden) {
          void showStep(cursor, false);
        }
      }
    })();
  });

  const secondsText = (seconds: number): string => `${seconds.toLocaleString("en-US")} s`;

  // behaviorOf is the behavior Run performs: a diagram draws a state machine or an action.
  function behaviorOf(): SceneClock | SceneAction {
    const program = shell.program;
    if (program.kind !== "clock" && program.kind !== "action") {
      throw new Error(`scene ${scene.id} is a diagram but has no behavior to run`);
    }
    return program;
  }

  function runProgram(client: Connection, program: SceneClock | SceneAction, current: LandingModel): Promise<BehaviorRun> {
    return program.kind === "clock" ? runClock(client, program, current) : runAction(client, program, current);
  }

  function runSubject(program: SceneClock | SceneAction): string {
    if (program.kind === "clock") {
      return `on ${shortName(program.performer)} for ${secondsText(program.advance)}`;
    }
    const events = program.events.length === 0 ? "" : ` with ${program.events.join(", ")}`;
    return `on ${shortName(program.performer)}${events}`;
  }

  // runClocked performs the machine on the clock and replays the trace the engine recorded:
  // each state lit as its entry record comes, the token on each transition, the status
  // line reading the clock from the records.
  async function runClocked(program: SceneClock, current: LandingModel): Promise<void> {
    const started = performance.now();
    const result = await runClock(await engine(), program, current);
    const ms = Math.max(1, Math.round(performance.now() - started));
    run = result;
    steps = debugSteps(result.trace);
    fillTrace();
    if (result.error !== undefined) {
      throw new Error(result.error);
    }
    const machine = shortName(program.symbol);
    const path = result.visited.map(stateLabel).join(" → ");
    const ran = `ExecuteState ran ${machine} on ${shortName(program.performer)} for ${secondsText(program.advance)} in ${ms} ms: ${path}`;
    status(`${ran}.`);
    runBtn.textContent = "▶ Run it again";
    for (let index = 0; index < steps.length && !signal.aborted; index += 1) {
      const step = steps[index];
      const clock = step.record.time === undefined ? "" : `t = ${quantityText(step.record.time)} · `;
      status(`${clock}${step.record.text}`);
      await showStep(index, !reduceMotion.matches);
      await delay(reduceMotion.matches ? 250 : 400);
    }
    if (signal.aborted) {
      return;
    }
    const last = result.visited.at(-1);
    const stopped = result.finalTime === undefined ? "" : ` The clock stopped at t = ${secondsText(result.finalTime)}`;
    const final = last === undefined ? undefined : model.machine?.states.get(last);
    const reached = steps.findLast((step) => step.edge?.to === last && step.record.time !== undefined);
    let ending = ".";
    if (final?.kind === "final") {
      const at = reached ? ` at t = ${quantityText(reached.record.time!)}` : "";
      ending = `; the machine completed when a transition reached ${stateLabel(last)}${at}.`;
    } else if (last !== undefined) {
      ending = ` with the machine still in ${stateLabel(last)}.`;
    }
    status(`${ran}.${stopped}${ending}`);
  }

  // runActed performs the action on its object and replays the trace the engine recorded: the
  // token at each node a step reached, each assigned value written under its node, and the
  // status line reading the records; a run that stops waiting ends on the wait it stopped at.
  async function runActed(program: SceneAction, current: LandingModel): Promise<void> {
    const started = performance.now();
    const result = await runAction(await engine(), program, current);
    const ms = Math.max(1, Math.round(performance.now() - started));
    run = result;
    steps = debugSteps(result.trace);
    fillTrace();
    const posted = program.events.length === 0 ? "" : ` with ${program.events.join(", ")}`;
    const ran = `ExecuteAction performed ${shortName(program.symbol)} on ${shortName(program.performer)}${posted} in ${ms} ms`;
    if (steps.length === 0 && result.error !== undefined) {
      throw new Error(result.error);
    }
    status(`${ran}: ${steps.length} trace records.`);
    runBtn.textContent = "▶ Run it again";
    for (let index = 0; index < steps.length && !signal.aborted; index += 1) {
      status(steps[index].record.text);
      await showStep(index, !reduceMotion.matches);
      await delay(reduceMotion.matches ? 250 : 400);
    }
    if (signal.aborted) {
      return;
    }
    if (result.error !== undefined) {
      status(`${ran} and stopped after ${steps.length} trace records: ${result.error}`, true);
      return;
    }
    const tokens = new Set(steps.flatMap(({ record }) => (record.token === undefined ? [] : [record.token]))).size;
    const last = steps.at(-1)?.record;
    let ended = "";
    if (last?.kind === "complete") {
      ended = "; the action completed";
    } else if (last !== undefined) {
      ended = `; the run ends on ${last.text}`;
    }
    const outputs = [...(result.outputs ?? [])].map(([name, value]) => `${name} = ${value}`);
    const withOutputs = outputs.length === 0 ? "" : ` with ${outputs.join(", ")}`;
    const tokenNoun = tokens === 1 ? "token" : "tokens";
    status(`${ran}: ${steps.length} trace records over ${tokens} ${tokenNoun}${ended}${withOutputs}.`);
  }

  // ---- debugging the model ----
  // The panel steps through the trace of the program's run record by record.

  let run: BehaviorRun | undefined;
  let steps: DebugStep[] = [];
  // The last trace record shown; -1 is before the first.
  let cursor = -1;
  let playing = false;
  let playback = 0;
  let rerunning: Promise<void> | undefined;
  let rerunStale = false;

  const stateLabel = (state: string | undefined): string => state ?? "nowhere yet";

  function speed(): number {
    const value = Number(speedSel.value);
    return Number.isFinite(value) && value > 0 ? value : 1;
  }

  function recordText(step: DebugStep): string {
    const { record } = step;
    const at = record.time === undefined ? "" : `t = ${quantityText(record.time)} · `;
    if (step.ignored) {
      return `${at}${record.text}: ignored, no transition out of ${stateLabel(step.state)} accepts it`;
    }
    return `${at}${record.text}`;
  }

  function fillTrace(): void {
    const items = steps.map((step, index) => {
      const item = document.createElement("li");
      item.className = `osml-debug__record osml-debug__record--${step.record.kind}`;
      item.classList.toggle("is-ignored", step.ignored === true);
      item.dataset.index = String(index);
      item.textContent = recordText(step);
      return item;
    });
    if (run?.error) {
      const failed = document.createElement("li");
      failed.className = "osml-debug__record osml-debug__record--error";
      failed.textContent = `The run failed: ${run.error}`;
      items.push(failed);
    }
    traceEl.replaceChildren(...items);
  }

  function syncDebugControls(): void {
    const idle = !shell.running && rerunning === undefined;
    playBtn.disabled = !idle || (!playing && cursor >= steps.length - 1);
    backBtn.disabled = !idle || playing || cursor < 0;
    stepBtn.disabled = !idle || playing || cursor >= steps.length - 1;
    playBtn.textContent = playing ? "❚❚ Pause" : "▶ Play";
    playBtn.setAttribute("aria-pressed", String(playing));
  }

  function showStep(index: number, animated: boolean): Promise<void> {
    cursor = Math.max(-1, Math.min(index, steps.length - 1));
    const step = steps[cursor];
    liveNode = step?.state === undefined ? undefined : idOf(step.state);
    const edge = step?.edge ? edgeBetween(idOf(step.edge.from), idOf(step.edge.to)) : -1;
    liveEdge = edge < 0 ? undefined : edge;
    syncClasses();
    showValues(step?.assigned ?? []);
    for (const item of traceEl.querySelectorAll<HTMLElement>("li[data-index]")) {
      const current = Number(item.dataset.index) === cursor;
      item.classList.toggle("is-current", current);
      if (current) {
        item.setAttribute("aria-current", "step");
        const box = traceEl.getBoundingClientRect();
        const row = item.getBoundingClientRect();
        traceEl.scrollTop += row.top - box.top - (traceEl.clientHeight - row.height) / 2;
      } else {
        item.removeAttribute("aria-current");
      }
    }
    const position = steps.length === 0 ? "no records" : `record ${cursor + 1} of ${steps.length}`;
    const where = step === undefined ? "Not started" : `In ${stateLabel(step.state)}`;
    const choice = step?.record.kind === "choice" || step?.record.kind === "decide" ? `, chose ${step.record.taken ?? "?"}` : "";
    const clock = step?.record.time === undefined ? "" : ` · t = ${quantityText(step.record.time)}`;
    nowEl.textContent = `${where}${choice}${clock} · ${position}`;
    syncDebugControls();
    if (!animated || liveEdge === undefined || reduceMotion.matches || !step?.edge) {
      dropToken();
      return Promise.resolve();
    }
    showToken();
    const forward = model.render.edges[liveEdge].from === idOf(step.edge.from);
    return travel(liveEdge, forward, HOP / speed()).then(() => {
      if (cursor === index) {
        dropToken();
      }
    });
  }

  // rerun performs the program afresh and shows the run from record `from`.
  function rerun(from: number): Promise<void> {
    pause();
    const pending = (async () => {
      const current = await runnable();
      if (!current) {
        return;
      }
      const client = await engine();
      if (current !== model) {
        rerunStale = true;
        return;
      }
      // This run uses the latest model, including one its own read adopted.
      rerunStale = false;
      const started = performance.now();
      const program = behaviorOf();
      const machine = shortName(program.symbol);
      run = await runProgram(client, program, current);
      steps = debugSteps(run.trace);
      const ms = Math.max(1, Math.round(performance.now() - started));
      const rpc = program.kind === "action" ? "ExecuteAction" : "ExecuteState";
      const over = runSubject(program);
      status(
        run.error
          ? `${rpc} failed after ${steps.length} trace records: ${run.error}`
          : `${rpc} ran ${machine} ${over} in ${ms} ms: ${steps.length} trace records.`,
        run.error !== undefined,
      );
      fillTrace();
    })()
      .catch((error: unknown) => {
        status(`The engine could not run the model (${message(error)}). The diagram still works.`, true);
      })
      .finally(() => {
        rerunning = undefined;
        if (rerunStale) {
          rerunStale = false;
          return rerun(-1);
        }
        return showStep(Math.min(from, steps.length - 1), false);
      });
    rerunning = pending;
    syncDebugControls();
    return pending;
  }

  function pause(): void {
    playback++;
    playing = false;
    dropToken();
    syncDebugControls();
  }

  async function play(): Promise<void> {
    if (playing || shell.running) {
      return;
    }
    const mine = ++playback;
    playing = true;
    syncDebugControls();
    while (mine === playback && !signal.aborted && cursor < steps.length - 1) {
      await showStep(cursor + 1, true);
      if (mine !== playback) {
        break;
      }
      await delay(450 / speed());
    }
    if (mine === playback) {
      playing = false;
      syncDebugControls();
    }
  }

  on(debugBtn, "click", () => {
    const open = debugPanel.hidden;
    debugPanel.hidden = !open;
    debugBtn.setAttribute("aria-expanded", String(open));
    debugBtn.textContent = open ? "Hide the debugger" : "Debug the run";
    if (!open) {
      pause();
      dropToken();
      liveNode = undefined;
      liveEdge = undefined;
      syncClasses();
      return;
    }
    if (run === undefined) {
      status("Loading the engine and running the model…");
      void rerun(-1);
    } else {
      void showStep(cursor, false);
    }
  });
  on(playBtn, "click", () => {
    if (playing) {
      pause();
    } else {
      void play();
    }
  });
  on(stepBtn, "click", () => void showStep(cursor + 1, true));
  on(backBtn, "click", () => void showStep(cursor - 1, false));

  // ---- size and leaving the page ----

  const resize = new ResizeObserver(() => {
    if (!root.isConnected) {
      dispose();
      options.onLeave();
      return;
    }
    settle();
  });
  resize.observe(hero);
  resize.observe(stage);

  // Instant navigation swaps the page out without unloading it; Material's document$ marks each swap.
  const navigation = window.document$?.subscribe(() => {
    if (!root.isConnected) {
      dispose();
      options.onLeave();
    }
  });

  function dispose(): void {
    if (signal.aborted) {
      return;
    }
    pause();
    ac.abort();
    shell.dispose();
    resize.disconnect();
    navigation?.unsubscribe();
    svg.remove();
    stage.classList.remove("osml-schematic__stage--zoomed", "osml-schematic__stage--panning");
    // fit sized the stage to the drawing; the next scene sizes it its own way.
    stage.style.removeProperty("height");
    zoomBar.hidden = true;
  }

  const mounted: Mounted = { dispose };
  relayOut();
  return mounted;
}

// mountHero opens the hero on the scene the URL forces, else the first, and keeps one connection
// to the module across the tabs, each of which names its model's URL.
function mountHero(root: HTMLElement, forced?: Scene): Mounted {
  window.__osmlDiagram?.dispose();
  const tablist = root.querySelector<HTMLElement>("[data-osml-tabs]");
  const tabs = tablist ? [...tablist.querySelectorAll<HTMLElement>('[role="tab"][data-osml-scene]')] : [];
  const offered = tabs.flatMap((tab) => {
    const scene = SCENES.find((candidate) => candidate.id === tab.dataset.osmlScene);
    return scene === undefined ? [] : [scene];
  });
  const scenes = offered.length > 0 ? offered : SCENES;
  let scene = forced ?? chooseScene(scenes, new URL(window.location.href));
  const ac = new AbortController();
  let enginePromise: Promise<Connection> | undefined;
  // engine connects to the sysml-wasm module once; every scene's calls share the connection.
  const engine = (): Promise<Connection> => {
    if (ac.signal.aborted) {
      return Promise.reject(new Error("the diagram has left the page"));
    }
    enginePromise ??= connectModule(moduleUrls(root.dataset, document.baseURI)).then(
      (connection) => {
        if (ac.signal.aborted) {
          void connection.close();
          throw new Error("the diagram has left the page");
        }
        return connection;
      },
      (error: unknown) => {
        enginePromise = undefined;
        throw error;
      },
    );
    return enginePromise;
  };
  const modelUrlOf = (chosen: Scene): string =>
    tabs.find((tab) => tab.dataset.osmlScene === chosen.id)?.dataset.osmlModel ?? root.dataset.osmlModel ?? "";
  // show reveals the copy written for the scene: captions and hints marked data-osml-for.
  const show = (chosen: Scene): void => {
    root.dataset.osmlScene = chosen.id;
    for (const element of root.querySelectorAll<HTMLElement>("[data-osml-for]")) {
      element.hidden = element.dataset.osmlFor !== chosen.id;
    }
  };
  const open = (chosen: Scene): Mounted => {
    const mountOptions: MountOptions = { engine, modelUrl: modelUrlOf(chosen), onLeave: dispose };
    switch (chosen.form.kind) {
      case "table":
        return mountTable(root, chosen, chosen.form, mountOptions);
      case "plot":
        return mountPlot(root, chosen, chosen.form, mountOptions);
      case "diagram":
        return mount(root, chosen, chosen.form, mountOptions);
    }
  };
  show(scene);
  let mounted = open(scene);
  if (tablist) {
    wireTabs(
      tablist,
      scene.id,
      (id) => {
        const next = scenes.find((candidate) => candidate.id === id);
        if (next === undefined || next === scene || ac.signal.aborted) {
          return;
        }
        scene = next;
        mounted.dispose();
        show(scene);
        mounted = open(scene);
        const status = root.querySelector<HTMLElement>("[data-osml-status]");
        if (status) {
          status.textContent = `${scene.title}: ${scene.controls.includes("run") ? "run it or edit it" : "edit it"} in your browser on the OpenSysML engine.`;
          status.classList.remove("osml-schematic__status--err");
        }
      },
      ac.signal,
    );
  }

  function dispose(): void {
    if (ac.signal.aborted) {
      return;
    }
    ac.abort();
    mounted.dispose();
    // The worker goes with the hero; a connection still opening closes itself on arrival.
    void enginePromise?.then((connection) => connection.close(), () => undefined);
    enginePromise = undefined;
    if (window.__osmlDiagram === hero) {
      window.__osmlDiagram = undefined;
    }
  }

  const hero: Mounted = { dispose };
  return hero;
}

window.osmlMountDiagram = (root: HTMLElement, scene?: Scene): void => {
  window.__osmlDiagram = mountHero(root, scene);
};

