import bucket from "./bucket.json";
import flexo from "./flexo.json";
import mass from "./mass.json";
import mission from "./mission.json";
import phases from "./phases.json";

/** A scene whose Run instantiates the root and animates one feature rolling up through its parts. */
export interface SceneRollup {
  kind: "rollup";
  /** The feature every box reports and the animation rolls up, bottom-up: `totalMass`. */
  feature: string;
}

/** A scene whose Run performs a state machine on the clock and animates the trace it records. */
export interface SceneClock {
  kind: "clock";
  /** The state machine ExecuteState runs: `MissionSequence::MissionPhases`. */
  symbol: string;
  /** The object performing it, which exhibits the machine: `MissionSequence::mission`. */
  performer: string;
  /** The simulated seconds the clock is advanced by after the machine starts. */
  advance: number;
}

/** A scene whose Run performs an action on an object, posting events as the run waits, and animates the trace it records. */
export interface SceneAction {
  kind: "action";
  /** The action ExecuteAction performs: `MissionSequence::LunarMission`. */
  symbol: string;
  /** The object performing it: `MissionSequence::apollo11`. */
  performer: string;
  /** The events posted to the performer in order, each once the run waits for it. */
  events: readonly string[];
}

/** A scene whose Run performs a state-space dynamics on an object and plots the state its trace samples against a bound. */
export interface SceneDynamics {
  kind: "dynamics";
  /** The action ExecuteAction performs: `BucketDemo::Bucket::fill`. */
  symbol: string;
  /** The object performing it: `BucketDemo::bucket`. */
  performer: string;
  /** The feature of the action the trace samples at every step: `stateSpace`. */
  state: string;
  /** What the sampled state is, as the plot's axis names it: `volume`. */
  quantity: string;
  /** The performer's feature its requirement bounds the state by: `capacity`. */
  bound: string;
  /** The requirement the performer satisfies, checked at every step of the run: `neverOverflows`. */
  constraint: string;
}

/** A scene with nothing to run: the drawing of the system is what it shows. */
export interface SceneStatic {
  kind: "static";
}

export type SceneProgram = SceneRollup | SceneClock | SceneAction | SceneDynamics | SceneStatic;

/** A scene drawn as a diagram: the DOT form the engine renders of the view, laid out by Graphviz. */
export interface SceneDiagram {
  kind: "diagram";
  /** The way the graph flows, as RenderView's `direction` names it. */
  direction: "LR" | "TB";
  /** The file name Download PNG saves the drawing under. */
  pngName: string;
}

/** A scene listed as a table: the root and every part below it, one row each. */
export interface SceneTable {
  kind: "table";
  /** The quantities listed beside the rolled-up feature, which is the last column. */
  columns: readonly string[];
}

/** A scene plotted: what reading the model finds beside the state a run of it samples over time. */
export interface ScenePlot {
  kind: "plot";
}

export type SceneForm = SceneDiagram | SceneTable | ScenePlot;

/** The controls under the stage a scene offers; the page hides the others. */
export type SceneControl = "run" | "edit" | "debug" | "download";

/** Another root the scene can switch to, offered as a toggle under the stage. */
export interface SceneVariant {
  id: string;
  /** The toggle's label while the variant is off. */
  label: string;
  /** The toggle's label while the variant is on. */
  activeLabel: string;
  rootSymbol: string;
  view: string;
  /** What the status line says when the variant is switched on. */
  hint: string;
  /** The variant this one builds on: its toggle is offered while that one is on, and switching it off returns there. */
  requires?: string;
  /** The program Run executes while the variant is on; absent, the scene's own. */
  program?: SceneProgram;
}

/** What the Go landing test pins for a scene: the first paint before the module loads. */
export interface LandingSnapshot {
  hash: string;
  /** The protojson RenderViewResponse the module answered. */
  render: unknown;
  /** The protojson Instance messages Instantiate answered, the root first. */
  instances: unknown[];
}

export interface Scene {
  id: string;
  /** The tab's label. */
  title: string;
  /** What the drawing is, for assistive technology. */
  description: string;
  /** The name the model text is parsed under; diagnostics and origins name it. */
  documentName: string;
  /** The object the scene is about: the part whose composition a table lists, or the performer of the behavior drawn or plotted. */
  rootSymbol: string;
  /** The view RenderView answers, which gives the composition: a declared view's qualified name or a targeted pseudo-view. */
  view: string;
  /** How many levels of nesting RenderView draws below the root; absent for the view's own depth. */
  depth?: number;
  /** The optional notation the drawing shows, as RenderView's `show` names it. */
  show: readonly string[];
  snapshot: LandingSnapshot;
  controls: readonly SceneControl[];
  /** How the hero shows the model: drawn as a diagram or listed as a table. */
  form: SceneForm;
  program: SceneProgram;
  variants: readonly SceneVariant[];
}

const FILL = { symbol: "BucketDemo::Bucket::fill", state: "stateSpace", quantity: "volume", bound: "capacity", constraint: "neverOverflows" } as const;

export const BUCKET_SCENE: Scene = {
  id: "bucket",
  title: "Why run the model",
  description: "A leaking bucket under a tap: what reading its SysML model finds, beside the water volume the engine computes by running it",
  documentName: "bucket.sysml",
  rootSymbol: "BucketDemo::bucket",
  view: "#interconnection:BucketDemo::bucket",
  show: ["typings", "keywords"],
  snapshot: bucket,
  controls: ["run", "edit"],
  form: { kind: "plot" },
  program: { kind: "dynamics", performer: "BucketDemo::bucket", ...FILL },
  variants: [
    {
      id: "gentle",
      label: "Turn the tap down",
      activeLabel: "Turn the tap back up",
      rootSymbol: "BucketDemo::gentleBucket",
      view: "#interconnection:BucketDemo::gentleBucket",
      hint: "gentleBucket is the same Bucket with inflow = 2.0: Run now fills it at 2 L/s, and the same requirement is checked at every step.",
      program: { kind: "dynamics", performer: "BucketDemo::gentleBucket", ...FILL },
    },
  ],
};

export const FLEXO_SCENE: Scene = {
  id: "flexo",
  title: "OpenSysML with Flexo MMS and any SysML v2 API",
  description: "How OpenSysML works with Flexo MMS and with any SysML v2 API server, drawn from the SysML model of the three: the notation OpenSysML reads and runs, the RDF graph a Flexo branch versions, and the elements a standard API server holds",
  documentName: "opensysml-flexo.sysml",
  rootSymbol: "FlexoIntegration::system",
  view: "#interconnection:FlexoIntegration::system",
  show: ["edge-labels", "typings"],
  snapshot: flexo,
  controls: ["edit", "download"],
  form: { kind: "diagram", direction: "LR", pngName: "opensysml-flexo.png" },
  program: { kind: "static" },
  variants: [],
};

export const MASS_ROLLUP_SCENE: Scene = {
  id: "mass",
  title: "Saturn V mass roll-up",
  description: "The Saturn V's stages and engines, one row each, with the masses the engine rolls up from its SysML model",
  documentName: "mass-rollup.sysml",
  rootSymbol: "MassRollup::saturnV",
  view: "#interconnection:MassRollup::saturnV",
  depth: 3,
  show: ["typings", "keywords"],
  snapshot: mass,
  controls: ["run", "edit"],
  form: { kind: "table", columns: ["mass", "propellantMass"] },
  program: { kind: "rollup", feature: "totalMass" },
  variants: [
    {
      id: "iu",
      label: "Add the instrument unit",
      activeLabel: "Remove the instrument unit",
      rootSymbol: "MassRollup::saturnVWithIU",
      view: "#interconnection:MassRollup::saturnVWithIU",
      hint: "On purpose, the model gives the instrument unit a height but no mass: valid SysML, since a definition may leave a value to its usages. So the roll-up it joins is undetermined, and the engine says which value is missing rather than guessing one. Give it its mass to see the fix.",
    },
    {
      id: "iu-mass",
      label: "Give it its mass",
      activeLabel: "Take its mass away",
      rootSymbol: "MassRollup::saturnVComplete",
      view: "#interconnection:MassRollup::saturnVComplete",
      hint: "The fix is in the model, not the engine: the usage supplies the mass the definition left open (:>> mass = 2000 [kg] on instrumentUnit), and the same roll-up completes.",
      requires: "iu",
    },
  ],
};

export const MISSION_PHASES_SCENE: Scene = {
  id: "phases",
  title: "Mission phases on the clock",
  description: "The phases of a lunar mission as a state machine, run on the engine's simulated clock",
  documentName: "mission-sequence.sysml",
  rootSymbol: "MissionSequence::mission",
  view: "#state:MissionSequence::MissionPhases",
  show: ["edge-labels"],
  snapshot: phases,
  controls: ["run", "edit", "debug", "download"],
  form: { kind: "diagram", direction: "LR", pngName: "mission-phases.png" },
  program: { kind: "clock", symbol: "MissionSequence::MissionPhases", performer: "MissionSequence::mission", advance: 400000 },
  variants: [
    {
      id: "recovery",
      label: "Advance to 800,000 s",
      activeLabel: "Advance to 400,000 s",
      rootSymbol: "MissionSequence::mission",
      view: "#state:MissionSequence::MissionPhases",
      hint: "Run advances the clock by 800,000 s now: long enough for the last timed transition, at t = 702,000 s, to fire and the machine to reach done.",
      program: { kind: "clock", symbol: "MissionSequence::MissionPhases", performer: "MissionSequence::mission", advance: 800000 },
    },
  ],
};

const LUNAR_MISSION = "#action:MissionSequence::LunarMission";

export const LUNAR_MISSION_SCENE: Scene = {
  id: "apollo",
  title: "Apollo 11 mission",
  description: "A lunar mission's steps as an action the engine performs, with the velocity budget left after each burn",
  documentName: "mission-sequence.sysml",
  rootSymbol: "MissionSequence::apollo11",
  view: LUNAR_MISSION,
  show: ["edge-labels"],
  snapshot: mission,
  controls: ["run", "edit", "debug", "download"],
  form: { kind: "diagram", direction: "LR", pngName: "lunar-mission.png" },
  program: { kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo11", events: [] },
  variants: [
    {
      id: "go",
      label: "Send GoForDescent",
      activeLabel: "Hold at awaitGo",
      rootSymbol: "MissionSequence::apollo11",
      view: LUNAR_MISSION,
      hint: "Run now posts GoForDescent to Apollo 11 once the accept at awaitGo waits for it, and the run goes on through descent, surfaceOperations, ascent and the return.",
      program: { kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo11", events: ["GoForDescent"] },
    },
    {
      id: "apollo8",
      label: "Fly Apollo 8",
      activeLabel: "Fly Apollo 11",
      rootSymbol: "MissionSequence::apollo8",
      view: LUNAR_MISSION,
      hint: "Apollo 8 flies the same action with a 5500 m/s budget: the decide at landingGo takes whichever branch the engine's guard allows.",
      program: { kind: "action", symbol: "MissionSequence::LunarMission", performer: "MissionSequence::apollo8", events: [] },
    },
    {
      id: "unordered",
      label: "Remove the start",
      activeLabel: "Restore the start",
      rootSymbol: "MissionSequence::apollo11",
      view: "#action:MissionSequence::LunarMissionUnordered",
      hint: "LunarMissionUnordered declares three steps with no first and no then: Run shows what the engine makes of an action with no starting step.",
      program: { kind: "action", symbol: "MissionSequence::LunarMissionUnordered", performer: "MissionSequence::apollo11", events: [] },
    },
  ],
};

export const SCENES: readonly Scene[] = [BUCKET_SCENE, FLEXO_SCENE, MASS_ROLLUP_SCENE, MISSION_PHASES_SCENE, LUNAR_MISSION_SCENE];

/** requiredVariant is the variant `variant` builds on; undefined when it stands alone. */
export function requiredVariant(scene: Scene, variant: SceneVariant): SceneVariant | undefined {
  return variant.requires === undefined ? undefined : scene.variants.find((candidate) => candidate.id === variant.requires);
}

/** variantChain is the variant switched on and the ones it builds on, that variant first; empty while none is on. */
export function variantChain(scene: Scene, variant: SceneVariant | undefined): SceneVariant[] {
  const chain: SceneVariant[] = [];
  for (let current = variant; current !== undefined && !chain.includes(current); current = requiredVariant(scene, current)) {
    chain.push(current);
  }
  return chain;
}

/** programOf is the program Run executes: the first the variant chain overrides, else the scene's own. */
export function programOf(scene: Scene, variant: SceneVariant | undefined): SceneProgram {
  return variantChain(scene, variant).find((candidate) => candidate.program !== undefined)?.program ?? scene.program;
}

/** forcedSceneId is the scene a URL names, by `?scene=<id>` or `#scene=<id>`; absent when it names none. */
export function forcedSceneId(url: URL): string | undefined {
  const query = url.searchParams.get("scene");
  if (query) {
    return query;
  }
  const fragment = new URLSearchParams(url.hash.replace(/^#/u, "")).get("scene");
  return fragment || undefined;
}

/** chooseScene is the scene a visit opens on: the one the URL forces when it names one of `scenes`, else the first. */
export function chooseScene(scenes: readonly Scene[], url: URL): Scene {
  if (scenes.length === 0) {
    throw new Error("no scene to choose from");
  }
  const forced = forcedSceneId(url);
  return (forced === undefined ? undefined : scenes.find((scene) => scene.id === forced)) ?? scenes[0];
}
