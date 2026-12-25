// The extension manifest's diagram contributions: what keys open a diagram, from
// where, and that nothing they name is missing or fires outside a model file.
import assert from "node:assert/strict";
import { test } from "node:test";

import * as manifest from "../package.json";
import { AUTO_OPEN_SETTING } from "./autoopen";
import { DEFAULT_IMPORT_INTO, IMPORT_INTO_SETTING, IMPORT_INTOS } from "./importdiagram";
import { DEFAULT_OPEN_IN, DEFAULT_ROUTING, DEFAULT_STYLE, OPEN_IN_SETTING, OPEN_INS, ROUTING_SETTING, ROUTINGS, STYLE_SETTING, STYLES } from "./style";
import { MODEL_LANGUAGES, PANEL_TYPE } from "./target";

interface Keybinding {
  command: string;
  key: string;
  mac?: string;
  when?: string;
}

interface MenuItem {
  command: string;
  group?: string;
  when?: string;
}

const OPEN = "opensysml.openDiagram";
const EXPORT = "opensysml.exportDiagram";
const IMPORT = "opensysml.importDiagram";
const POP_OUT = "opensysml.diagram.popOut";

const { commands, keybindings, menus } = manifest.contributes as {
  commands: { command: string; title: string; category?: string; icon?: string; enablement?: string }[];
  keybindings: Keybinding[];
  menus: Record<string, MenuItem[]>;
};
const declared = new Set(commands.map((entry) => entry.command));

// Every when clause names both model languages, or the diagram panel, so the
// contribution never fires in another language's editor.
function scopedToModels(when: string | undefined, contextKey: string): void {
  assert.ok(when, "a when clause is required");
  for (const language of MODEL_LANGUAGES) {
    assert.match(when, new RegExp(`${contextKey} == \\.?${language}\\b`), `${when} must name ${language}`);
  }
}

test("keybindings and menus name declared commands only", () => {
  for (const binding of keybindings) {
    assert.ok(declared.has(binding.command), `${binding.key} binds undeclared ${binding.command}`);
  }
  for (const [menu, items] of Object.entries(menus)) {
    for (const item of items) {
      assert.ok(declared.has(item.command), `${menu} lists undeclared ${item.command}`);
    }
  }
});

test("the diagram commands are palette entries under the SysML category, not gated by a context key", () => {
  for (const id of [OPEN, EXPORT, IMPORT, POP_OUT]) {
    const command = commands.find((entry) => entry.command === id);
    assert.ok(command, `${id} is declared`);
    assert.equal(command.category, "SysML");
    assert.equal(command.enablement, undefined, `${id} answers for itself instead of greying out`);
  }
  assert.ok(commands.find((entry) => entry.command === OPEN)?.icon, "the title-bar button needs an icon");
});

test("Open Diagram has the diagram-tool and the preview shortcut, each scoped to model files or the panel", () => {
  const open = keybindings.filter((binding) => binding.command === OPEN);
  assert.deepEqual(
    open.map((binding) => [binding.key, binding.mac]),
    [
      ["alt+d", undefined],
      ["ctrl+shift+v", "cmd+shift+v"],
    ],
  );
  for (const binding of open) {
    scopedToModels(binding.when, "editorLangId");
    assert.ok(binding.when?.includes(`activeWebviewPanelId == ${PANEL_TYPE}`), `${binding.key} works from the panel`);
    assert.doesNotMatch(binding.when ?? "", /^\s*!/, `${binding.key} must not fire in any editor by default`);
  }
});

test("both shortcuts keep to the editor text, leaving the Find widget and the terminal their keys", () => {
  for (const key of ["alt+d", "ctrl+shift+v"]) {
    const binding = keybindings.find((entry) => entry.key === key);
    assert.ok(binding);
    assert.match(binding.when ?? "", /^editorTextFocus && \(/, `${key} needs the cursor in the text`);
  }
});

test("Open Diagram is in the editor title bar, the editor context menu and the Explorer menu", () => {
  const title = menus["editor/title"].find((item) => item.command === OPEN);
  assert.ok(title);
  assert.equal(title.group, "navigation", "an icon button, not an overflow entry");
  scopedToModels(title.when, "resourceLangId");

  const context = menus["editor/context"].find((item) => item.command === OPEN);
  assert.ok(context);
  scopedToModels(context.when, "editorLangId");

  const explorer = menus["explorer/context"].find((item) => item.command === OPEN);
  assert.ok(explorer);
  scopedToModels(explorer.when, "resourceExtname");
});

test("Export Diagram sits next to Open Diagram in the editor menus, and nowhere in the Explorer", () => {
  for (const menu of ["editor/title", "editor/context"]) {
    const item = menus[menu].find((entry) => entry.command === EXPORT);
    assert.ok(item, `${menu} offers export`);
    assert.ok(item.when, `${menu} export is scoped`);
  }
  assert.equal(menus["explorer/context"].some((item) => item.command === EXPORT), false);
});

test("Move Diagram to New Window is in the panel's title-bar menu and the source editor's, under its own title", () => {
  const command = commands.find((entry) => entry.command === POP_OUT);
  assert.equal(command?.title, "Move Diagram to New Window");
  const item = menus["editor/title"].find((entry) => entry.command === POP_OUT);
  assert.ok(item, "the title bar offers the move");
  assert.ok(item.when?.includes(`activeWebviewPanelId == ${PANEL_TYPE}`), "the panel's own title bar offers it");
  scopedToModels(item.when, "resourceLangId");
  assert.equal(item.group, menus["editor/title"].find((entry) => entry.command === EXPORT)?.group);
  for (const menu of ["editor/context", "explorer/context"]) {
    assert.equal(menus[menu].some((entry) => entry.command === POP_OUT), false, `${menu} leaves the move to the title bar`);
  }
});

test("the routing, openIn and importInto settings offer each choice the panel knows, described, with today's behaviour the default", () => {
  const { properties } = manifest.contributes.configuration as {
    properties: Record<string, { type: string; default: unknown; enum?: string[]; enumDescriptions?: string[]; markdownDescription?: string }>;
  };
  for (const [key, choices, fallback] of [
    [ROUTING_SETTING, ROUTINGS, DEFAULT_ROUTING],
    [OPEN_IN_SETTING, OPEN_INS, DEFAULT_OPEN_IN],
    [IMPORT_INTO_SETTING, IMPORT_INTOS, DEFAULT_IMPORT_INTO],
  ] as const) {
    const setting = properties[key];
    assert.ok(setting, `${key} is declared`);
    assert.equal(setting.type, "string");
    assert.equal(setting.default, fallback);
    assert.deepEqual(setting.enum, [...choices]);
    assert.equal(setting.enumDescriptions?.length, choices.length);
    assert.ok(setting.markdownDescription, `${key} is described`);
  }
  // The style, routing and openIn settings sit together, the routing one saying it is the panel's alone.
  const keys = Object.keys(properties);
  assert.ok(keys.indexOf(OPEN_IN_SETTING) < keys.indexOf(ROUTING_SETTING));
  assert.match(properties[ROUTING_SETTING].markdownDescription ?? "", /render-lines/);
});

test("no menu item or keybinding is left without a when clause", () => {
  for (const binding of keybindings) {
    assert.ok(binding.when, `${binding.key} is unscoped`);
  }
  for (const [menu, items] of Object.entries(menus)) {
    for (const item of items) {
      assert.ok(item.when, `${menu} ${item.command} is unscoped`);
    }
  }
});

test("the diagram opens on its own by default, and the setting that turns it off is described", () => {
  const { properties } = manifest.contributes.configuration as {
    properties: Record<string, { type: string; default: unknown; description?: string; markdownDescription?: string }>;
  };
  const setting = properties[AUTO_OPEN_SETTING];
  assert.ok(setting, `${AUTO_OPEN_SETTING} is declared`);
  assert.equal(setting.type, "boolean");
  assert.equal(setting.default, true);
  assert.ok(setting.description || setting.markdownDescription, "the setting is described");
});

test("Restricted Mode is supported, with only the executable-naming settings restricted", () => {
  const { capabilities, contributes } = manifest as {
    capabilities: {
      untrustedWorkspaces: {
        supported: string;
        restrictedConfigurations: string[];
      };
    };
    contributes: { configuration: { properties: Record<string, unknown> } };
  };
  assert.equal(capabilities.untrustedWorkspaces.supported, "limited");
  const { properties } = contributes.configuration;
  const executableSettings = Object.keys(properties).filter((name) => name === "opensysml.server.path" || name === "opensysml.server.args");
  for (const name of capabilities.untrustedWorkspaces.restrictedConfigurations) {
    assert.ok(properties[name], `${name} is not a declared setting`);
  }
  assert.deepEqual([...capabilities.untrustedWorkspaces.restrictedConfigurations].sort((a, b) => a.localeCompare(b)), [...executableSettings].sort((a, b) => a.localeCompare(b)));
});

test("the style setting offers every look the panel does, each described, and follows the theme by default", () => {
  const { properties } = manifest.contributes.configuration as {
    properties: Record<string, { type: string; default: unknown; enum?: string[]; enumDescriptions?: string[]; markdownDescription?: string }>;
  };
  const setting = properties[STYLE_SETTING];
  assert.ok(setting, `${STYLE_SETTING} is declared`);
  assert.equal(setting.type, "string");
  assert.equal(setting.default, DEFAULT_STYLE);
  assert.deepEqual(setting.enum, [...STYLES]);
  assert.equal(setting.enumDescriptions?.length, STYLES.length);
  assert.ok(setting.markdownDescription, "the setting is described");
});

test("Import from draw.io sits beside Export Diagram in the editor title and context menus", () => {
  for (const menu of ["editor/title", "editor/context"]) {
    const items = menus[menu].filter((item) => item.command === IMPORT);
    assert.equal(items.length, 1, `${menu} lists the import once`);
    const exported = menus[menu].find((item) => item.command === EXPORT);
    assert.ok(exported, `${menu} lists the export`);
    assert.equal(items[0].when, exported.when, `${menu}: the import is scoped as the export is`);
    scopedToModels(items[0].when, menu === "editor/title" ? "resourceLangId" : "editorLangId");
  }
  assert.equal(commands.find((entry) => entry.command === IMPORT)?.title, "Import from draw.io…");
});

// vsce resolves a relative README link against the repository root unless told the manifest's directory.
test("the packed README's relative links resolve from the extension's own directory", () => {
  const { repository, scripts } = manifest as { repository: { url: string; directory: string }; scripts: Record<string, string> };
  const base = repository.url.replace(/\.git$/, "");
  assert.ok(scripts.package.includes(` --baseContentUrl ${base}/blob/HEAD/${repository.directory} `));
  assert.ok(scripts.package.includes(` --baseImagesUrl ${base}/raw/HEAD/${repository.directory} `));
});
