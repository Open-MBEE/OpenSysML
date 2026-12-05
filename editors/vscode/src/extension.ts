import { accessSync, constants } from "node:fs";
import { delimiter, dirname, join } from "node:path";
import * as vscode from "vscode";
import {
  ClientCapabilities,
  DidChangeConfigurationNotification,
  LanguageClient,
  LanguageClientOptions,
  ServerOptions,
  StaticFeature,
  TransportKind,
} from "vscode-languageclient/node";

import { DiagramPanels } from "./diagram";
import { DocumentRendering } from "./document";
import { CROSS_DOCUMENT_CAPABILITY, STDLIB_SCHEME, WATCHES_FILES_CAPABILITY } from "./protocol";
import { SHOW_REFERENCES_COMMAND, showReferencesArguments } from "./references";
import { ElementRunner } from "./run";
import { documentSelector } from "./selector";
import { declaredVersion, serverReport } from "./serverinfo";
import { SERVER_SETTING_SECTIONS, serverSettings } from "./settings";
import { StdlibDocuments } from "./stdlib";

const EXECUTABLE = process.platform === "win32" ? "sysml-lsp.exe" : "sysml-lsp";
const TOOL = process.platform === "win32" ? "sysml.exe" : "sysml";

// Tells the server the diagram panel pins another document's declarations to
// the text they were drawn from, so renderings may name them, and that the
// extension's own watcher reports file changes, so the server registers none.
const experimentalFeature: StaticFeature = {
  fillClientCapabilities(capabilities: ClientCapabilities): void {
    capabilities.experimental = {
      ...(capabilities.experimental as object | undefined),
      [CROSS_DOCUMENT_CAPABILITY]: true,
      [WATCHES_FILES_CAPABILITY]: true,
    };
  },
  initialize(): void {},
  getState() {
    return { kind: "static" as const };
  },
  clear(): void {},
};

let client: LanguageClient | undefined;
let output: vscode.OutputChannel;
let watcher: vscode.FileSystemWatcher;
let diagrams: DiagramPanels;
let documents: DocumentRendering;
let stdlib: StdlibDocuments;
let runner: ElementRunner;
// The server started last, which the `sysml` a code lens runs is looked for beside.
let serverCommand: string | undefined;
// The extension's own version, which the server it reaches is compared against.
let extensionVersion = "";
// Start/stop run one at a time: overlapping restarts would otherwise leave an
// unreferenced client, and its server process, running forever.
let queue: Promise<void> = Promise.resolve();

export async function activate(context: vscode.ExtensionContext): Promise<void> {
  output = vscode.window.createOutputChannel("SysML v2");
  context.subscriptions.push(output);
  extensionVersion = declaredVersion(context.extension.packageJSON);

  // One watcher for the whole session: a per-start watcher would outlive the
  // client that used it and pile up over restarts.
  // The project interchange file and archives are watched too: a usage added
  // or a project installed changes which installed projects the server indexes.
  watcher = vscode.workspace.createFileSystemWatcher("**/{*.sysml,*.kerml,*.kpar,.project.json}");
  context.subscriptions.push(watcher);

  // The panel is the client of the server's render methods, and is registered
  // only once a server that serves them has started.
  diagrams = new DiagramPanels(context.extensionUri, output, context.workspaceState);
  documents = new DocumentRendering(output);
  stdlib = new StdlibDocuments(output);
  runner = new ElementRunner(output, resolveTool);
  context.subscriptions.push(
    diagrams,
    documents,
    stdlib,
    runner,
    vscode.commands.registerCommand("opensysml.restartServer", () => restart()),
    // The server binary is resolved at start, so pointing the setting at a fresh
    // build takes effect on the next restart rather than on reload.
    vscode.workspace.onDidChangeConfiguration((event) => {
      if (event.affectsConfiguration("opensysml.server")) {
        void restart();
      } else if (SERVER_SETTING_SECTIONS.some((section) => event.affectsConfiguration(section))) {
        // The server's own settings reach it while it runs, without a restart.
        void client?.sendNotification(DidChangeConfigurationNotification.type, {
          settings: serverSettings(vscode.workspace.getConfiguration("opensysml")),
        });
      }
    }),
    vscode.workspace.onDidGrantWorkspaceTrust(() => void restart()),
  );

  await enqueue(startClient);
}

export async function deactivate(): Promise<void> {
  await enqueue(stopClient);
}

function restart(): Promise<void> {
  return enqueue(async () => {
    await stopClient();
    await startClient();
  });
}

// enqueue chains work onto the queue, so each step observes the previous one's
// result rather than a half-applied state.
function enqueue(work: () => Promise<void>): Promise<void> {
  queue = queue.then(work, work);
  return queue;
}

async function startClient(): Promise<void> {
  const config = vscode.workspace.getConfiguration("opensysml");
  if (!config.get<boolean>("server.enabled", true)) {
    output.appendLine("Language server disabled by opensysml.server.enabled; highlighting only.");
    return;
  }

  if (!vscode.workspace.isTrusted) {
    output.appendLine("Restricted Mode: a sysml-lsp build in the workspace's bin/ is skipped; using a configured or PATH server.");
  }
  const command = resolveServer(config.get<string>("server.path", "").trim());
  if (!command) {
    void vscode.window.showWarningMessage(
      `Could not find ${EXECUTABLE}. Build it with \`make build\` and set "opensysml.server.path", or put it on your PATH. Syntax highlighting still works.`,
    );
    return;
  }
  serverCommand = command;
  output.appendLine(`Starting ${command}`);

  const args = config.get<string[]>("server.args", []);
  const serverOptions: ServerOptions = {
    run: { command, args, transport: TransportKind.stdio },
    debug: { command, args, transport: TransportKind.stdio },
  };
  const clientOptions: LanguageClientOptions = {
    documentSelector: documentSelector(STDLIB_SCHEME),
    outputChannel: output,
    initializationOptions: serverSettings(config),
    synchronize: { fileEvents: watcher },
    middleware: {
      // A reference-count lens resolves to the editor's references peek, whose
      // arguments the server can only state in protocol form.
      resolveCodeLens: async (lens, token, next) => {
        const resolved = await next(lens, token);
        const converter = client?.protocol2CodeConverter;
        if (resolved?.command?.command === SHOW_REFERENCES_COMMAND && converter) {
          const args = showReferencesArguments(resolved.command.arguments, converter);
          if (args) {
            resolved.command = { ...resolved.command, arguments: args };
          }
        }
        return resolved;
      },
    },
  };

  client = new LanguageClient("opensysml", "SysML v2 Language Server", serverOptions, clientOptions);
  client.registerFeature(experimentalFeature);
  try {
    await client.start();
    output.appendLine(serverReport(extensionVersion, client.initializeResult?.serverInfo));
  } catch (err) {
    client = undefined;
    void vscode.window.showErrorMessage(`SysML v2 language server failed to start: ${String(err)}`);
  }
  diagrams.attach(client);
  documents.attach(client);
  stdlib.attach(client);
}

async function stopClient(): Promise<void> {
  const running = client;
  client = undefined;
  diagrams.detach();
  documents.detach();
  stdlib.detach();
  if (running) {
    await running.stop();
  }
}

// resolveServer prefers the configured path, then a build in the open
// workspace's bin/, then the executable on PATH.
function resolveServer(configured: string): string | undefined {
  if (configured) {
    return isExecutable(configured) ? configured : undefined;
  }
  if (!vscode.workspace.isTrusted) {
    return onPath(EXECUTABLE);
  }
  for (const folder of vscode.workspace.workspaceFolders ?? []) {
    const candidate = join(folder.uri.fsPath, "bin", EXECUTABLE);
    if (isExecutable(candidate)) {
      return candidate;
    }
  }
  return onPath(EXECUTABLE);
}

// resolveTool finds the `sysml` a code lens runs: beside the server in use,
// then in an open workspace's bin/, then on PATH.
function resolveTool(): string | undefined {
  if (serverCommand) {
    const sibling = join(dirname(serverCommand), TOOL);
    if (isExecutable(sibling)) {
      return sibling;
    }
  }
  if (vscode.workspace.isTrusted) {
    for (const folder of vscode.workspace.workspaceFolders ?? []) {
      const candidate = join(folder.uri.fsPath, "bin", TOOL);
      if (isExecutable(candidate)) {
        return candidate;
      }
    }
  }
  return onPath(TOOL);
}

function onPath(executable: string): string | undefined {
  for (const dir of (process.env.PATH ?? "").split(delimiter)) {
    if (dir && isExecutable(join(dir, executable))) {
      return join(dir, executable);
    }
  }
  return undefined;
}

function isExecutable(path: string): boolean {
  try {
    accessSync(path, constants.X_OK);
    return true;
  } catch {
    return false;
  }
}
