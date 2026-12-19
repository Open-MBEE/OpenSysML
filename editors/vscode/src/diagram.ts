import { randomBytes } from "node:crypto";
import * as vscode from "vscode";
import type { LanguageClient, WorkspaceEdit as ProtocolWorkspaceEdit } from "vscode-languageclient/node";
import {
  describeRefusal,
  describeStale,
  editParams,
  fileLabel,
  addableKinds,
  addOwners,
  connectionEnds,
  connectionTargets,
  defaultAddOwner,
  describeOwner,
  type Destination,
  ownerOf,
  parseDeclared,
  moveDestinations,
  moveOperation,
  offeredOn,
  placementOperations,
  referrersByFile,
  reparentOperations,
  staleDocuments,
  unopenedDocuments,
  REDRAWN_MESSAGE,
  Rendering,
  validName,
  nameSegments,
} from "./edits";
import { ExportHost, exportRendering, serverElements, serverForms, serverReadsDepth, serverStyles } from "./export";
import {
  IMPORT_SCOPES,
  authoredSummary,
  authoringParams,
  authoringReport,
  importIntoOf,
  plannedVersions,
  importParams,
  importReport,
  drawnView,
  spliced,
  type DrawingHost,
  type ImportInto,
  type ImportReport,
} from "./importdiagram";
import { askLayout } from "./layoutask";
import {
  APPLY_MODEL_EDIT_CAPABILITY,
  CROSS_DOCUMENT_CAPABILITY,
  declaredHere,
  ownDeclarations,
  APPLY_MODEL_EDIT_METHOD,
  ApplyModelEditResult,
  EdgePlacement,
  EditAction,
  FromWebview,
  ModelEditOperation,
  NodePlacement,
  normalizeRender,
  PickerEntry,
  RENDER_CAPABILITY,
  RENDER_CHANGED_METHOD,
  IMPORT_DIAGRAM_METHOD,
  ImportDiagramResult,
  RENDER_METHOD,
  RENDER_PALETTE_CAPABILITY,
  RELATED_ELEMENTS_METHOD,
  LAYOUT_CAPABILITY,
  LAYOUT_METHOD,
  LayoutBox,
  LayoutParams,
  RelatedElementsParams,
  RelatedElementsResult,
  RenderChangedParams,
  RenderNode,
  RenderOrigin,
  RenderParams,
  RenderResult,
  ToWebview,
  VIEWS_METHOD,
  ViewsResult,
  WorkspaceEdit,
  isFeature,
  REFERENCE_MEMBERS,
} from "./protocol";
import { ActiveEditor, AUTO_OPEN_SETTING, Dismissals, Lifecycle, renamedUri, shouldAutoOpen, Shown, TabKind } from "./autoopen";
import { hiddenFrom, includeAfterPick, RelatedPickItem, relatedPickItems, supportsInclude, supportsRelated } from "./related";
import { PANEL_MARKUP } from "./markup";
import { logsRender, renderSummary } from "./rendertrace";
import { DEPTH_SETTING, depthOf, DiagramStyle, drawingStyleOf, hiddenRelationsOf, HIDE_RELATIONS_SETTING, OpenIn, openInOf, paletteOf, Routing, ROUTING_SETTING, routingOf, SHOW_SETTING, shownOf, STYLE_SETTING, styleOf } from "./style";
import { CommandContext, PANEL_TYPE, resolveTarget } from "./target";
import {
  chooseView,
  ChosenViews,
  DeclaredView,
  declaredViewEntries,
  expandChoice,
  impliedView,
  panelKey,
  pseudoViewEntries,
  viewPickItems,
  viewTitle,
} from "./views";

/** Why the diagram commands cannot serve, when they cannot. */
const NOT_RUNNING = "The SysML v2 language server is not running; run \"SysML: Restart Language Server\" to start it.";
const NOT_SERVED = "The SysML v2 language server does not serve diagrams; update sysml-lsp to draw one.";
/** Shown under a palette the attached server cannot fill: it predates coloured renderings. */
export const NO_PALETTE_HINT = "This language server draws no palette; update sysml-lsp to colour the diagram.";

/** What the status line says when the server predates drawing styles and the Cameo look is asked for. */
export const NO_STYLE_HINT = "This language server draws no Cameo style; update sysml-lsp to export the diagram in it.";

/** The views of a document, as the picker offers them: declared first, then the pseudo-views. */
interface ViewListing {
  declared: DeclaredView[];
  pseudo: PickerEntry[];
  /** Set when the server could not be asked: the empty listing then says nothing about the document. */
  failed?: true;
}

// listViews asks the server for a document's views. A failure is logged and yields
// no declared views: the listing is a picker's content, not the diagram.
async function listViews(client: LanguageClient, uri: string, output: vscode.OutputChannel): Promise<ViewListing> {
  let listing: ViewsResult;
  try {
    listing = await client.sendRequest<ViewsResult>(VIEWS_METHOD, { textDocument: { uri } });
  } catch (err) {
    output.appendLine(`Listing the views of ${vscode.Uri.parse(uri).fsPath} failed: ${errorMessage(err)}`);
    return { declared: [], pseudo: pseudoViewEntries(undefined), failed: true };
  }
  return { declared: declaredViewEntries(listing), pseudo: pseudoViewEntries(listing.pseudoViews) };
}

/** The scheme of the documents an import preview shows as what the import would write. */
const IMPORT_PREVIEW_SCHEME = "opensysml-import-preview";

/**
 * DiagramPanels owns the diagram webviews: one per document and view, drawn from
 * the server's rendering of it and redrawn when the server says it went stale.
 */
export class DiagramPanels implements vscode.Disposable {
  /** The panels, by panelKey of the document and the view each draws. */
  private readonly panels = new Map<string, DiagramPanel>();
  private readonly moves = new Map<DiagramPanel, Promise<void>>();
  private readonly disposables: vscode.Disposable[] = [];
  /** What each open import preview proposes, by the URI of its side of the diff. */
  private readonly proposals = new Map<string, string>();
  private previews = 0;
  private readonly dismissals: Dismissals;
  private readonly chosenViews: ChosenViews;
  private notification: vscode.Disposable | undefined;
  private client: LanguageClient | undefined;
  private unavailable: string | undefined = NOT_RUNNING;

  constructor(
    private readonly extensionUri: vscode.Uri,
    private readonly output: vscode.OutputChannel,
    workspaceState: vscode.Memento,
  ) {
    this.dismissals = new Dismissals(workspaceState);
    this.chosenViews = new ChosenViews(workspaceState);
    // The commands exist whether or not a server serves them, so a keybinding
    // or menu always answers — with the diagram, or with why there is none.
    this.disposables.push(
      vscode.commands.registerCommand("opensysml.openDiagram", (target?: unknown) => this.open(target)),
      vscode.commands.registerCommand("opensysml.exportDiagram", (target?: unknown) => this.export(target)),
      vscode.workspace.registerTextDocumentContentProvider(IMPORT_PREVIEW_SCHEME, { provideTextDocumentContent: (uri) => this.proposals.get(uri.toString()) ?? "" }),
      vscode.commands.registerCommand("opensysml.importDiagram", (target?: unknown) => this.importDiagram(target)),
      vscode.commands.registerCommand("opensysml.diagram.popOut", (target?: unknown) => this.popOut(target)),
      vscode.window.onDidChangeTextEditorSelection((event) => {
        for (const panel of this.panelsOf(event.textEditor.document.uri)) {
          panel.highlightAt(event.selections[0].active);
        }
      }),
      vscode.window.onDidChangeActiveTextEditor((editor) => this.autoOpen(editor)),
      vscode.workspace.onDidChangeConfiguration((event) => {
        if (event.affectsConfiguration(AUTO_OPEN_SETTING)) {
          this.autoOpen(vscode.window.activeTextEditor);
        }
        if (event.affectsConfiguration(STYLE_SETTING) || event.affectsConfiguration(SHOW_SETTING) || event.affectsConfiguration(DEPTH_SETTING)
          || event.affectsConfiguration(HIDE_RELATIONS_SETTING)) {
          for (const panel of this.panels.values()) {
            panel.restyle();
          }
        } else if (event.affectsConfiguration(ROUTING_SETTING)) {
          for (const panel of this.panels.values()) {
            panel.reroute();
          }
        }
      }),
      // A dismissal, a chosen view and an open panel follow the file through a rename; the records die with the file.
      vscode.workspace.onDidRenameFiles((event) => {
        for (const { oldUri, newUri } of event.files) {
          void this.dismissals.rename(oldUri.toString(), newUri.toString());
          void this.chosenViews.rename(oldUri.toString(), newUri.toString());
          this.rebind(oldUri, newUri);
        }
      }),
      vscode.workspace.onDidDeleteFiles((event) => {
        for (const uri of event.files) {
          void this.dismissals.clear(uri.toString());
          void this.chosenViews.clear(uri.toString());
        }
      }),
      vscode.window.registerWebviewPanelSerializer(PANEL_TYPE, {
        deserializeWebviewPanel: (panel, state: { uri?: string; view?: string } | undefined) => {
          if (!state?.uri) {
            panel.dispose();
          } else {
            this.adopt(vscode.Uri.parse(state.uri), panel, state.view ?? "");
          }
          return Promise.resolve();
        },
      }),
    );
  }

  /**
   * attach binds the panels to a started client. Without the render capability
   * the commands stay registered but explain themselves, so an older `sysml-lsp`
   * keeps working without a diagram panel instead of erroring.
   */
  attach(client: LanguageClient | undefined): void {
    this.detach();
    if (!client || !supportsRender(client)) {
      if (client) {
        this.output.appendLine(
          `Language server does not advertise ${RENDER_CAPABILITY}; the diagram panel stays unavailable.`,
        );
        this.unavailable = NOT_SERVED;
      }
      for (const panel of this.panels.values()) {
        panel.fail("The language server does not serve diagrams.");
      }
      return;
    }
    this.client = client;
    this.unavailable = undefined;
    this.notification = client.onNotification(RENDER_CHANGED_METHOD, (params: RenderChangedParams) => {
      for (const panel of this.panelsOf(vscode.Uri.parse(params.textDocument.uri))) {
        panel.refresh();
      }
    });
    for (const panel of this.panels.values()) {
      panel.refresh();
    }
    // A model file made active while the server was starting gets its diagram now.
    this.autoOpen(vscode.window.activeTextEditor);
  }

  /** detach drops what a client owned, so a restart does not leave it behind. */
  detach(): void {
    this.client = undefined;
    this.unavailable = NOT_RUNNING;
    this.notification?.dispose();
    this.notification = undefined;
  }

  dispose(): void {
    this.detach();
    for (const disposable of this.disposables) {
      disposable.dispose();
    }
    for (const panel of this.panels.values()) {
      panel.dispose();
    }
  }

  /**
   * open shows the diagram of a document beside its source: the one a command
   * names, or the one given. From the panel, it shows the source. The view is the
   * one given, else the one the document implies, the one under the cursor, the
   * one last chosen for the document, or the user's pick; a pick of "All views"
   * opens one panel per drawable view. A panel already drawing the view is
   * revealed rather than opened again.
   */
  async open(target?: unknown, view?: string): Promise<void> {
    const resolved = this.resolve(target, "draw a diagram of it");
    if (!resolved) {
      return;
    }
    const { uri, fromPanel } = resolved;
    // Returning to the source is the editor's own doing, so it works without a server.
    if (fromPanel) {
      await vscode.window.showTextDocument(uri, { viewColumn: this.sourceColumn(uri), preserveFocus: false });
      return;
    }
    if (!this.available()) {
      return;
    }
    // Asking for the diagram undoes an earlier close of it.
    const key = uri.toString();
    await this.dismissals.clear(key);
    // A file chosen in the Explorer is opened first, so the diagram sits beside its source.
    let editor = editorOf(uri);
    if (!editor) {
      editor = await vscode.window.showTextDocument(uri, { preview: false });
    }
    const views = view !== undefined ? [view] : await this.viewsToDraw(uri, editor, true);
    for (const chosen of views) {
      this.show(uri, chosen);
    }
  }

  /**
   * autoOpen draws the diagram of a model file the user is looking at, without
   * being asked and without a word when it cannot; a file whose diagram the user
   * closed stays as it is until Open Diagram asks for it again. A document that
   * declares several views is drawn only when the cursor or an earlier choice
   * names one: nothing is asked.
   */
  private autoOpen(editor: vscode.TextEditor | undefined): void {
    if (editor && this.autoOpenWanted(editor)) {
      void this.viewsToDraw(editor.document.uri, editor, false).then((views) => {
        // The listing took time; the editor may have moved on or the document gained a panel.
        if (vscode.window.activeTextEditor !== editor || !this.autoOpenWanted(editor)) {
          return;
        }
        for (const chosen of views) {
          this.show(editor.document.uri, chosen);
        }
      });
    }
  }

  // autoOpenWanted is whether the editor's document gets a diagram unasked, as of now.
  private autoOpenWanted(editor: vscode.TextEditor | undefined): boolean {
    const uri = editor?.document.uri.toString();
    return shouldAutoOpen({
      enabled: autoOpenEnabled(),
      available: this.unavailable === undefined,
      hasPanel: editor !== undefined && this.panelsOf(editor.document.uri).length > 0,
      dismissed: uri !== undefined && this.dismissals.has(uri),
      editor: editor && activeEditorInfo(editor),
    });
  }

  // viewsToDraw is what is drawn of a document: the view the document, the
  // cursor or an earlier choice decides, else — when asking is allowed — what the
  // user picks. Empty when nothing decides and nothing is picked. The cursor is
  // read after the listing returns: an editor just made active still restores it.
  // Without a listing, the server's own choice is drawn when asked, nothing unasked.
  private async viewsToDraw(docURI: vscode.Uri, editor: vscode.TextEditor, ask: boolean): Promise<string[]> {
    const client = this.client;
    if (!client) {
      return ask ? [""] : [];
    }
    const version = editor.document.version;
    const { declared, pseudo, failed } = await listViews(client, docURI.toString(), this.output);
    if (failed) {
      return ask ? [""] : [];
    }
    // Ranges were listed for the document as it was; an edit since leaves the cursor to decide nothing.
    const cursor = editor.document.version === version ? editor.selection.active : undefined;
    const choice = chooseView(declared, pseudo, cursor, this.chosenViews.get(docURI.toString()));
    if (choice.view !== undefined) {
      return [choice.view];
    }
    if (choice.stale !== undefined) {
      await this.chosenViews.remember(docURI.toString(), undefined);
    }
    if (!ask) {
      return [];
    }
    const picked = await vscode.window.showQuickPick(viewPickItems(declared, pseudo), {
      title: `Which view of ${basename(docURI)}?`,
      matchOnDetail: true,
    });
    if (!picked) {
      return [];
    }
    const views = expandChoice(picked.value, declared);
    if (views.length === 1) {
      await this.chosenViews.remember(docURI.toString(), views[0]);
    }
    return views;
  }

  /**
   * popOut moves a diagram into a window of its own: the focused panel, else a
   * panel of the active document, opened first when it has none. Run from an
   * editor, it leaves focus there; the floating window takes the panel only.
   */
  async popOut(target?: unknown): Promise<void> {
    const resolved = this.resolve(target, "move its diagram to a new window");
    if (!resolved) {
      return;
    }
    const { uri, fromPanel } = resolved;
    const editor = fromPanel ? undefined : vscode.window.activeTextEditor;
    let panel = fromPanel ? this.focusedPanel() : this.panelsOf(uri)[0];
    if (!panel) {
      await this.open(target);
      panel = this.panelsOf(uri)[0];
    }
    if (panel) {
      await this.moveToNewWindow(panel, editor);
    }
  }

  // moveToNewWindow floats the panel's tab: the move takes the active editor, so
  // the panel is focused first, and the source editor gets focus back afterwards.
  // A panel already on its way (the openIn setting's move) is not moved twice.
  private moveToNewWindow(panel: DiagramPanel, editor: vscode.TextEditor | undefined): Promise<void> {
    let move = this.moves.get(panel);
    if (!move) {
      move = this.float(panel, editor).finally(() => this.moves.delete(panel));
      this.moves.set(panel, move);
    }
    return move;
  }

  private async float(panel: DiagramPanel, editor: vscode.TextEditor | undefined): Promise<void> {
    panel.reveal(panel.column(), false);
    await vscode.commands.executeCommand("workbench.action.moveEditorToNewWindow");
    if (editor && !editor.document.isClosed) {
      await vscode.window.showTextDocument(editor.document, { viewColumn: editor.viewColumn, preserveFocus: false });
    }
  }

  // show reveals the panel drawing a view of a document, creating it in the
  // diagram column when there is none.
  private show(docURI: vscode.Uri, view: string): void {
    const existing = this.panels.get(panelKey(docURI.toString(), view));
    if (existing) {
      existing.reveal(this.diagramColumn());
      return;
    }
    this.create(docURI, view);
  }

  // create opens a panel of a view of a document in the diagram column, leaving
  // focus where it is. The first panel, with no group to join, goes where the
  // setting says; a later one joins the group, floating or not.
  private create(uri: vscode.Uri, selected = "", column?: vscode.ViewColumn): void {
    const shared = this.panelColumn();
    const panel = vscode.window.createWebviewPanel(
      PANEL_TYPE,
      `Diagram: ${basename(uri)}`,
      { viewColumn: column ?? shared ?? vscode.ViewColumn.Beside, preserveFocus: true },
      webviewOptions(this.extensionUri),
    );
    const diagram = this.adopt(uri, panel, selected);
    if (column === undefined && shared === undefined && diagramOpenIn(uri) === "newWindow") {
      void this.moveToNewWindow(diagram, vscode.window.activeTextEditor);
    }
  }

  /** panelsOf is every panel drawing a view of the document. */
  private panelsOf(docURI: vscode.Uri): DiagramPanel[] {
    const key = docURI.toString();
    return [...this.panels.values()].filter((panel) => panel.documentUri().toString() === key);
  }

  // rebind moves the panels of a renamed document, or of every document in a
  // renamed folder, to their new URIs, keeping view and group; the replacement
  // is the extension's doing, not a dismissal.
  private rebind(from: vscode.Uri, to: vscode.Uri): void {
    // The loop replaces panels, so it walks a snapshot of them.
    for (const old of Array.from(this.panels.values())) {
      const moved = renamedUri(old.documentUri().toString(), from.toString(), to.toString());
      if (moved === undefined) {
        continue;
      }
      const column = old.column() ?? this.diagramColumn();
      const selected = old.selectedView();
      old.dispose();
      if (!this.panels.has(panelKey(moved, selected))) {
        this.create(vscode.Uri.parse(moved), selected, column);
      }
    }
  }

  // diagramColumn is the one group the diagrams share: where a panel already
  // sits, else beside the source. One column of diagram tabs keeps the layout calm.
  private diagramColumn(): vscode.ViewColumn {
    return this.panelColumn() ?? vscode.ViewColumn.Beside;
  }

  // panelColumn is the group an open panel sits in, a floating window's included;
  // undefined when none is open or none reports its group.
  private panelColumn(): vscode.ViewColumn | undefined {
    for (const panel of this.panels.values()) {
      const column = panel.column();
      if (column !== undefined) {
        return column;
      }
    }
    return undefined;
  }

  /** export writes the named document's diagram to a file, in the form the user picks among those the server writes. */
  private async export(target?: unknown): Promise<void> {
    const resolved = this.resolve(target, "export a diagram of it");
    const client = this.client;
    if (!resolved || !this.available() || !client) {
      return;
    }
    const uri = resolved.uri.toString();
    // Several panels of the document leave the choice between them here, as does a
    // panel that has not chosen among the document's views.
    const panels = this.panelsOf(resolved.uri);
    const view = (panels.length === 1 ? panels[0].selectedView() : "") || await this.exportedView(client, uri);
    if (view === undefined) {
      return;
    }
    const documentName = basename(resolved.uri);
    const host: ExportHost = {
      pickForm: async (items, title) => (await vscode.window.showQuickPick(items, { title, matchOnDescription: true }))?.value,
      render: (params) => client.sendRequest<RenderResult>(RENDER_METHOD, params),
      pickSaveLocation: async (defaultName, file) => {
        const saveAs = await vscode.window.showSaveDialog({
          defaultUri: vscode.Uri.joinPath(resolved.uri, "..", defaultName),
          filters: { [file.filter]: [file.extension.slice(1)] },
        });
        return saveAs?.toString();
      },
      write: async (location, artifact) => {
        await vscode.workspace.fs.writeFile(vscode.Uri.parse(location), new TextEncoder().encode(artifact));
      },
    };
    const drawing = drawingStyleOf(diagramStyle(resolved.uri));
    const style = drawing !== undefined && supportsStyle(client, drawing) ? drawing : undefined;
    const outcome = await exportRendering(host, {
      uri, documentName, view, forms: serverForms(experimental(client)), style,
      show: supportedShown(client, diagramShown(resolved.uri)),
      depth: supportedDepth(client, diagramDepth(resolved.uri)),
      linkTemplate: `${vscode.env.uriScheme}://file/{file}:{line}:{col}`,
    });
    switch (outcome.kind) {
      case "saved":
        this.output.appendLine(`Exported ${outcome.form} of ${documentName} to ${vscode.Uri.parse(outcome.location).fsPath}`);
        break;
      case "failed":
        void vscode.window.showErrorMessage(
          outcome.step === "save"
            ? `Saving the export of ${documentName} failed: ${outcome.message}`
            : `Rendering ${documentName} failed: ${outcome.message}`,
        );
        break;
      case "cancelled":
        break;
    }
  }

  // resolve names the document a command acts on, or tells the user that no model file is in view.
  private resolve(target: unknown, verb: string): { uri: vscode.Uri; fromPanel: boolean } | undefined {
    const context: CommandContext = {
      argument: target instanceof vscode.Uri ? target.toString() : undefined,
      focusedPanel: this.focusedPanel()?.documentUri().toString(),
      activeEditor: vscode.window.activeTextEditor && editorInfo(vscode.window.activeTextEditor),
      visibleEditors: vscode.window.visibleTextEditors.map(editorInfo),
    };
    const resolved = resolveTarget(context, verb);
    if (resolved.kind === "none") {
      void vscode.window.showInformationMessage(resolved.message);
      return undefined;
    }
    return { uri: vscode.Uri.parse(resolved.uri), fromPanel: resolved.fromPanel };
  }

  // available is whether a server draws diagrams; when none does, it tells the user why.
  private available(): boolean {
    if (this.unavailable) {
      void vscode.window.showWarningMessage(this.unavailable);
      return false;
    }
    return true;
  }

  // focusedPanel is the diagram panel that has focus, if one does.
  private focusedPanel(): DiagramPanel | undefined {
    for (const panel of this.panels.values()) {
      if (panel.isActive()) {
        return panel;
      }
    }
    return undefined;
  }

  // sourceColumn is where a document is shown: its visible editor's group, else
  // a group beside the panel.
  private sourceColumn(uri: vscode.Uri): vscode.ViewColumn {
    const key = uri.toString();
    const editor = vscode.window.visibleTextEditors.find((candidate) => candidate.document.uri.toString() === key);
    return editor?.viewColumn ?? vscode.ViewColumn.Beside;
  }

  // Import from draw.io…: a draw.io file's layout, or the model it draws as well, as the user picks.
  private async importDiagram(target?: unknown): Promise<void> {
    const resolved = this.resolve(target, "import a draw.io file into it");
    const client = this.client;
    if (!resolved || !this.available() || !client) {
      return;
    }
    const picked = await vscode.window.showOpenDialog({
      title: "Import from draw.io…",
      canSelectMany: false,
      defaultUri: vscode.Uri.joinPath(resolved.uri, ".."),
      filters: { "draw.io diagram": ["drawio", "xml"] },
    });
    const file = picked?.[0];
    if (!file) {
      return;
    }
    const scope = await vscode.window.showQuickPick(
      IMPORT_SCOPES.map((entry) => ({ ...entry })),
      { title: `Import what from ${basename(file)}?` },
    );
    if (!scope) {
      return;
    }
    const into = importIntoOf(vscode.workspace.getConfiguration("opensysml.diagram", resolved.uri).get<unknown>("importInto"));
    const report = scope.value === "model" ? await this.importModel(client, resolved.uri, file, into) : await this.importLayout(client, resolved.uri, file, into);
    if (!report) {
      return;
    }
    if (report.severity === "error") {
      void vscode.window.showErrorMessage(report.message);
    } else if (report.severity === "warning") {
      void vscode.window.showWarningMessage(report.message);
    } else {
      void vscode.window.showInformationMessage(report.message);
    }
  }

  // importLayout writes what was moved, resized or restyled in a file Export Diagram wrote as DiagramLayout
  // metadata, in one undoable edit. Undefined when the failure was already shown.
  private async importLayout(client: LanguageClient, document: vscode.Uri, file: vscode.Uri, into: ImportInto): Promise<ImportReport | undefined> {
    let result: ImportDiagramResult;
    try {
      result = await client.sendRequest<ImportDiagramResult>(IMPORT_DIAGRAM_METHOD, importParams(document.toString(), file.fsPath, into));
    } catch (error) {
      void vscode.window.showErrorMessage(`Cannot import ${basename(file)}: ${errorMessage(error)}`);
      return undefined;
    }
    const report = importReport(basename(file), result);
    if (report.applies) {
      const edit = await client.protocol2CodeConverter.asWorkspaceEdit(result.edit as ProtocolWorkspaceEdit);
      if (!(await vscode.workspace.applyEdit(edit))) {
        void vscode.window.showErrorMessage(`The layout edits from ${basename(file)} could not be applied`);
        return undefined;
      }
    }
    return report;
  }

  // importModel also declares the shapes and lines drawn in the file, shown as a diff first and written
  // whole only when the user applies it. Undefined when the failure was already shown or the user left a prompt.
  private async importModel(client: LanguageClient, document: vscode.Uri, file: vscode.Uri, into: ImportInto): Promise<ImportReport | undefined> {
    const plan = (view?: string, seed?: string) =>
      client.sendRequest<ImportDiagramResult>(IMPORT_DIAGRAM_METHOD, authoringParams(document.toString(), file.fsPath, into, view, seed));
    let applied = false;
    try {
      // An exported file says which view it draws; one drawn from scratch is asked about only once that fails.
      const result = await plan().catch(async (error_: unknown) => {
        const host = await this.drawingHost(client, document, basename(file));
        const drawn = await drawnView(host);
        if (drawn === undefined) {
          throw error_;
        }
        if (drawn === "cancelled") {
          return undefined;
        }
        // An empty document is planned as holding the seed and stays as it is until the import is applied.
        return plan(drawn.view, drawn.seed);
      });
      if (result === undefined) {
        return undefined;
      }
      if (importReport(basename(file), result).applies) {
        const planned = await client.protocol2CodeConverter.asWorkspaceEdit(result.edit as ProtocolWorkspaceEdit);
        applied = await this.previewed(planned, plannedVersions(result, (uri) => client.protocol2CodeConverter.asUri(uri).toString()), basename(file), `${authoredSummary(result)} into ${result.view}`);
      }
      return authoringReport(basename(file), result, applied);
    } catch (error) {
      void vscode.window.showErrorMessage(`Cannot import ${basename(file)}: ${errorMessage(error)}`);
      return undefined;
    }
  }

  // previewed shows each file the planned edit changes beside what the edit makes of it, and applies the
  // edit whole once the user says so. It throws when a file is no longer the text the server planned over,
  // whose version `versions` holds for each buffer it read: before showing it, or once the user applies.
  private async previewed(planned: vscode.WorkspaceEdit, versions: ReadonlyMap<string, number>, file: string, summary: string): Promise<boolean> {
    const shown: { document: vscode.TextDocument; version: number; proposed: vscode.Uri }[] = [];
    try {
      for (const [changed, edits] of planned.entries()) {
        const document = await vscode.workspace.openTextDocument(changed);
        const version = versions.get(changed.toString()) ?? document.version;
        if (document.version !== version) {
          throw new Error(`${basename(changed)} changed while the import was planned; import it again`);
        }
        const splices = edits.map((edit) => ({ start: document.offsetAt(edit.range.start), end: document.offsetAt(edit.range.end), text: edit.newText }));
        const proposed = vscode.Uri.from({ scheme: IMPORT_PREVIEW_SCHEME, path: changed.path, query: String(++this.previews) });
        this.proposals.set(proposed.toString(), spliced(document.getText(), splices));
        shown.push({ document, version, proposed });
        await vscode.commands.executeCommand("vscode.diff", changed, proposed, `${basename(changed)} ← ${file}`, { preview: false });
      }
      const answer = await vscode.window.showQuickPick(
        [
          { label: "Apply", detail: `Write ${summary}`, apply: true },
          { label: "Discard", detail: "Write nothing", apply: false },
        ],
        { title: `Import ${file}?`, placeHolder: "The diff shows what the import writes", ignoreFocusOut: true },
      );
      if (!answer?.apply) {
        return false;
      }
      const stale = shown.find((entry) => entry.document.version !== entry.version);
      if (stale) {
        throw new Error(`${basename(stale.document.uri)} changed while the import was previewed; import it again`);
      }
      return await vscode.workspace.applyEdit(planned);
    } finally {
      const previews = new Set(shown.map((entry) => entry.proposed.toString()));
      const tabs = vscode.window.tabGroups.all.flatMap((group) => group.tabs).filter((tab) => tab.input instanceof vscode.TabInputTextDiff && previews.has(tab.input.modified.toString()));
      await vscode.window.tabGroups.close(tabs);
      for (const preview of previews) {
        this.proposals.delete(preview);
      }
    }
  }

  // drawingHost is the document an import draws into and the prompts that ask the user where.
  private async drawingHost(client: LanguageClient, document: vscode.Uri, file: string): Promise<DrawingHost> {
    const text = await vscode.workspace.openTextDocument(document);
    return {
      file: basename(document),
      views: async () => {
        const { declared, failed } = await listViews(client, document.toString(), this.output);
        return failed ? undefined : declared.filter((entry) => entry.supported);
      },
      pickView: async (views) => {
        const items = views.map((entry) => ({ label: entry.label, entry }));
        const picked = await vscode.window.showQuickPick(items, { title: `${file} names no view. Import it into which view of ${basename(document)}?`, matchOnDetail: true });
        return picked?.entry.value;
      },
      namePackage: async (suggested, valid) =>
        vscode.window.showInputBox({ title: `${basename(document)} is empty. Name the package ${file} is imported into`, value: suggested, validateInput: valid }),
      text: () => text.getText(),
    };
  }

  // exportedView is the view to export when no panel shows one: the document's sole drawable view, the
  // model tree when it has none, or the user's pick among several. Undefined when the user picks none.
  private async exportedView(client: LanguageClient, uri: string): Promise<string | undefined> {
    const { declared, pseudo } = await listViews(client, uri, this.output);
    const implied = impliedView(declared);
    if (implied !== undefined) {
      return implied;
    }
    const items = [...declared.filter((entry) => entry.supported), ...pseudo].map((entry) => ({ label: entry.label, entry }));
    const picked = await vscode.window.showQuickPick(items, { title: `Export which view of ${basename(vscode.Uri.parse(uri))}?`, matchOnDetail: true });
    return picked?.entry.value;
  }

  // adopt takes ownership of a panel, whether it was just created or restored. A
  // restored panel drawing what another already draws replaces it. Only a panel
  // whose tab the user closes is a dismissal, and only the document's last one.
  private adopt(docURI: vscode.Uri, panel: vscode.WebviewPanel, selected: string): DiagramPanel {
    const key = panelKey(docURI.toString(), selected);
    this.panels.get(key)?.dispose();
    const diagram: DiagramPanel = new DiagramPanel(docURI, panel, selected, this.extensionUri, this.output, () => this.client, {
      retarget: (from, to, picked) => this.retarget(diagram, from, to, picked),
      closed: (byUser) => {
        if (this.panels.get(diagram.key()) === diagram) {
          this.panels.delete(diagram.key());
        }
        if (byUser && this.panelsOf(docURI).length === 0) {
          void this.dismissals.record(docURI.toString());
        }
        this.retitle(docURI);
      },
    });
    this.panels.set(key, diagram);
    this.retitle(docURI, true);
    return diagram;
  }

  // retarget re-keys a panel that moves to another view. When another panel
  // already draws that view, that one is revealed instead and the move is
  // refused, so a document never has two panels of one view. A view the user
  // picked is remembered for the document; one the panel settled on is not.
  private retarget(diagram: DiagramPanel, from: string, to: string, picked: boolean): boolean {
    const docURI = diagram.documentUri();
    const taken = this.panels.get(panelKey(docURI.toString(), to));
    if (taken && taken !== diagram) {
      taken.reveal(this.diagramColumn());
      return false;
    }
    if (this.panels.get(panelKey(docURI.toString(), from)) === diagram) {
      this.panels.delete(panelKey(docURI.toString(), from));
    }
    this.panels.set(panelKey(docURI.toString(), to), diagram);
    if (picked) {
      void this.chosenViews.remember(docURI.toString(), to);
    }
    this.retitle(docURI);
    return true;
  }

  // retitle names a document's panels by view once it has more than one. A
  // panel gained keeps a longer title it was restored with: the document's other
  // panels are restored only once shown, so they may not be known yet.
  private retitle(docURI: vscode.Uri, gained = false): void {
    const panels = this.panelsOf(docURI);
    if (gained && panels.length < 2) {
      return;
    }
    for (const panel of panels) {
      panel.setTitle(panels.length > 1 ? `Diagram: ${basename(docURI)} — ${viewTitle(panel.selectedView())}` : `Diagram: ${basename(docURI)}`);
    }
  }
}

/** What a panel tells its owner: that it moves to another view, which the owner may refuse, and that it closed. */
interface PanelOwner {
  retarget(from: string, to: string, picked: boolean): boolean;
  closed(byUser: boolean): void;
}

// editorOf is the visible editor showing a document, if one does.
function editorOf(uri: vscode.Uri): vscode.TextEditor | undefined {
  const key = uri.toString();
  return vscode.window.visibleTextEditors.find((editor) => editor.document.uri.toString() === key);
}

function autoOpenEnabled(): boolean {
  return vscode.workspace.getConfiguration("opensysml.diagram").get<boolean>("autoOpen", true);
}

/** diagramStyle is the look the setting asks for, as it applies to a document; a value it does not name is the default. */
function diagramStyle(scope: vscode.Uri): DiagramStyle {
  return styleOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<string>("style"));
}

/** diagramShown is the optional notation elements the setting asks for, as it applies to a document. */
function diagramShown(scope: vscode.Uri): string[] {
  return shownOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<unknown>("show"));
}

/** diagramHiddenRelations is the relationship kinds the setting hides by default, as it applies to a document. */
function diagramHiddenRelations(scope: vscode.Uri): string[] {
  return hiddenRelationsOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<unknown>("hideRelations"));
}

/** diagramDepth is how many levels the setting draws below each exposed element, as it applies to a document; 0 for every level. */
function diagramDepth(scope: vscode.Uri): number {
  return depthOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<unknown>("depth"));
}

/** diagramOpenIn is where the setting opens a document's first diagram panel. */
function diagramOpenIn(scope: vscode.Uri): OpenIn {
  return openInOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<unknown>("openIn"));
}

/** diagramRouting is whose routes the setting draws a document's edges along: the model's stated ones, or the router's. */
function diagramRouting(scope: vscode.Uri): Routing {
  return routingOf(vscode.workspace.getConfiguration("opensysml.diagram", scope).get<unknown>("routing"));
}

/** supportedDepth is the depth to ask of a server that reads one; undefined when none is set or the server predates it. */
function supportedDepth(client: LanguageClient, depth: number): number | undefined {
  return depth > 0 && serverReadsDepth(experimental(client)) ? depth : undefined;
}

// setDiagramStyle keeps a style chosen in a panel as the setting, at the level that set the one in force.
async function setDiagramStyle(scope: vscode.Uri, style: DiagramStyle): Promise<void> {
  const configuration = vscode.workspace.getConfiguration("opensysml.diagram", scope);
  const levels = configuration.inspect<string>("style");
  let target = vscode.ConfigurationTarget.Global;
  if (levels?.workspaceFolderValue !== undefined) {
    target = vscode.ConfigurationTarget.WorkspaceFolder;
  } else if (levels?.workspaceValue !== undefined) {
    target = vscode.ConfigurationTarget.Workspace;
  }
  await configuration.update("style", style, target);
}

// activeEditorInfo reads the active editor and its tab into what the auto-open
// decision looks at: a diff tab and a hover's peek editor draw no diagram.
function activeEditorInfo(editor: vscode.TextEditor): ActiveEditor {
  const uri = editor.document.uri;
  const input = vscode.window.tabGroups.activeTabGroup.activeTab?.input;
  let tab: TabKind = "other";
  if (input === undefined) {
    tab = "none";
  } else if (input instanceof vscode.TabInputTextDiff) {
    tab = "diff";
  } else if (input instanceof vscode.TabInputText && input.uri.toString() === uri.toString()) {
    tab = "text";
  }
  return { uri: uri.toString(), languageId: editor.document.languageId, scheme: uri.scheme, inGroup: editor.viewColumn !== undefined, tab };
}

/** DiagramPanel is one document's diagram. */
class DiagramPanel {
  private readonly disposables: vscode.Disposable[] = [];
  private selected: string;
  private rendering: Rendering = { nodes: [], version: 0 };
  /** The elements this panel draws besides its view's own content, by qualified name; sent with every render request. */
  private include: string[] = [];
  // Counts the drawings posted to the webview; an action names the one its ids came from.
  private drawn = 0;
  private pending = false;
  private again = false;
  private readonly lifecycle = new Lifecycle();
  private readonly shown: Shown;

  constructor(
    private readonly docURI: vscode.Uri,
    private readonly panel: vscode.WebviewPanel,
    selected: string,
    extensionUri: vscode.Uri,
    private readonly output: vscode.OutputChannel,
    private readonly client: () => LanguageClient | undefined,
    private readonly owner: PanelOwner,
  ) {
    this.selected = selected;
    this.shown = new Shown(this.panel.visible);
    // A restored panel keeps the resource roots of the extension version that
    // created it; after an update the script lives elsewhere, so set them again.
    this.panel.webview.options = webviewOptions(extensionUri);
    this.panel.webview.html = html(this.panel.webview, extensionUri, docURI, selected);
    this.disposables.push(
      this.panel.webview.onDidReceiveMessage((message: FromWebview) => this.receive(message)),
      // A hidden panel is not drawn and not rendered for: the webview is torn
      // down while hidden, so it is refreshed when it comes back. A focus change
      // alone redraws nothing: the click that focuses the panel may start a drag.
      this.panel.onDidChangeViewState(() => {
        if (this.shown.cameBack(this.panel.visible)) {
          this.refresh();
        }
      }),
    );
    this.panel.onDidDispose(() => {
      const byUser = this.lifecycle.closed();
      this.release();
      owner.closed(byUser);
    });
  }

  reveal(column: vscode.ViewColumn | undefined, preserveFocus = true): void {
    this.panel.reveal(column, preserveFocus);
  }

  /** column is the editor group the panel sits in, if it is shown in one. */
  column(): vscode.ViewColumn | undefined {
    return this.lifecycle.disposed ? undefined : this.panel.viewColumn;
  }

  private get disposed(): boolean {
    return this.lifecycle.disposed;
  }

  /** isActive reports whether the panel is the focused editor. */
  isActive(): boolean {
    return this.panel.active;
  }

  /** documentUri is the document the panel draws. */
  documentUri(): vscode.Uri {
    return this.docURI;
  }

  /** selectedView is the view the panel draws, "" for the document's own. */
  selectedView(): string {
    return this.selected;
  }

  /** key is the panel's place among its owner's panels. */
  key(): string {
    return panelKey(this.docURI.toString(), this.selected);
  }

  setTitle(title: string): void {
    if (!this.disposed && this.panel.title !== title) {
      this.panel.title = title;
    }
  }

  // select makes the panel draw another view, unless its owner shows that view already;
  // `selected` is set before the owner re-keys the panel, so the title it sets is the new one.
  private select(view: string, picked: boolean): void {
    const from = this.selected;
    if (view === from) {
      return;
    }
    this.selected = view;
    if (!this.owner.retarget(from, view, picked)) {
      this.selected = from;
      return;
    }
    // The included elements were chosen for the drawing just left.
    this.include = [];
  }

  dispose(): void {
    if (!this.lifecycle.dispose()) {
      return;
    }
    this.release();
    this.panel.dispose();
  }

  private release(): void {
    for (const disposable of this.disposables.splice(0)) {
      disposable.dispose();
    }
  }

  /** fail leaves the last diagram on screen and states why it is out of date. */
  fail(message: string): void {
    this.post({ type: "error", message });
  }

  /**
   * refresh pulls a fresh rendering. Nothing is requested for a hidden panel,
   * which is what the push-notify/pull-artifact protocol is for. A request in
   * flight is not doubled; it is repeated once it settles, since a pick of
   * another view has no notification of its own to redraw it.
   */
  refresh(): void {
    if (this.disposed || !this.panel.visible) {
      return;
    }
    if (this.pending) {
      this.again = true;
      return;
    }
    const client = this.client();
    if (!client) {
      this.fail("The language server is not running.");
      return;
    }
    this.pending = true;
    void this.render(client).finally(() => {
      this.pending = false;
      if (this.again) {
        this.again = false;
        this.refresh();
      }
    });
  }

  private async render(client: LanguageClient): Promise<void> {
    const textDocument = { uri: this.docURI.toString() };
    const { declared, pseudo } = await listViews(client, textDocument.uri, this.output);
    // A panel opened on no particular view draws the one the document implies:
    // its sole view, or the model tree when it declares none, so the model being
    // written is shown rather than nothing. Several views leave the picker to say.
    if (this.selected === "") {
      const implied = impliedView(declared);
      if (implied !== undefined) {
        this.select(implied, false);
      }
    }
    this.post({
      type: "views",
      views: [...declared, ...pseudo],
      selected: this.selected,
    });
    try {
      // No form is asked for: the server writes the machine form of the kind it rendered.
      // A palette is asked only of a server that colours nodes by it; the hint says why otherwise.
      const style = diagramStyle(this.docURI);
      const palette = paletteOf(style);
      const colours = palette !== undefined && supportsPalette(client);
      const drawing = drawingStyleOf(style);
      const styled = drawing !== undefined && supportsStyle(client, drawing);
      const shown = supportedShown(client, diagramShown(this.docURI));
      const depth = supportedDepth(client, diagramDepth(this.docURI));
      const includes = supportsInclude(experimental(client));
      const params: RenderParams = {
        textDocument,
        view: this.selected === "" ? undefined : this.selected,
        palette: colours ? palette : undefined,
        style: styled ? drawing : undefined,
        show: shown.length > 0 ? shown : undefined,
        depth,
        include: includes && this.include.length > 0 ? this.include : undefined,
      };
      const result = normalizeRender(await client.sendRequest<RenderResult>(RENDER_METHOD, params));
      if (logsRender(vscode.workspace.getConfiguration("opensysml", this.docURI).get<string>("trace.server"), result)) {
        this.output.appendLine(renderSummary(basename(this.docURI), params, result));
      }
      // A style chosen meanwhile has its own render queued; a drawing in the old one is dropped.
      if (diagramStyle(this.docURI) !== style) {
        return;
      }
      // No palette unless the server also computes the edits it would lead to.
      if (!supportsEdit(client)) {
        delete result.palette;
      }
      // A server predating declaredHere names the requested document's own alone.
      if (!supportsCrossDocument(client)) {
        result.nodes = ownDeclarations(result.nodes ?? []);
      }
      this.rendering = {
        nodes: result.nodes,
        edges: result.edges,
        view: result.view,
        pseudoView: result.view ? undefined : params.view,
        version: result.version,
        palette: result.palette,
        rows: result.rows,
      };
      this.drawn += 1;
      this.post({
        type: "render",
        result,
        selected: this.selected,
        drawn: this.drawn,
        style,
        routing: diagramRouting(this.docURI),
        hint: renderHint(palette !== undefined && !colours, drawing !== undefined && !styled),
        related: includes && supportsRelated(experimental(client)),
        include: this.include.length > 0 ? this.include : undefined,
        hideRelations: diagramHiddenRelations(this.docURI),
      });
      this.highlightActive();
    } catch (err) {
      this.fail(errorMessage(err));
    }
  }

  /** restyle redraws the panel in the look the setting now asks for, then renders for its palette. */
  restyle(): void {
    this.post({ type: "style", style: diagramStyle(this.docURI) });
    this.refresh();
  }

  /** reroute lays the drawing out again along the routes the setting now asks for; nothing is rendered anew. */
  reroute(): void {
    this.post({ type: "routing", routing: diagramRouting(this.docURI) });
  }

  /** highlightAt marks the node or table row whose declaration contains the cursor. */
  highlightAt(at: vscode.Position): void {
    const node = this.nodeAt(this.rendering, at);
    if (node) {
      this.post({ type: "highlight", id: node.id });
      return;
    }
    const row = this.rowAt(this.rendering, at);
    if (row !== undefined) {
      this.post({ type: "highlight", id: `row:${row}` });
      return;
    }
    this.post({ type: "highlight", id: undefined });
  }

  private highlightActive(): void {
    const editor = vscode.window.visibleTextEditors.find(
      (candidate) => candidate.document.uri.toString() === this.docURI.toString(),
    );
    if (editor) {
      this.highlightAt(editor.selection.active);
    }
  }

  // nodeAt is the innermost located node whose declaration contains at.
  private nodeAt(rendering: Rendering, at: vscode.Position): RenderNode | undefined {
    let found: RenderNode | undefined;
    let foundRange: vscode.Range | undefined;
    for (const node of rendering.nodes) {
      if (!node.origin || vscode.Uri.parse(node.origin.uri).toString() !== this.docURI.toString()) {
        continue;
      }
      const range = toRange(node.origin.range);
      if (!range.contains(at)) {
        continue;
      }
      if (!foundRange || foundRange.contains(range)) {
        found = node;
        foundRange = range;
      }
    }
    return found;
  }

  // rowAt is the index of the innermost located table row whose declaration contains at.
  private rowAt(rendering: Rendering, at: vscode.Position): number | undefined {
    let found: number | undefined;
    let foundRange: vscode.Range | undefined;
    for (const [index, row] of (rendering.rows ?? []).entries()) {
      if (!row.origin || vscode.Uri.parse(row.origin.uri).toString() !== this.docURI.toString()) {
        continue;
      }
      const range = toRange(row.origin.range);
      if (!range.contains(at)) {
        continue;
      }
      if (!foundRange || foundRange.contains(range)) {
        found = index;
        foundRange = range;
      }
    }
    return found;
  }

  private receive(message: FromWebview): void {
    switch (message.type) {
      case "ready":
        // A webview restored after a reload says what it drew besides the view; the panel draws it again.
        if (message.include !== undefined && this.include.length === 0) {
          this.include = message.include;
        }
        this.refresh();
        return;
      case "pick":
        this.select(message.view, true);
        this.refresh();
        return;
      case "style":
        // The setting's change notification restyles this panel and every other.
        setDiagramStyle(this.docURI, message.style).catch((err: unknown) => this.fail(errorMessage(err)));
        return;
      case "reveal":
        void this.revealSource(message.id, message.drawn);
        return;
      case "revealRow":
        void this.revealRow(message.row, message.drawn);
        return;
      case "edit":
        void this.edit(message.action, message.drawn);
        return;
      case "related":
        void this.showRelated(message.id, message.drawn);
        return;
      case "hide":
        void this.hide(message.id, message.drawn);
        return;
      case "place":
        void this.place(message.nodes, message.edges, message.drawn);
        return;
      case "reparent":
        void this.reparent(message.id, message.owner, message.nodes, message.edges, message.drawn);
        return;
      case "layout":
        void this.layOut(message.id, message.graph);
        return;
      case "failed":
        this.fail(message.message);
        return;
    }
  }

  // layOut asks the server's Graphviz layout to place the webview's boxes, an ask a closed panel cancels.
  // Every ask is answered: without boxes where the server has none, and the webview lays out itself.
  private async layOut(id: number, graph: LayoutParams): Promise<void> {
    const client = this.client();
    let boxes: Record<string, LayoutBox> | undefined;
    if (client && experimental(client)?.[LAYOUT_CAPABILITY] === true) {
      try {
        boxes = await askLayout(client, graph, new vscode.CancellationTokenSource(), this.disposables);
      } catch (err) {
        console.warn(`${LAYOUT_METHOD} failed: ${errorMessage(err)}`);
      }
    }
    this.post({ type: "laidOut", id, boxes });
  }

  // showRelated lists what relates to a node, by relationship kind, and includes the
  // elements the user checks in the panel's drawing; unchecking one drawn that way
  // leaves it out again. Nothing is written to the model.
  private async showRelated(id: string, drawn: number): Promise<void> {
    const client = this.client();
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    const node = this.node(this.rendering, id);
    if (!client || !node?.fqn) {
      void vscode.window.showWarningMessage(`${node?.name || "This node"} has no qualified name to look up related elements by.`);
      return;
    }
    // The checklist is for the view on screen now; one that changes meanwhile starts afresh, and the answer is dropped.
    const view = this.selected;
    try {
      const params: RelatedElementsParams = { textDocument: { uri: this.docURI.toString() }, element: node.fqn };
      const result = await client.sendRequest<RelatedElementsResult>(RELATED_ELEMENTS_METHOD, params);
      if (this.selected !== view) {
        return;
      }
      const drawn = new Set(this.rendering.nodes.flatMap((drawnNode) => (drawnNode.fqn === undefined ? [] : [drawnNode.fqn])));
      const items = relatedPickItems(result, this.include, drawn);
      if (items.length === 0) {
        void vscode.window.showInformationMessage(`${node.fqn} relates to nothing a diagram can include.`);
        return;
      }
      const picked = await vscode.window.showQuickPick(items.map(quickPickItem), {
        title: `Related elements of ${node.fqn}`,
        placeHolder: "Checked elements are drawn in this panel; the view is not edited",
        canPickMany: true,
        matchOnDescription: true,
        matchOnDetail: true,
      });
      if (picked === undefined || this.selected !== view) {
        return;
      }
      this.include = includeAfterPick(this.include, items, picked);
      this.refresh();
    } catch (err) {
      this.fail(errorMessage(err));
    }
  }

  // hide leaves an included node out of the drawing again; a node the view's own
  // content draws is not the panel's to hide.
  private hide(id: string, drawn: number): void {
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    const node = this.node(this.rendering, id);
    if (!node?.fqn || node.included !== true) {
      void vscode.window.showWarningMessage(`${node?.name || "This node"} is drawn by the view itself; edit the view to leave it out.`);
      return;
    }
    this.include = hiddenFrom(this.include, node.fqn);
    this.refresh();
  }

  // revealSource opens the declaration a node was built from; the id names only the drawing it was clicked on.
  private async revealSource(id: string, drawn: number): Promise<void> {
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    await this.revealOrigin(this.node(this.rendering, id)?.origin);
  }

  // revealRow opens the declaration of the element a table row lists; the row indexes the drawing it was clicked on.
  private async revealRow(row: number, drawn: number): Promise<void> {
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    await this.revealOrigin(this.rendering.rows?.[row]?.origin);
  }

  // revealOrigin opens the document and selects the identifier an origin locates.
  private async revealOrigin(origin: RenderOrigin | undefined): Promise<void> {
    if (!origin) {
      return;
    }
    // The identifier alone when the server located it: selecting the whole
    // declaration would select the element's entire body.
    const range = toRange(origin.selectionRange ?? origin.range);
    const document = await vscode.workspace.openTextDocument(vscode.Uri.parse(origin.uri));
    const editor = await vscode.window.showTextDocument(document, {
      viewColumn: vscode.ViewColumn.One,
      preserveFocus: false,
    });
    editor.selection = new vscode.Selection(range.start, range.end);
    editor.revealRange(range, vscode.TextEditorRevealType.InCenterIfOutsideViewport);
  }

  // edit applies a diagram action as a workspace edit, so it is undone like typing. The action's
  // ids name only the drawing it was offered on, which is checked again after any prompt it held open.
  private async edit(action: EditAction, drawn: number): Promise<void> {
    const rendering = this.rendering;
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    const operations = await this.operationsFor(rendering, action);
    if (!operations) {
      return;
    }
    if (!offeredOn(this.drawn, drawn)) {
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    await this.apply(rendering, operations, action);
  }

  // place writes where a drag left nodes and edges into the model as one edit, so
  // the whole gesture is one undo step. The canvas shows the drag's outcome until the
  // model changes; whenever it does not, it is redrawn from the model as it stands.
  private async place(nodes: NodePlacement[], edges: EdgePlacement[], drawn: number): Promise<void> {
    const rendering = this.rendering;
    if (!offeredOn(this.drawn, drawn)) {
      this.refresh();
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    const operations = placementOperations(rendering, nodes, edges);
    if (!operations || operations.length === 0 || !(await this.apply(rendering, operations, { kind: "place" }))) {
      this.refresh();
    }
  }

  // reparent moves a dropped node into the node it was dropped on, placed where it was
  // released, as one edit; a refusal is shown in the panel and the drop is undrawn.
  private async reparent(id: string, owner: string, nodes: NodePlacement[], edges: EdgePlacement[], drawn: number): Promise<void> {
    const rendering = this.rendering;
    if (!offeredOn(this.drawn, drawn)) {
      this.refresh();
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return;
    }
    const operations = reparentOperations(rendering, id, owner, nodes, edges);
    if (!operations) {
      this.post({ type: "revert", message: "The node cannot be moved there from this diagram." });
      return;
    }
    if (!(await this.apply(rendering, operations, { kind: "reparent", id, owner }))) {
      this.post({ type: "revert" });
    }
  }

  private async operationsFor(rendering: Rendering, action: EditAction): Promise<ModelEditOperation[] | undefined> {
    switch (action.kind) {
      case "rename":
        return this.rename(rendering, action.id);
      case "delete":
        return this.delete(rendering, action.id, false);
      case "move":
        return this.move(rendering, action.id);
      case "addMember":
        return this.addMember(rendering, action.memberKind, action.owner);
      case "addConnection":
        return this.addConnection(rendering, action.from);
    }
  }

  // A member is added to the node the menu was opened on; from the canvas, to the one
  // place that can hold it, else to the one the user picks. Without a kind, a search
  // of every kind that place admits asks for it.
  private async addMember(rendering: Rendering, kind: string | undefined, at: string | undefined): Promise<ModelEditOperation[] | undefined> {
    const node = at ? ownerOf(this.node(rendering, at), rendering.nodes) : undefined;
    if (at && !(node && declaredHere(node))) {
      return undefined;
    }
    const kinds = node
      ? addableKinds(rendering.palette, node)
      : (rendering.palette?.members ?? []).filter((candidate) => addOwners(rendering, candidate).length > 0);
    const into = node ? ` to ${node.fqn}` : "";
    const memberKind =
      kind ??
      (await vscode.window.showQuickPick(kinds, { title: `Add${into}`, placeHolder: "Search for the kind of element to add" }));
    if (memberKind === undefined) {
      return undefined;
    }
    if (!kinds.includes(memberKind)) {
      const where = node ? `in ${node.fqn}` : "from this diagram";
      void vscode.window.showErrorMessage(`A ${memberKind} cannot be declared ${where}.`);
      return undefined;
    }
    const owner: Destination | undefined = node && declaredHere(node) ? { fqn: node.fqn, node } : await this.addOwner(rendering, memberKind);
    if (!owner) {
      return undefined;
    }
    const title = `Add ${memberKind} to ${describeOwner({ fqn: owner.fqn, feature: false })}`;
    if (REFERENCE_MEMBERS.has(memberKind)) {
      const reference = await vscode.window.showInputBox({
        title,
        prompt: "The existing feature it refers to, as written from that scope (heat, or t.heat)",
        validateInput: (value) => (value.trim() === "" ? "A reference is required." : undefined),
      });
      return reference === undefined ? undefined : [{ kind: "addMember", owner: owner.fqn, memberKind, name: reference.trim() }];
    }
    const typed = rendering.palette?.typed?.includes(memberKind) ?? false;
    const entered = await vscode.window.showInputBox({
      title,
      prompt: typed ? "Name of the new element, or name : Type" : "Name of the new element",
      validateInput: (value) => validName(parseDeclared(value, typed).name),
    });
    if (entered === undefined) {
      return undefined;
    }
    const { name, type } = parseDeclared(entered, typed);
    return [{ kind: "addMember", owner: owner.fqn, memberKind, name, type }];
  }

  // addOwner is where a member added from the canvas goes: asked for only when more than one place may hold it.
  private async addOwner(rendering: Rendering, memberKind: string): Promise<Destination | undefined> {
    const found = defaultAddOwner(rendering, memberKind);
    if (found) {
      return found;
    }
    const items = addOwners(rendering, memberKind).map((owner) => ({ ...this.destinationItem(owner), owner }));
    const picked = await vscode.window.showQuickPick(items, { title: `Add ${memberKind} to`, matchOnDetail: true });
    return picked?.owner;
  }

  private destinationItem({ fqn, node: into }: Destination): vscode.QuickPickItem & { fqn: string } {
    if (into) {
      return { label: into.name, description: into.type ? `${into.kind} : ${into.type}` : into.kind, detail: into.fqn, fqn };
    }
    if (fqn === "") {
      return { label: "Document", description: "a top-level declaration", fqn };
    }
    return { label: nameSegments(fqn).at(-1) as string, description: "not drawn", detail: fqn, fqn };
  }

  // A connection joins the node the menu was opened on to one picked from those it can
  // reach; its kind is asked for when the diagram offers several.
  private async addConnection(rendering: Rendering, fromID: string): Promise<ModelEditOperation[] | undefined> {
    const from = this.node(rendering, fromID);
    if (!from || !declaredHere(from) || !isFeature(from)) {
      return undefined;
    }
    const targets = connectionTargets(from, rendering.nodes);
    if (targets.length === 0) {
      void vscode.window.showInformationMessage(`The diagram has no node ${from.name} can be connected to: both ends must be usages this document declares.`);
      return undefined;
    }
    const kinds = rendering.palette?.connections ?? [];
    const connectionKind =
      kinds.length === 1
        ? kinds[0]
        : await vscode.window.showQuickPick(kinds, { title: `Connect ${from.name}`, placeHolder: "Search for the kind of connection" });
    if (connectionKind === undefined) {
      return undefined;
    }
    const picked = await vscode.window.showQuickPick(
      targets.map((node) => ({ label: node.name, description: node.type ? `${node.kind} : ${node.type}` : node.kind, detail: this.endDetail(from, node, rendering.nodes), node })),
      { title: `${connectionKind} from ${from.name} to`, matchOnDetail: true },
    );
    const ends = picked && connectionEnds(from, picked.node, rendering.nodes);
    if (!ends) {
      return undefined;
    }
    const name = await vscode.window.showInputBox({
      title: `Add ${connectionKind} from ${ends.from} to ${ends.to}`,
      prompt: "Name (leave empty for an unnamed connection)",
      validateInput: (value) => (value.trim() === "" ? undefined : validName(value)),
    });
    if (name === undefined) {
      return undefined;
    }
    return [{ kind: "addConnection", owner: ends.owner.fqn, memberKind: connectionKind, from: ends.from, to: ends.to, name: name.trim() || undefined }];
  }

  // endDetail tells apart ends of one name: the end as the connection would spell it, and where it would be written.
  private endDetail(from: RenderNode, to: RenderNode, nodes: RenderNode[]): string | undefined {
    const ends = connectionEnds(from, to, nodes);
    return ends && `${ends.to}, written in ${describeOwner(ends.owner)}`;
  }

  private async rename(rendering: Rendering, id: string): Promise<ModelEditOperation[] | undefined> {
    const node = this.node(rendering, id);
    if (!node || !declaredHere(node)) {
      return undefined;
    }
    const newName = await vscode.window.showInputBox({
      title: `Rename ${node.fqn}`,
      value: node.name,
      validateInput: validName,
    });
    if (newName === undefined || newName.trim() === node.name) {
      return undefined;
    }
    return [{ kind: "rename", target: node.fqn, newName: newName.trim() }];
  }

  private async delete(rendering: Rendering, id: string, cascade: boolean): Promise<ModelEditOperation[] | undefined> {
    const node = this.node(rendering, id);
    if (!node || !declaredHere(node)) {
      return undefined;
    }
    if (!cascade) {
      const answer = await vscode.window.showWarningMessage(`Delete ${node.fqn}?`, { modal: true }, "Delete");
      if (answer !== "Delete") {
        return undefined;
      }
    }
    return [{ kind: "delete", target: node.fqn, cascade: cascade || undefined }];
  }

  // A move is offered the drawn declarations that admit the node's kind, and the document.
  private async move(rendering: Rendering, id: string): Promise<ModelEditOperation[] | undefined> {
    const node = this.node(rendering, id);
    if (!node || !declaredHere(node)) {
      return undefined;
    }
    const items = moveDestinations(node, rendering).map((destination) => this.destinationItem(destination));
    if (items.length === 0) {
      void vscode.window.showInformationMessage(`The diagram has no node a ${node.notation} can be moved into.`);
      return undefined;
    }
    const picked = await vscode.window.showQuickPick(items, { title: `Move ${node.fqn} to`, matchOnDetail: true });
    if (!picked) {
      return undefined;
    }
    const operation = moveOperation(node, picked.fqn);
    return operation && [operation];
  }

  private node(rendering: Rendering, id: string): RenderNode | undefined {
    return rendering.nodes.find((node) => node.id === id);
  }

  // apply has the server compute the operations' edit and applies it; it reports
  // whether the document changed.
  private async apply(rendering: Rendering, operations: ModelEditOperation[], action: AppliedAction): Promise<boolean> {
    const client = this.client();
    if (!client || !supportsEdit(client)) {
      this.fail("The language server does not serve model edits.");
      return false;
    }
    const document = vscode.workspace.textDocuments.find(
      (candidate) => candidate.uri.toString() === this.docURI.toString(),
    );
    if (!document) {
      this.fail("The document is not open, so it cannot be edited.");
      return false;
    }
    let edit = await this.compute(client, document, rendering, operations, action);
    if (!edit) {
      return false;
    }
    // A document the server read from disk is opened first, so the edit is computed
    // against a buffer, versioned and synced to the server like the others.
    const unopened = unopenedDocuments(edit, openVersion);
    if (unopened.length > 0) {
      try {
        await Promise.all(unopened.map((uri) => vscode.workspace.openTextDocument(vscode.Uri.parse(uri))));
      } catch (err) {
        this.fail(`${unopened.map(fileLabel).join(", ")} could not be opened for the edit: ${errorMessage(err)}`);
        return false;
      }
      edit = await this.compute(client, document, rendering, operations, action);
      if (!edit) {
        return false;
      }
      const still = unopenedDocuments(edit, openVersion);
      if (still.length > 0) {
        this.fail(`${still.map(fileLabel).join(", ")} is not synced with the language server, so the edit is not applied.`);
        return false;
      }
    }
    const converted = await client.protocol2CodeConverter.asWorkspaceEdit(edit);
    // Checked and applied in one turn: applyEdit pins each document to the version compared here,
    // and VS Code refuses the edit if any moves on before it lands.
    const stale = staleDocuments(edit, openVersion);
    if (stale.length > 0) {
      this.output.appendLine(`Model edit not applied: ${describeStale(stale)}`);
      void vscode.window.showWarningMessage(describeStale(stale));
      return false;
    }
    // One applyEdit call, so every document changes together and one undo reverts them all.
    if (!(await vscode.workspace.applyEdit(converted))) {
      void vscode.window.showErrorMessage("VS Code did not apply the edit.");
      return false;
    }
    return true;
  }

  // compute asks the server for the edit; a stale rendering, a refusal or an error is told and yields nothing.
  private async compute(
    client: LanguageClient,
    document: vscode.TextDocument,
    rendering: Rendering,
    operations: ModelEditOperation[],
    action: AppliedAction,
  ): Promise<WorkspaceEdit | undefined> {
    let result: ApplyModelEditResult;
    try {
      const params = editParams(document.uri.toString(), rendering, operations);
      result = await client.sendRequest<ApplyModelEditResult>(APPLY_MODEL_EDIT_METHOD, params);
    } catch (err) {
      void vscode.window.showErrorMessage(`The edit could not be computed: ${errorMessage(err)}`);
      return undefined;
    }
    // The names acted on may spell other declarations now: redraw, do not retry.
    if (result.stale) {
      this.refresh();
      void vscode.window.showWarningMessage(REDRAWN_MESSAGE);
      return undefined;
    }
    if (result.refused) {
      await this.refused(rendering, result, action);
      return undefined;
    }
    if (!result.edit) {
      this.fail("The language server answered with neither an edit nor a refusal.");
      return undefined;
    }
    return result.edit;
  }

  // A delete refused for references is offered again as a cascade, and applied if
  // taken up; anything else is just told.
  private async refused(rendering: Rendering, result: ApplyModelEditResult, action: AppliedAction): Promise<boolean> {
    const refused = result.refused ?? [];
    const message = describeRefusal(refused);
    this.output.appendLine(`Model edit refused:\n${message}`);
    if (action.kind === "delete" && refused.some((refusal) => refusal.failure === "delete-referenced")) {
      const referring = referrersByFile(refused, this.docURI.toString());
      const answer = await vscode.window.showWarningMessage(
        `${message}\n\nDelete the referring declarations too?`,
        { modal: true, detail: referring.join("\n") },
        "Delete all",
      );
      if (answer === "Delete all") {
        const operations = await this.delete(rendering, action.id, true);
        if (operations) {
          return this.apply(rendering, operations, { kind: "delete", id: action.id });
        }
      }
      return false;
    }
    if (action.kind === "reparent") {
      this.post({ type: "revert", message });
      return false;
    }
    void vscode.window.showErrorMessage(message);
    return false;
  }

  private post(message: ToWebview): void {
    if (!this.disposed) {
      void this.panel.webview.postMessage(message);
    }
  }
}

/** AppliedAction is what an edit was made for: a menu action, or a drag on the canvas. */
type AppliedAction = EditAction | { kind: "place" } | { kind: "reparent"; id: string; owner: string };

/** supportsEdit reports whether the server advertised the model-edit capability. */
function supportsEdit(client: LanguageClient): boolean {
  return experimental(client)?.[APPLY_MODEL_EDIT_CAPABILITY] === true;
}

/** quickPickItem is a checklist line as the quick pick shows it: a heading as a separator, an element checkable. */
function quickPickItem(item: RelatedPickItem): vscode.QuickPickItem & RelatedPickItem {
  return item.heading ? { ...item, kind: vscode.QuickPickItemKind.Separator } : item;
}

/** supportsPalette reports whether the server colours a rendering's nodes by the palette asked for. */
function supportsPalette(client: LanguageClient): boolean {
  return experimental(client)?.[RENDER_PALETTE_CAPABILITY] === true;
}

/** supportsShown is the elements of shown the server lists among those its render request draws; none from a server predating them. */
function supportedShown(client: LanguageClient, shown: string[]): string[] {
  const listed = serverElements(experimental(client));
  return shown.filter((element) => listed.includes(element));
}

/** supportsStyle reports whether the server lists a drawing style among those its render request draws. */
function supportsStyle(client: LanguageClient, style: string): boolean {
  return serverStyles(experimental(client)).includes(style);
}

/** renderHint says what of the chosen look the server could not draw, if anything. */
export function renderHint(noPalette: boolean, noStyle: boolean): string | undefined {
  if (noPalette) {
    return NO_PALETTE_HINT;
  }
  return noStyle ? NO_STYLE_HINT : undefined;
}

/** supportsCrossDocument reports whether the server advertised the cross-document diagram contract. */
function supportsCrossDocument(client: LanguageClient): boolean {
  return experimental(client)?.[CROSS_DOCUMENT_CAPABILITY] === true;
}

/** openVersion is the version of the open buffer at a URI, or nothing when no buffer holds it. */
function openVersion(uri: string): number | undefined {
  const key = vscode.Uri.parse(uri).toString();
  return vscode.workspace.textDocuments.find((candidate) => candidate.uri.toString() === key)?.version;
}

/** supportsRender reports whether the server advertised the render capability. */
function supportsRender(client: LanguageClient): boolean {
  return experimental(client)?.[RENDER_CAPABILITY] === true;
}

function experimental(client: LanguageClient): Record<string, unknown> | undefined {
  return client.initializeResult?.capabilities?.experimental as Record<string, unknown> | undefined;
}

function editorInfo(editor: vscode.TextEditor): { uri: string; languageId: string } {
  return { uri: editor.document.uri.toString(), languageId: editor.document.languageId };
}

function basename(uri: vscode.Uri): string {
  const parts = uri.path.split("/");
  return parts[parts.length - 1] || uri.toString();
}

function toRange(range: { start: { line: number; character: number }; end: { line: number; character: number } }): vscode.Range {
  return new vscode.Range(
    new vscode.Position(range.start.line, range.start.character),
    new vscode.Position(range.end.line, range.end.character),
  );
}

function errorMessage(err: unknown): string {
  if (err && typeof err === "object" && "message" in err) {
    return String((err as { message: unknown }).message);
  }
  return String(err);
}

/** webviewOptions lets the panel run scripts and load resources from this installation's bundle only. */
function webviewOptions(extensionUri: vscode.Uri): vscode.WebviewOptions {
  return { enableScripts: true, localResourceRoots: [vscode.Uri.joinPath(extensionUri, "dist")] };
}

/**
 * html is the panel's document. Scripts are the bundled webview script alone,
 * allowed by nonce, and its WASM router is fetched from this installation's
 * bundle; nothing is loaded from the network: the diagram is drawn as SVG.
 */
function html(
  webview: vscode.Webview,
  extensionUri: vscode.Uri,
  docURI: vscode.Uri,
  selected: string,
): string {
  const script = webview.asWebviewUri(vscode.Uri.joinPath(extensionUri, "dist", "webview.js"));
  const nonce = randomNonce();
  const csp = [
    "default-src 'none'",
    `img-src ${webview.cspSource} data:`,
    `style-src ${webview.cspSource} 'unsafe-inline'`,
    `font-src ${webview.cspSource} data:`,
    `script-src 'nonce-${nonce}' 'wasm-unsafe-eval'`,
    `connect-src ${webview.cspSource}`,
  ].join("; ");
  const avoid = webview.asWebviewUri(vscode.Uri.joinPath(extensionUri, "dist", "libavoid.wasm")).toString();
  const state = attribute(JSON.stringify({ uri: docURI.toString(), view: selected, avoid }));
  return `<!DOCTYPE html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta http-equiv="Content-Security-Policy" content="${csp}" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>SysML diagram</title>
    <style>
      body { margin: 0; padding: 0.5rem; font-family: var(--vscode-font-family); color: var(--vscode-foreground);
        box-sizing: border-box; height: 100vh; display: flex; flex-direction: column; }
      #bar { display: flex; align-items: center; gap: 0.5rem; padding-bottom: 0.5rem; flex-wrap: wrap; }
      #nav { display: inline-flex; align-items: center; gap: 0.25rem; margin-left: auto; white-space: nowrap; }
      #nav button { font: inherit; padding: 0 0.5rem; min-width: 1.75rem; height: 1.6rem; cursor: pointer;
        color: var(--vscode-button-secondaryForeground, var(--vscode-foreground));
        background: var(--vscode-button-secondaryBackground, transparent);
        border: 1px solid var(--vscode-button-border, var(--vscode-widget-border, transparent)); border-radius: 2px; }
      #nav button:hover { background: var(--vscode-button-secondaryHoverBackground, var(--vscode-toolbar-hoverBackground)); }
      #nav button:focus-visible { outline: 1px solid var(--vscode-focusBorder); outline-offset: 1px; }
      #relations { position: relative; font-size: 0.9em; margin: 0; }
      #relations > summary { cursor: pointer; list-style: none; padding: 0.15rem 0.5rem; border-radius: 2px;
        border: 1px solid var(--vscode-button-border, var(--vscode-widget-border, transparent));
        background: var(--vscode-button-secondaryBackground, transparent); color: var(--vscode-button-secondaryForeground, var(--vscode-foreground)); }
      #relations > summary::-webkit-details-marker { display: none; }
      #relations.filtered > summary { border-color: var(--vscode-focusBorder); }
      #relation-list { position: absolute; z-index: 10; left: 0; top: calc(100% + 0.25rem); min-width: 14rem; max-height: 60vh; overflow-y: auto;
        padding: 0.35rem 0.5rem; background: var(--vscode-editorWidget-background); color: var(--vscode-editorWidget-foreground, var(--vscode-foreground));
        border: 1px solid var(--vscode-widget-border, var(--vscode-editorWidget-border)); box-shadow: 0 2px 8px var(--vscode-widget-shadow); }
      #relation-list label { display: flex; align-items: center; gap: 0.4rem; padding: 0.1rem 0; white-space: nowrap; cursor: pointer; }
      #relation-list .count { margin-left: auto; opacity: 0.7; font-variant-numeric: tabular-nums; }
      #nav button#auto-layout, #nav button#reset-layout { margin-left: 0.25rem; }
      #zoom { min-width: 3.2em; text-align: center; font-size: 0.9em; opacity: 0.8; font-variant-numeric: tabular-nums; }
      #view { flex: 1 1 auto; max-width: 30rem; }
      #style { max-width: 14rem; }
      #kind { opacity: 0.8; font-size: 0.9em; }
      #status { color: var(--vscode-errorForeground); min-height: 1.2em; font-size: 0.9em; white-space: pre-wrap; }
      #status.hint { color: var(--vscode-descriptionForeground, var(--vscode-foreground)); }
      /* The diagram is the scroll container, so the viewport is its scroll offsets and the toolbar stays put. */
      #diagram { overflow: auto; flex: 1 1 auto; min-height: 0; }
      #diagram.panning, #diagram.panning * { cursor: grabbing; }
      #menu { position: fixed; z-index: 10; min-width: 12rem; max-height: calc(100vh - 1rem); overflow-y: auto;
        padding: 0.25rem 0; margin: 0; list-style: none;
        background: var(--vscode-menu-background, var(--vscode-editorWidget-background));
        color: var(--vscode-menu-foreground, var(--vscode-foreground));
        border: 1px solid var(--vscode-menu-border, var(--vscode-widget-border)); box-shadow: 0 2px 8px rgba(0, 0, 0, 0.35); }
      #menu li { padding: 0.25rem 1rem; cursor: pointer; white-space: nowrap; }
      #menu li:hover { background: var(--vscode-menu-selectionBackground); color: var(--vscode-menu-selectionForeground); }
      #menu li.separator { height: 0; padding: 0; margin: 0.25rem 0; border-top: 1px solid var(--vscode-menu-separatorBackground, var(--vscode-widget-border)); cursor: default; }
      #menu li.title { opacity: 0.7; cursor: default; font-size: 0.9em; }
      #menu li.disabled { opacity: 0.5; cursor: default; }
      #menu li.disabled:hover { background: transparent; color: inherit; }
      #diagram.stale { opacity: 0.45; }
      #diagram:focus { outline: none; }
      #diagram svg { display: block; font-family: var(--vscode-font-family); user-select: none; touch-action: none; }
      #diagram.dragging, #diagram.dragging * { cursor: grabbing; }
      #diagram.dragging.refused, #diagram.dragging.refused * { cursor: not-allowed; }
      #diagram g.lifted { opacity: 0.75; }
      #diagram .opensysml-drop-target > .shape, #diagram .opensysml-drop-target > g.shape > circle {
        stroke: var(--vscode-focusBorder); stroke-width: 3px; stroke-dasharray: 6 3;
        fill: var(--vscode-editor-selectionBackground, var(--vscode-list-activeSelectionBackground));
      }
      #diagram g.opensysml-node { cursor: pointer; }
      #diagram g.opensysml-node.movable { cursor: grab; }
      #diagram g.opensysml-node.included > .shape, #diagram g.opensysml-node.included > g.shape > * { stroke-dasharray: 6 3; }
      #diagram .shape { fill: var(--vscode-editorWidget-background, var(--vscode-editor-background)); stroke: var(--vscode-foreground); stroke-width: 1.25px; }
      #diagram .shape.container { fill: var(--vscode-sideBar-background, var(--vscode-editor-background)); }
      #diagram .shape.filled { fill: var(--vscode-foreground); }
      #diagram .port-shape { fill: var(--vscode-editorWidget-background, var(--vscode-editor-background)); stroke: var(--vscode-foreground); stroke-width: 1.25px; }
      #diagram .port-shape.container { fill: var(--vscode-sideBar-background, var(--vscode-editor-background)); }
      #diagram .port-shape.filled { fill: var(--vscode-foreground); }
      #diagram .port-label { fill: var(--vscode-foreground); font-size: 0.85em; }
      #diagram .pin-arrow { fill: var(--vscode-foreground); font-size: 8px; pointer-events: none; }
      #diagram .shape.mark { stroke: none; }
      #diagram .label { fill: var(--vscode-foreground); }
      #diagram .label .head { font-weight: 600; }
      #diagram .label .keyword { font-size: 0.85em; opacity: 0.8; }
      #diagram .label .detail { font-size: 0.9em; opacity: 0.9; }
      #diagram .collapsed { fill: var(--vscode-foreground); opacity: 0.7; }
      #diagram .line { fill: none; stroke: var(--vscode-foreground); stroke-width: 1.25px; }
      #diagram .lifeline { stroke: var(--vscode-foreground); stroke-width: 1px; stroke-dasharray: 6 4; opacity: 0.6; }
      #diagram .succession .line, #diagram .import .line, #diagram .derive .line, #diagram .refine .line,
      #diagram .dependency .line, #diagram .anchor .line, #diagram .succession-flow .line, #diagram .expose .line,
      #diagram .dependency-client .line { stroke-dasharray: 5 4; }
      #diagram .shape.item { fill: none; stroke: none; }
      #diagram .arrow-fill { fill: var(--vscode-foreground); }
      #diagram .arrow-line { fill: none; stroke: var(--vscode-foreground); stroke-width: 1.25px; }
      #diagram .arrow-hollow { fill: var(--vscode-editor-background); stroke: var(--vscode-foreground); stroke-width: 1px; }
      #diagram .edge-label { fill: var(--vscode-foreground); font-size: 0.85em; paint-order: stroke; stroke: var(--vscode-editor-background); stroke-width: 3px; stroke-linejoin: round; }
      #diagram .waypoint { fill: var(--vscode-editor-background); stroke: var(--vscode-focusBorder); stroke-width: 1.5px; cursor: move; }
      #diagram .segment { fill: var(--vscode-focusBorder); opacity: 0; cursor: copy; }
      #diagram .segment:hover, #diagram .waypoint:hover { opacity: 1; }
      #diagram svg:hover .segment { opacity: 0.45; }
      #diagram .opensysml-selected > .shape, #diagram .opensysml-selected > g.shape > circle {
        stroke: var(--vscode-focusBorder); stroke-width: 3px;
      }
      /* A clicked node is the focus: it, its neighbours and the edges between them stay; the rest dims. */
      #diagram svg.has-focus g.opensysml-node:not(.related), #diagram svg.has-focus g.opensysml-edge:not(.related),
      #diagram svg.has-focus g.edge-handles:not(.related) { opacity: 0.22; }
      #diagram g.opensysml-node.related > .shape, #diagram g.opensysml-node.related > g.shape > circle {
        stroke: var(--vscode-textLink-activeForeground, var(--vscode-focusBorder)); stroke-width: 2px;
      }
      #diagram g.opensysml-node.focus > .shape, #diagram g.opensysml-node.focus > g.shape > circle {
        stroke: var(--vscode-textLink-activeForeground, var(--vscode-focusBorder)); stroke-width: 3.5px;
      }
      #diagram g.opensysml-edge.related .line { stroke: var(--vscode-textLink-activeForeground, var(--vscode-focusBorder)); stroke-width: 2px; }
      #diagram table.opensysml-table { border-collapse: collapse; font-size: 0.9em; }
      #diagram .opensysml-table th, #diagram .opensysml-table td { text-align: left; padding: 0.25rem 0.75rem; border-bottom: 1px solid var(--vscode-widget-border, var(--vscode-editorWidget-border)); white-space: nowrap; }
      #diagram .opensysml-table th { font-weight: 600; position: sticky; top: 0; background: var(--vscode-editor-background); }
      #diagram .opensysml-table tr.located { cursor: pointer; }
      #diagram .opensysml-table tr.located:hover { background: var(--vscode-list-hoverBackground); }
      #diagram .opensysml-table tr.opensysml-selected { background: var(--vscode-list-activeSelectionBackground); color: var(--vscode-list-activeSelectionForeground); }
      #diagram .empty { opacity: 0.8; }
      #diagram .start { display: flex; flex-wrap: wrap; align-items: center; gap: 0.5rem; }
      #diagram .start p { margin: 0; flex-basis: 100%; }
      #diagram .start button, #bar > button { font: inherit; padding: 0.2rem 0.75rem; cursor: pointer; border-radius: 2px;
        color: var(--vscode-button-secondaryForeground, var(--vscode-foreground));
        background: var(--vscode-button-secondaryBackground, transparent);
        border: 1px solid var(--vscode-button-border, var(--vscode-widget-border, transparent)); }
      #diagram .start button:hover, #bar > button:hover { background: var(--vscode-button-secondaryHoverBackground, var(--vscode-toolbar-hoverBackground)); }
      #diagram .start button:focus-visible, #bar > button:focus-visible { outline: 1px solid var(--vscode-focusBorder); outline-offset: 1px; }
      /* The pilot visualizer's Standard B&W, as the DOT and PlantUML forms draw it; a palette's fills ride on each shape. */
      #diagram.pilot { background: white; color: black; }
      #diagram.pilot svg { font-family: Arial, Helvetica, "Liberation Sans", sans-serif; }
      #diagram.pilot .shape { fill: var(--node-fill, white); stroke: var(--node-border, #181818); stroke-width: 0.5px; }
      #diagram.pilot .shape.container { fill: var(--node-fill, white); }
      #diagram.pilot .shape.usage { rx: 10px; }
      #diagram.pilot .shape.package { rx: 0; stroke-width: 1.5px; }
      #diagram.pilot .shape.region { rx: 0; stroke-dasharray: 4 4; }
      #diagram.pilot .shape.filled { fill: black; stroke: black; }
      #diagram.pilot .port-shape { fill: var(--node-fill, white); stroke: var(--node-border, #181818); stroke-width: 0.5px; }
      #diagram.pilot .port-shape.container { fill: var(--node-fill, white); }
      #diagram.pilot .port-shape.package { stroke-width: 1.5px; }
      #diagram.pilot .port-shape.region { stroke-dasharray: 4 4; }
      #diagram.pilot .port-shape.filled { fill: black; stroke: black; }
      #diagram.pilot .port-label { fill: black; }
      #diagram.pilot .label { fill: black; }
      #diagram.pilot .label .head { font-weight: bold; }
      #diagram.pilot .label .keyword { font-style: italic; font-size: 0.72em; opacity: 1; }
      #diagram.pilot .label .detail { opacity: 1; }
      #diagram.pilot .collapsed { fill: black; }
      #diagram.pilot .line { stroke: #181818; stroke-width: 1px; }
      #diagram.pilot .connection .line { stroke-width: 3px; }
      #diagram.pilot .lifeline { stroke: #181818; }
      #diagram.pilot .arrow-fill { fill: #181818; }
      #diagram.pilot .arrow-line { stroke: #181818; stroke-width: 1px; }
      #diagram.pilot .arrow-hollow { fill: white; stroke: #181818; }
      #diagram.pilot .edge-label { fill: black; stroke: white; }
      #diagram.pilot .waypoint { fill: white; }
      #diagram.pilot .opensysml-drop-target > .shape, #diagram.pilot .opensysml-drop-target > g.shape > circle {
        stroke: var(--vscode-focusBorder); stroke-width: 3px; stroke-dasharray: 6 3; fill: #dbe9ff;
      }
      #diagram.pilot .opensysml-selected > .shape, #diagram.pilot .opensysml-selected > g.shape > circle {
        stroke: var(--vscode-focusBorder); stroke-width: 3px;
      }
      #diagram.pilot .opensysml-table th, #diagram.pilot .opensysml-table td { border-color: #181818; }
      #diagram.pilot .opensysml-table th { background: white; }
      #diagram.pilot .opensysml-table tr.located:hover { background: #eee; }
      #diagram.pilot .opensysml-table tr.opensysml-selected { background: #dbe9ff; color: black; }
      /* Cameo Systems Modeler's look over the pilot's rules: 11px Arial, pale-yellow gradient fills, thin dark borders. */
      #diagram.cameo svg { font-family: Arial, Helvetica, "Liberation Sans", sans-serif; font-size: 11px; }
      #diagram.cameo .shape { fill: var(--node-fill, url(#cameo-fill)); stroke: var(--node-border, #5B5B59); stroke-width: 1px; }
      #diagram.cameo .shape.container { fill: var(--node-fill, url(#cameo-fill)); }
      #diagram.cameo .shape.usage { rx: 8px; }
      #diagram.cameo .shape.filled { fill: #424242; stroke: #424242; }
      #diagram.cameo .port-shape { fill: var(--node-fill, url(#cameo-fill)); stroke: var(--node-border, #5B5B59); stroke-width: 1px; }
      #diagram.cameo .port-shape.container { fill: var(--node-fill, url(#cameo-fill)); }
      #diagram.cameo .port-shape.filled { fill: #424242; stroke: #424242; }
      #diagram.cameo .port-label { fill: #424242; }
      #diagram.cameo .label { fill: #424242; }
      #diagram.cameo .label .keyword { font-style: normal; font-size: 0.82em; }
      #diagram.cameo .collapsed { fill: #424242; }
      #diagram.cameo .line { stroke: #424242; }
      #diagram.cameo .connection .line { stroke-width: 1px; }
      #diagram.cameo .arrow-fill { fill: #424242; }
      #diagram.cameo .arrow-line { stroke: #424242; }
      #diagram.cameo .arrow-hollow { fill: white; stroke: #424242; }
      #diagram.cameo .edge-label { fill: #424242; }
      details { margin-top: 0.75rem; font-size: 0.9em; }
      pre { white-space: pre-wrap; }
    </style>
  </head>
  <body data-state='${state}'>
${PANEL_MARKUP}
    <script nonce="${nonce}" src="${script}"></script>
  </body>
</html>`;
}

// attribute escapes a value written into an HTML attribute. A document path or a
// quoted view name may hold any of these, and one of them would end the value.
function attribute(value: string): string {
  return value
    .replaceAll("&", "&amp;")
    .replaceAll("'", "&#39;")
    .replaceAll('"', "&quot;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;");
}

// randomNonce is a per-page nonce, so only the script this page shipped runs.
function randomNonce(): string {
  return randomBytes(16).toString("hex");
}
