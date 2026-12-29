// The hero's plot form: the checks a parser and validator make, beside a plot of the state the
// engine samples as it performs the scene's dynamics, against the bound the model asserts.
import { runDynamics, type DynamicsRun, type Sample } from "./model";
import type { Scene, SceneDynamics, ScenePlot } from "./scene";
import { message, mountShell, shortName, type Mounted, type MountOptions } from "./shell";

const SVG_NS = "http://www.w3.org/2000/svg";

/** The plot's drawing area, in SVG units. */
export const PLOT = { width: 520, height: 250, left: 46, right: 14, top: 14, bottom: 34 } as const;

export interface PlotScale {
  /** The largest instant and state the axes reach. */
  timeMax: number;
  valueMax: number;
  x(time: number): number;
  y(value: number): number;
}

/** The multiples of a power of ten an axis may end on: each divides into four ticks of few digits. */
const NICE_STEPS = [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10];

/** niceCeil is the least NICE_STEPS multiple of a power of ten that is not below `value`; 1 for none. */
export function niceCeil(value: number): number {
  if (!(value > 0) || !Number.isFinite(value)) {
    return 1;
  }
  const power = Math.pow(10, Math.floor(Math.log10(value)));
  for (const step of NICE_STEPS) {
    if (step * power >= value * (1 - 1e-9)) {
      return step * power;
    }
  }
  return 10 * power;
}

/** plotScale fits the axes to a run: time to its last sample, the state to its peak or its bound, with headroom over both. */
export function plotScale(run: Pick<DynamicsRun, "samples" | "bound">): PlotScale {
  const timeMax = niceCeil(Math.max(0, ...run.samples.map((sample) => sample.time)));
  const valueMax = niceCeil(1.15 * Math.max(0, run.bound ?? 0, ...run.samples.map((sample) => sample.value)));
  const innerWidth = PLOT.width - PLOT.left - PLOT.right;
  const innerHeight = PLOT.height - PLOT.top - PLOT.bottom;
  return {
    timeMax,
    valueMax,
    x: (time) => PLOT.left + (time / timeMax) * innerWidth,
    y: (value) => PLOT.top + innerHeight - (value / valueMax) * innerHeight,
  };
}

/** plotPoints is the polyline through the first `count` samples. */
export function plotPoints(samples: readonly Sample[], scale: PlotScale, count = samples.length): string {
  return samples
    .slice(0, count)
    .map((sample) => `${scale.x(sample.time).toFixed(1)},${scale.y(sample.value).toFixed(1)}`)
    .join(" ");
}

/** What a run of the dynamics found about the assertion. */
export type Verdict =
  | { kind: "violated"; at: Sample }
  | { kind: "held"; last: Sample; steps: number }
  | { kind: "failed"; error: string }
  | { kind: "empty" };

/**
 * verdictOf reads a run: one the engine stopped is violated at its first sample over the bound, or
 * failed for the reason it gives when none is; one it completed held, whatever the model asserts.
 */
export function verdictOf(run: DynamicsRun): Verdict {
  if (run.error !== undefined) {
    const over = run.bound === undefined ? undefined : run.samples.find((sample) => sample.value > run.bound!);
    return over === undefined ? { kind: "failed", error: run.error } : { kind: "violated", at: over };
  }
  const last = run.samples.at(-1);
  return last === undefined ? { kind: "empty" } : { kind: "held", last, steps: run.samples.length };
}

/** numberText prints a number of the plot to two decimals at most. */
export function numberText(value: number): string {
  return value.toLocaleString("en-US", { maximumFractionDigits: 2 });
}

function withUnit(value: number, unit: string): string {
  return unit === "" ? numberText(value) : `${numberText(value)} ${unit}`;
}

/** verdictText is the verdict as the page states it, in the program's own names. */
export function verdictText(verdict: Verdict, run: DynamicsRun, program: SceneDynamics): string {
  const bound = run.bound === undefined ? program.bound : `${program.bound} = ${withUnit(run.bound, run.unit)}`;
  switch (verdict.kind) {
    case "violated":
      return (
        `✗ ${program.constraint} is false at t = ${withUnit(verdict.at.time, run.timeUnit)}: ` +
        `${program.quantity} = ${withUnit(verdict.at.value, run.unit)}, over ${bound}. The engine stopped the run there.`
      );
    case "held": {
      const within = run.bound === undefined || verdict.last.value <= run.bound;
      return (
        `✓ ${program.constraint} held at all ${verdict.steps} steps to t = ${withUnit(verdict.last.time, run.timeUnit)}: ` +
        `${program.quantity} ends at ${withUnit(verdict.last.value, run.unit)}, ${within ? "within" : "which the model's assertion allows over"} ${bound}.`
      );
    }
    case "failed":
      return `The run failed: ${verdict.error}`;
    case "empty":
      return `The run recorded no sample of ${program.state}.`;
  }
}

/** The checks reading the model makes, each of which it passes: the shell adopts no model with a blocking diagnostic. */
export const READ_CHECKS: readonly string[] = ["Parses: the syntax is SysML v2", "Resolves: every name and type is found", "Validates: no diagnostics"];

function element<K extends keyof HTMLElementTagNameMap>(tag: K, className: string, text?: string): HTMLElementTagNameMap[K] {
  const made = document.createElement(tag);
  made.className = className;
  if (text !== undefined) {
    made.textContent = text;
  }
  return made;
}

function svgElement<K extends keyof SVGElementTagNameMap>(tag: K, attributes: Record<string, string | number>, text?: string): SVGElementTagNameMap[K] {
  const made = document.createElementNS(SVG_NS, tag);
  for (const [name, value] of Object.entries(attributes)) {
    made.setAttribute(name, String(value));
  }
  if (text !== undefined) {
    made.textContent = text;
  }
  return made;
}

/** chartElement draws a run's axes, its bound and the first `count` samples; no run draws the empty axes. */
export function chartElement(run: DynamicsRun | undefined, program: SceneDynamics, count: number, label: string): SVGSVGElement {
  const svg = svgElement("svg", { class: "osml-plot__chart", viewBox: `0 0 ${PLOT.width} ${PLOT.height}`, role: "img", "aria-label": label });
  const shown: DynamicsRun = run ?? { samples: [], unit: "", timeUnit: "" };
  const scale = plotScale(shown);
  const floor = scale.y(0);
  const right = PLOT.width - PLOT.right;
  svg.append(
    svgElement("line", { class: "osml-plot__axis", x1: PLOT.left, y1: PLOT.top, x2: PLOT.left, y2: floor }),
    svgElement("line", { class: "osml-plot__axis", x1: PLOT.left, y1: floor, x2: right, y2: floor }),
  );
  if (run === undefined) {
    svg.append(
      svgElement("text", { class: "osml-plot__empty", x: (PLOT.left + right) / 2, y: (PLOT.top + floor) / 2, "text-anchor": "middle" }, "Not run yet"),
    );
    return svg;
  }
  const timeUnit = run.timeUnit === "" ? "" : ` [${run.timeUnit}]`;
  const unit = run.unit === "" ? "" : ` [${run.unit}]`;
  for (const fraction of [0, 0.25, 0.5, 0.75, 1]) {
    const time = scale.timeMax * fraction;
    const value = scale.valueMax * fraction;
    svg.append(
      svgElement("text", { class: "osml-plot__tick", x: scale.x(time), y: floor + 14, "text-anchor": "middle" }, numberText(time)),
      svgElement("text", { class: "osml-plot__tick", x: PLOT.left - 6, y: scale.y(value) + 4, "text-anchor": "end" }, numberText(value)),
    );
  }
  svg.append(
    svgElement("text", { class: "osml-plot__label", x: (PLOT.left + right) / 2, y: PLOT.height - 4, "text-anchor": "middle" }, `time${timeUnit}`),
    svgElement("text", { class: "osml-plot__label", x: PLOT.left + 6, y: PLOT.top + 10 }, `${program.quantity}${unit}`),
  );
  const drawn = run.samples.slice(0, count);
  const over = run.bound === undefined ? undefined : drawn.find((sample) => sample.value > run.bound!);
  if (run.bound !== undefined) {
    const y = scale.y(run.bound);
    svg.append(
      svgElement("line", { class: `osml-plot__bound${over ? " is-crossed" : ""}`, x1: PLOT.left, y1: y, x2: right, y2: y }),
      svgElement("text", { class: `osml-plot__bound-label${over ? " is-crossed" : ""}`, x: right, y: y - 5, "text-anchor": "end" }, `${program.bound} = ${withUnit(run.bound, run.unit)}`),
    );
  }
  if (drawn.length > 0) {
    const head = over ?? drawn[drawn.length - 1];
    svg.append(
      svgElement("polyline", { class: "osml-plot__curve", points: plotPoints(run.samples, scale, count) }),
      svgElement("circle", { class: `osml-plot__head${over ? " is-crossed" : ""}`, cx: scale.x(head.time), cy: scale.y(head.value), r: over ? 6 : 4.5 }),
    );
  }
  return svg;
}

function delay(ms: number): Promise<void> {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

// mountPlot shows a scene as the two panels and has Run plot the dynamics sample by sample.
export function mountPlot(root: HTMLElement, scene: Scene, _form: ScenePlot, options: MountOptions): Mounted {
  const stage = root.querySelector<HTMLElement>("[data-osml-stage]")!;
  const runBtn = root.querySelector<HTMLButtonElement>("[data-osml-run]")!;
  stage.querySelector<HTMLElement>("[data-osml-zoom]")!.hidden = true;
  const reduceMotion = window.matchMedia("(prefers-reduced-motion: reduce)");
  const ac = new AbortController();
  const { signal } = ac;

  const wrap = element("div", "osml-plot");
  const read = element("div", "osml-plot__panel");
  const readChecks = element("ul", "osml-plot__checks");
  readChecks.append(...READ_CHECKS.map((check) => element("li", "", check)));
  read.append(
    element("h2", "osml-plot__title", "Read the model"),
    element("p", "osml-plot__sub", "What a parser and validator can tell you"),
    readChecks,
    element("p", "osml-plot__verdict", "Nothing to report: the model is well-formed. Whether the bucket overflows is not a question reading it can answer."),
  );
  const ran = element("div", "osml-plot__panel osml-plot__panel--run");
  const subject = element("p", "osml-plot__sub");
  const chart = element("div", "osml-plot__stage");
  const verdictEl = element("p", "osml-plot__verdict");
  verdictEl.setAttribute("aria-live", "polite");
  ran.append(element("h2", "osml-plot__title", "Run the model"), subject, chart, verdictEl);
  wrap.append(read, ran);
  stage.append(wrap);
  root.classList.add("osml-schematic--drawn");

  // Each run and each model the engine reads takes a new number; an older run's animation stops drawing.
  let generation = 0;

  function program(): SceneDynamics {
    const current = shell.program;
    if (current.kind !== "dynamics") {
      throw new Error(`scene ${scene.id} is a plot but has no dynamics to run`);
    }
    return current;
  }

  function draw(run: DynamicsRun | undefined, count: number): void {
    chart.replaceChildren(chartElement(run, program(), count, scene.description));
  }

  // forget empties the plot: the model or the object performing it changed, so the last run is not of what is shown.
  function forget(): void {
    generation += 1;
    const current = program();
    subject.textContent = `What OpenSysML finds by performing ${shortName(current.symbol)} on ${shortName(current.performer)}`;
    verdictEl.textContent = `Does ${shortName(current.performer)} keep ${current.constraint}? Run the model to find out.`;
    verdictEl.classList.remove("is-violated", "is-held");
    draw(undefined, 0);
  }

  const shell = mountShell(root, scene, options, {
    adopt: () => forget(),
    busy: () => false,
    reset: () => undefined,
    reprogram: () => forget(),
    syncControls: () => undefined,
  });
  const { status, engine, runnable } = shell;

  async function run(): Promise<void> {
    const current = await runnable();
    if (!current || signal.aborted) {
      return;
    }
    const mine = ++generation;
    const dynamics = program();
    const started = performance.now();
    const result = await runDynamics(await engine(), dynamics, current);
    const ms = Math.max(1, Math.round(performance.now() - started));
    const verdict = verdictOf(result);
    const performed = `ExecuteAction performed ${shortName(dynamics.symbol)} on ${shortName(dynamics.performer)} in ${ms} ms`;
    runBtn.textContent = "▶ Run it again";
    const pace = reduceMotion.matches ? 0 : Math.min(60, 1800 / Math.max(1, result.samples.length));
    for (let count = pace === 0 ? result.samples.length : 1; count <= result.samples.length; count += 1) {
      if (mine !== generation || signal.aborted) {
        return;
      }
      const sample = result.samples[count - 1];
      draw(result, count);
      status(`${performed}: t = ${withUnit(sample.time, result.timeUnit)} · ${dynamics.quantity} = ${withUnit(sample.value, result.unit)}`);
      await delay(pace);
    }
    if (mine !== generation || signal.aborted) {
      return;
    }
    draw(result, result.samples.length);
    verdictEl.textContent = verdictText(verdict, result, dynamics);
    verdictEl.classList.toggle("is-violated", verdict.kind === "violated" || verdict.kind === "failed");
    verdictEl.classList.toggle("is-held", verdict.kind === "held");
    status(`${performed}: ${result.samples.length} samples of ${dynamics.state}.`, verdict.kind === "failed");
  }

  runBtn.addEventListener(
    "click",
    () => {
      if (shell.running) {
        return;
      }
      shell.setRunning(true);
      status("Loading the engine and reading the model…");
      void run()
        .catch((error: unknown) => status(`The engine could not run the model (${message(error)}). The page still works.`, true))
        .finally(() => shell.setRunning(false));
    },
    { signal },
  );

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
    ac.abort();
    shell.dispose();
    navigation?.unsubscribe();
    wrap.remove();
    root.classList.remove("osml-schematic--drawn");
  }

  forget();
  return { dispose };
}
