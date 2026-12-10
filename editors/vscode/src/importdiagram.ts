// How an opensysml/importDiagram answer is reported: what the import left alone,
// why it was refused, and what was imported. No VS Code here, so it is unit-tested.
import type { ImportDiagramParams, ImportDiagramResult } from "./protocol";

/** The setting that says where an imported draw.io layout is written. */
export const IMPORT_INTO_SETTING = "opensysml.diagram.importInto";

/** Where an import writes its annotations: in the body of the view the page was exported from, or beside the elements. */
export const IMPORT_INTOS = ["view", "elements"] as const;

export type ImportInto = (typeof IMPORT_INTOS)[number];

export const DEFAULT_IMPORT_INTO: ImportInto = "view";

/** importIntoOf reads the import setting: the place it names, or the default when it names none. */
export function importIntoOf(value: unknown): ImportInto {
  return typeof value === "string" && (IMPORT_INTOS as readonly string[]).includes(value) ? (value as ImportInto) : DEFAULT_IMPORT_INTO;
}

/** importParams is the request importing the draw.io file at `path` into the document `uri`: `inline` when the annotations go beside the elements. */
export function importParams(uri: string, path: string, into: ImportInto): ImportDiagramParams {
  return { textDocument: { uri }, path, ...(into === "elements" ? { inline: true } : {}) };
}

/** The message an import ends with, the severity it is shown at, and whether the edit is applied before it is shown. */
export interface ImportReport {
  severity: "error" | "warning" | "information";
  message: string;
  applies: boolean;
}

/** importReport describes the import of `file`, a draw.io page of `result.view`: refused, nothing to apply, or
 *  the edits to apply and what was left alone. The server refuses an import as a whole, with one refusal. */
export function importReport(file: string, result: ImportDiagramResult): ImportReport {
  const refusal = result.refused?.[0];
  if (refusal) {
    return { severity: "error", message: `${file}: not imported: ${refusal.message}`, applies: false };
  }
  const remarks = importRemarks(result);
  if (!result.edit || result.edits.length === 0) {
    const aside = remarks.length ? ` (${remarks.join("; ")})` : "";
    return { severity: "information", message: `${file} matches the rendering of ${result.view}; nothing to import${aside}`, applies: false };
  }
  const count = result.edits.length;
  const summary = `${count} layout ${count === 1 ? "edit" : "edits"} imported from ${file} into ${result.view}`;
  if (remarks.length) {
    return { severity: "warning", message: `${summary}; ${remarks.join("; ")}`, applies: true };
  }
  return { severity: "information", message: summary, applies: true };
}

// importRemarks lists what the import left alone: cells the rendering does not draw, elements the
// file deleted, the server's notices, and how many cells name no element at all.
function importRemarks(result: ImportDiagramResult): string[] {
  const remarks = [
    ...(result.unmatched ?? []).map((name) => `${name} is not in the rendering`),
    ...(result.deleted ?? []).map((name) => `${name} was deleted in the file; the element stays`),
    ...(result.notices ?? []),
  ];
  if (result.unknown?.length) {
    remarks.push(`${result.unknown.length} cells name no element`);
  }
  return remarks;
}
