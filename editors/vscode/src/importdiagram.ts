// The opensysml/importDiagram requests the commands send and how an answer is reported: what the import
// left alone, why it was refused, and what was imported. No VS Code here, so it is unit-tested.
import { validName } from "./edits";
import reserved from "./reserved.json";
import type { ImportDiagramParams, ImportDiagramResult } from "./protocol";

/** The setting that says where an imported draw.io layout is written. */
export const IMPORT_INTO_SETTING = "opensysml.diagram.importInto";

/** Where an import writes its annotations: in the body of the view the page was exported from, or beside the elements. */
export const IMPORT_INTOS = ["view", "elements"] as const;

export type ImportInto = (typeof IMPORT_INTOS)[number];

export const DEFAULT_IMPORT_INTO: ImportInto = "view";

/** importIntoOf reads the import setting: the place it names, or the default when it names none. */
export function importIntoOf(value: unknown): ImportInto {
  return typeof value === "string" &&
    (IMPORT_INTOS as readonly string[]).includes(value)
    ? (value as ImportInto)
    : DEFAULT_IMPORT_INTO;
}

/** importParams is the request importing the draw.io file at `path` into the document `uri`: `inline` when the annotations go beside the elements. */
export function importParams(
  uri: string,
  path: string,
  into: ImportInto,
): ImportDiagramParams {
  return {
    textDocument: { uri },
    path,
    ...(into === "elements" ? { inline: true } : {}),
  };
}

/** What the import command offers to read from a file: its layout alone, or the model it draws as well. */
export const IMPORT_SCOPES = [
  {
    value: "layout",
    label: "Layout",
    detail:
      "What was moved, resized, re-routed or recoloured in a file Export Diagram wrote",
  },
  {
    value: "model",
    label: "Model and layout",
    detail:
      "Also declare the shapes and lines drawn in draw.io and delete what was removed, previewed as a diff first",
  },
] as const;

/**
 * authoringParams is the request that plans what the draw.io file at `path` adds to and deletes from the document
 * `uri`, for the user to confirm: `view` names the view a page drawn from scratch draws, which records none.
 */
export function authoringParams(
  uri: string,
  path: string,
  into: ImportInto,
  view?: string,
): ImportDiagramParams {
  return {
    ...importParams(uri, path, into),
    structure: true,
    dryRun: true,
    ...(view ? { view } : {}),
  };
}

/** The view a seeded model declares for a draw.io page to draw into. */
export const SEED_VIEW = "structure";

/** reservedIn is the words the language of a model file reserves: a name spelled as one must be quoted. */
function reservedIn(file: string): readonly string[] {
  return /\.kerml$/i.test(file) ? reserved.kerml : reserved.sysml;
}

/**
 * seedName is the package name a model file suggests: its base name when that is a name, quoted when its
 * language reserves the word, else nothing.
 */
export function seedName(file: string): string {
  const stem = file.replace(/\.[^.]*$/, "");
  if (validName(stem) !== undefined) {
    return "";
  }
  return reservedIn(file).includes(stem) ? `'${stem}'` : stem;
}

/** validSeedName says why a name cannot be the package a model file is seeded with, or nothing when it can. */
export function validSeedName(
  file: string,
): (name: string) => string | undefined {
  const words = reservedIn(file);
  return (name) =>
    validName(name) ??
    (words.includes(name.trim())
      ? `"${name.trim()}" is a reserved word; write '${name.trim()}' to use it as a name.`
      : undefined);
}

/**
 * seedModel is the text an empty document starts from so a drawing has somewhere to go: a package, and a view of
 * everything in it drawn as an interconnection diagram. seededView is that view's qualified name.
 */
export function seedModel(name: string): string {
  return `package ${name} {\n\tview ${SEED_VIEW} {\n\t\texpose ${name}::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n}\n`;
}

export function seededView(name: string): string {
  return `${name}::${SEED_VIEW}`;
}

/** What an empty document was seeded with, the text that replaced, and whether the document was saved then. */
export interface Seed {
  text: string;
  replaced: string;
  saved: boolean;
}

/** The document an import writes into and the prompts it asks the user, as the import drives them. */
export interface DrawingHost {
  /** The document's file name. */
  file: string;
  /** The views of the document that can be drawn; undefined when they could not be listed. */
  views(): Promise<{ value: string; label: string }[] | undefined>;
  /** The view the user picks among several, by its value; undefined when they pick none. */
  pickView(
    views: { value: string; label: string }[],
  ): Promise<string | undefined>;
  /** The package name the user gives; undefined when they give none. */
  namePackage(
    suggested: string,
    valid: (name: string) => string | undefined,
  ): Promise<string | undefined>;
  text(): string;
  /** Whether the document holds changes that are not saved. */
  dirty(): boolean;
  /** Replaces the document's whole text; false when the edit was not applied. */
  replace(text: string): Promise<boolean>;
  /** Saves the document's text as it is: nothing that runs on a save (trimming, formatting) rewrites it. */
  saveAsIs(): Promise<boolean>;
}

/**
 * drawnView is the view a page that records none is drawn into: the document's one drawable view, the user's pick
 * among several, or the view of the package an empty document is seeded with. Undefined when there is none, and
 * "cancelled" when the user left the prompt that asks.
 */
export async function drawnView(
  host: DrawingHost,
): Promise<{ view: string; seed?: Seed } | "cancelled" | undefined> {
  const views = await host.views();
  if (views === undefined) {
    return undefined;
  }
  if (views.length === 1) {
    return { view: views[0].value };
  }
  if (views.length > 1) {
    const picked = await host.pickView(views);
    return picked === undefined ? "cancelled" : { view: picked };
  }
  if (host.text().trim() !== "") {
    return undefined;
  }
  const name = (
    await host.namePackage(seedName(host.file), validSeedName(host.file))
  )?.trim();
  if (name === undefined) {
    return "cancelled";
  }
  // Text typed while the prompt was open is not the seed's to replace.
  if (host.text().trim() !== "") {
    return undefined;
  }
  const seed = {
    text: seedModel(name),
    replaced: host.text(),
    saved: !host.dirty(),
  };
  return (await host.replace(seed.text))
    ? { view: seededView(name), seed }
    : undefined;
}

/** unseed gives a document its text back when the package it was seeded with is still all it holds. */
export async function unseed(host: DrawingHost, seed: Seed): Promise<void> {
  // The document writes the seed with its own line ends.
  if (
    host.text().replace(/\r\n/g, "\n") !== seed.text ||
    !(await host.replace(seed.replaced))
  ) {
    return;
  }
  // The text is the saved one again, but the editor counts the two edits as unsaved changes until it is saved.
  if (seed.saved) {
    await host.saveAsIs();
  }
}

const STRUCTURE_NOUNS: Record<string, [string, string]> = {
  add: ["element", "elements"],
  connect: ["connection", "connections"],
  delete: ["deletion", "deletions"],
};

/** authoredSummary counts what an authoring import plans, structure first: `2 elements, 1 connection and 3 layout edits`. */
export function authoredSummary(result: ImportDiagramResult): string {
  const counts = new Map<string, number>();
  for (const edit of result.edits) {
    const kind = edit.kind in STRUCTURE_NOUNS ? edit.kind : "layout";
    counts.set(kind, (counts.get(kind) ?? 0) + 1);
  }
  const parts: string[] = [];
  for (const kind of [...Object.keys(STRUCTURE_NOUNS), "layout"]) {
    const count = counts.get(kind);
    if (!count) {
      continue;
    }
    const [one, many] = STRUCTURE_NOUNS[kind] ?? [
      "layout edit",
      "layout edits",
    ];
    parts.push(`${count} ${count === 1 ? one : many}`);
  }
  return parts.length > 1
    ? `${parts.slice(0, -1).join(", ")} and ${parts[parts.length - 1]}`
    : (parts[0] ?? "");
}

/** spliced is `text` with each range of offsets replaced, as one edit of non-overlapping ranges makes of it. */
export function spliced(
  text: string,
  edits: readonly { start: number; end: number; text: string }[],
): string {
  // Equal starts keep their order, so two insertions at one place read in the order given.
  const ordered = edits
    .map((edit, index) => ({ edit, index }))
    .sort((a, b) => a.edit.start - b.edit.start || a.index - b.index);
  let out = "";
  let at = 0;
  for (const { edit } of ordered) {
    out += text.slice(at, edit.start) + edit.text;
    at = Math.max(at, edit.end);
  }
  return out + text.slice(at);
}

/**
 * authoringReport describes an authoring import of `file` once its preview is settled: refused, nothing to
 * apply, discarded by the user (`applied` false) or written, with what was left alone.
 */
export function authoringReport(
  file: string,
  result: ImportDiagramResult,
  applied: boolean,
): ImportReport {
  const plain = importReport(file, result);
  if (!plain.applies) {
    return plain;
  }
  const summary = authoredSummary(result);
  if (!applied) {
    return {
      severity: "information",
      message: `${file}: the preview was discarded; ${summary} not written to ${result.view}`,
      applies: false,
    };
  }
  const remarks = importRemarks(result);
  const message = `${summary} imported from ${file} into ${result.view}`;
  return remarks.length
    ? {
        severity: "warning",
        message: `${message}; ${remarks.join("; ")}`,
        applies: true,
      }
    : { severity: "information", message, applies: true };
}

/** The message an import ends with, the severity it is shown at, and whether the edit is applied before it is shown. */
export interface ImportReport {
  severity: "error" | "warning" | "information";
  message: string;
  applies: boolean;
}

/** importReport describes the import of `file`, a draw.io page of `result.view`: refused, nothing to apply, or
 *  the edits to apply and what was left alone. The server refuses an import as a whole, with one refusal. */
export function importReport(
  file: string,
  result: ImportDiagramResult,
): ImportReport {
  const refusal = result.refused?.[0];
  if (refusal) {
    return {
      severity: "error",
      message: `${file}: not imported: ${refusal.message}`,
      applies: false,
    };
  }
  const remarks = importRemarks(result);
  if (!result.edit || result.edits.length === 0) {
    const aside = remarks.length ? ` (${remarks.join("; ")})` : "";
    return {
      severity: "information",
      message: `${file} matches the rendering of ${result.view}; nothing to import${aside}`,
      applies: false,
    };
  }
  const count = result.edits.length;
  const summary = `${count} layout ${count === 1 ? "edit" : "edits"} imported from ${file} into ${result.view}`;
  if (remarks.length) {
    return {
      severity: "warning",
      message: `${summary}; ${remarks.join("; ")}`,
      applies: true,
    };
  }
  return { severity: "information", message: summary, applies: true };
}

// importRemarks lists what the import left alone: cells the rendering does not draw, elements the
// file deleted, the server's notices, and how many cells name no element at all.
function importRemarks(result: ImportDiagramResult): string[] {
  const remarks = [
    ...(result.unmatched ?? []).map(
      (name) => `${name} is not in the rendering`,
    ),
    ...(result.deleted ?? []).map(
      (name) => `${name} was deleted in the file; the element stays`,
    ),
    ...(result.notices ?? []),
  ];
  if (result.unknown?.length) {
    remarks.push(`${result.unknown.length} cells name no element`);
  }
  return remarks;
}
