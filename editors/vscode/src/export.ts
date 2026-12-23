// Exporting a rendering to a file: which forms the server writes, how each is
// offered and saved, and the pick → request → save sequence, kept apart from
// VS Code so the sequence is testable with a fake host.
import { RENDER_DEPTH_CAPABILITY, RENDER_ELEMENTS_CAPABILITY, RENDER_FORMS_CAPABILITY, RENDER_STYLES_CAPABILITY, RenderParams, RenderResult } from "./protocol";
import { DiagramStyle, DrawingStyle, drawingStyleOf } from "./style";

/** The forms `opensysml/render` writes, as the wire contract documents them, for a server that lists none itself. */
export const DOCUMENTED_FORMS: readonly string[] = ["text", "mermaid", "markdown", "dot", "plantuml", "d2", "drawio"];

/** How an exported form is saved: the file extension and the save dialog's filter name. */
export interface ExportFile {
  extension: string;
  filter: string;
}

interface FormDescription extends ExportFile {
  description: string;
}

// The file a form is saved as and how the picker describes it, by the form's name.
const FORMS: Record<string, FormDescription> = {
  mermaid: { extension: ".mmd", filter: "Mermaid", description: "Mermaid diagram, the model's positions as layout comments" },
  dot: { extension: ".dot", filter: "Graphviz DOT", description: "Graphviz DOT graph; a positioned view names its layout engine" },
  plantuml: { extension: ".puml", filter: "PlantUML", description: "PlantUML diagram in the Pilot visualizer's style" },
  d2: { extension: ".d2", filter: "D2", description: "D2 diagram, nested containers in the Pilot visualizer's style" },
  drawio: { extension: ".drawio", filter: "draw.io", description: "diagrams.net (draw.io) file, editable in draw.io desktop, diagrams.net and the VS Code draw.io extension" },
  markdown: { extension: ".md", filter: "Markdown", description: "Markdown pipe table, for a table view" },
  csv: { extension: ".csv", filter: "CSV", description: "Comma-separated values, for a table view" },
  tsv: { extension: ".tsv", filter: "TSV", description: "Tab-separated values, for a table view" },
  text: { extension: ".txt", filter: "Text", description: "Text form, one line per element" },
};

/** Whatever form the server wrote that the extension does not know is saved as text. */
const UNKNOWN_FORM: ExportFile = { extension: ".txt", filter: "Text" };

/**
 * serverForms lists the forms a server writes: the ones it advertises under
 * `openSysmlRenderForms` in its experimental capabilities, else the documented six.
 */
export function serverForms(experimental: Record<string, unknown> | undefined): string[] {
  const advertised = experimental?.[RENDER_FORMS_CAPABILITY];
  if (Array.isArray(advertised) && advertised.length > 0 && advertised.every((form) => typeof form === "string" && form !== "")) {
    return [...new Set(advertised as string[])];
  }
  return [...DOCUMENTED_FORMS];
}

/** serverStyles lists the drawing styles the server advertises, the first its default; empty for a server predating them. */
export function serverStyles(experimental: Record<string, unknown> | undefined): string[] {
  const advertised = experimental?.[RENDER_STYLES_CAPABILITY];
  if (Array.isArray(advertised) && advertised.every((style) => typeof style === "string" && style !== "")) {
    return [...new Set(advertised as string[])];
  }
  return [];
}

/** exportStyle maps an explicit panel style to an advertised server drawing style. */
export function exportStyle(style: DiagramStyle, experimental: Record<string, unknown> | undefined): DrawingStyle | undefined {
  const drawing = style === "pilot" ? "pilot" : drawingStyleOf(style);
  return drawing !== undefined && serverStyles(experimental).includes(drawing) ? drawing : undefined;
}

/** serverElements lists the optional notation elements the server advertises, `all` last; empty for a server predating them. */
export function serverElements(experimental: Record<string, unknown> | undefined): string[] {
  const advertised = experimental?.[RENDER_ELEMENTS_CAPABILITY];
  if (Array.isArray(advertised) && advertised.every((element) => typeof element === "string" && element !== "")) {
    return [...new Set(advertised as string[])];
  }
  return [];
}

/** serverReadsDepth reports whether the server bounds a rendering by a request's `depth`; false for a server predating it. */
export function serverReadsDepth(experimental: Record<string, unknown> | undefined): boolean {
  return experimental?.[RENDER_DEPTH_CAPABILITY] === true;
}

/** exportFile is how a form the server wrote is saved. */
export function exportFile(form: string): ExportFile {
  const known = FORMS[form];
  return known ? { extension: known.extension, filter: known.filter } : UNKNOWN_FORM;
}

/** exportFileName is the default name an export of a document is saved under: its stem with the form's extension. */
export function exportFileName(documentName: string, form: string): string {
  return documentName.replace(/\.(sysml|kerml)$/, "") + exportFile(form).extension;
}

/** One entry of the form picker. */
export interface FormPickItem {
  label: string;
  description: string;
  value: string;
}

/** formPickItems is the picker over the server's forms, each labeled by the file it saves as. */
export function formPickItems(forms: readonly string[]): FormPickItem[] {
  return forms.map((form) => {
    const known = FORMS[form];
    return {
      label: form,
      description: known ? `${known.extension} — ${known.description}` : `${UNKNOWN_FORM.extension} — saved as text`,
      value: form,
    };
  });
}

/** What the export sequence needs from the editor, so the sequence itself has no VS Code in it. */
export interface ExportHost {
  /** pickForm offers the forms; undefined when the user dismisses the pick. */
  pickForm(items: FormPickItem[], title: string): Promise<string | undefined>;
  /** render sends `opensysml/render` and yields the rendering, or throws the server's error. */
  render(params: RenderParams): Promise<RenderResult>;
  /** pickSaveLocation is the save dialog; undefined when the user cancels it. */
  pickSaveLocation(defaultName: string, file: ExportFile): Promise<string | undefined>;
  /** write saves the artifact where the user chose. */
  write(location: string, artifact: string): Promise<void>;
}

/** What an export of a document's view came to; a failure says which step failed. */
export type ExportOutcome =
  | { kind: "saved"; form: string; location: string }
  | { kind: "cancelled" }
  | { kind: "failed"; step: "render" | "save"; message: string };

export interface ExportRequest {
  /** The document rendered, as the server names it. */
  uri: string;
  /** The document's name, which the saved file is named after. */
  documentName: string;
  /** The view rendered; empty for the document's own. */
  view: string;
  /** The forms offered, in the order the server lists them. */
  forms: readonly string[];
  /** The drawing style asked of the DOT form, when the panel's style names one the server draws. */
  style?: string;
  /** The optional notation elements asked for besides the view's own, when the server lists them. */
  show?: string[];
  /** How many levels are drawn below each exposed element, when the setting bounds them and the server reads a depth. */
  depth?: number;
  /** Links diagram elements to the declaration in the source document. */
  linkTemplate?: string;
}

/**
 * exportRendering asks which form to save, renders the view in it and writes the
 * artifact where the user chooses; the file is named and filtered by the form the
 * server answered with, which is the one asked for.
 */
export async function exportRendering(host: ExportHost, request: ExportRequest): Promise<ExportOutcome> {
  const form = await host.pickForm(formPickItems(request.forms), `Export ${request.documentName} as which form?`);
  if (form === undefined) {
    return { kind: "cancelled" };
  }
  let result: RenderResult;
  try {
    const params: RenderParams = { textDocument: { uri: request.uri }, view: request.view, form };
    if (request.style !== undefined) {
      params.style = request.style;
    }
    if (request.show !== undefined && request.show.length > 0) {
      params.show = request.show;
    }
    if (request.depth !== undefined && request.depth > 0) {
      params.depth = request.depth;
    }
    if (request.linkTemplate !== undefined) {
      params.linkTemplate = request.linkTemplate;
    }
    result = await host.render(params);
  } catch (err) {
    return { kind: "failed", step: "render", message: errorMessage(err) };
  }
  let location: string | undefined;
  try {
    location = await host.pickSaveLocation(exportFileName(request.documentName, result.form), exportFile(result.form));
    if (location === undefined) {
      return { kind: "cancelled" };
    }
    await host.write(location, result.artifact);
  } catch (err) {
    return { kind: "failed", step: "save", message: errorMessage(err) };
  }
  return { kind: "saved", form: result.form, location };
}

function errorMessage(err: unknown): string {
  if (err && typeof err === "object" && "message" in err) {
    return String((err as { message: unknown }).message);
  }
  return String(err);
}
