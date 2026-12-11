import assert from "node:assert/strict";
import { test } from "node:test";

import {
  DEFAULT_IMPORT_INTO,
  IMPORT_INTOS,
  IMPORT_SCOPES,
  authoredSummary,
  authoringParams,
  authoringReport,
  importIntoOf,
  importParams,
  importReport,
  drawnView,
  seedModel,
  seedName,
  seededView,
  spliced,
  unseed,
  validSeedName,
} from "./importdiagram";
import type { DrawingHost } from "./importdiagram";
import type { ImportDiagramResult } from "./protocol";

const move = { kind: "move", target: "Vehicle::Car", cell: "c1" };
const resize = { kind: "resize", target: "Vehicle::Car::engine", cell: "c2" };

function result(fields: Partial<ImportDiagramResult>): ImportDiagramResult {
  return {
    view: "Vehicle::Overview",
    dryRun: false,
    edits: [],
    version: 3,
    ...fields,
  };
}

test("a refused import is an error naming the file and the server's reason, and applies nothing", () => {
  const refused = result({
    edits: [move],
    refused: [
      {
        operation: -1,
        failure: "stale",
        message: "the view was edited since the page was exported",
      },
    ],
  });
  assert.deepEqual(importReport("car.drawio", refused), {
    severity: "error",
    message:
      "car.drawio: not imported: the view was edited since the page was exported",
    applies: false,
  });
});

test("the server refuses an import as a whole: the first refusal is the one reported", () => {
  const refused = result({
    refused: [
      {
        operation: -1,
        failure: "unknown-target",
        message: "Vehicle::Boat is not declared",
      },
      {
        operation: -1,
        failure: "stale",
        message: "never produced alongside another",
      },
    ],
  });
  assert.equal(
    importReport("car.drawio", refused).message,
    "car.drawio: not imported: Vehicle::Boat is not declared",
  );
});

test("a page matching the rendering has nothing to import", () => {
  assert.deepEqual(importReport("car.drawio", result({ edit: {} })), {
    severity: "information",
    message:
      "car.drawio matches the rendering of Vehicle::Overview; nothing to import",
    applies: false,
  });
});

test("edits without a workspace edit to apply are nothing to import", () => {
  const unapplied = importReport("car.drawio", result({ edits: [move] }));
  assert.equal(unapplied.applies, false);
  assert.equal(unapplied.severity, "information");
});

test("what was left alone is listed after nothing to import, in the rendering's order", () => {
  const left = result({
    edit: {},
    unmatched: ["Vehicle::Boat"],
    deleted: ["Vehicle::Car::tank"],
    notices: ["the page is wider than the view"],
    unknown: ["c7", "c8"],
  });
  assert.equal(
    importReport("car.drawio", left).message,
    "car.drawio matches the rendering of Vehicle::Overview; nothing to import (Vehicle::Boat is not in the rendering; Vehicle::Car::tank was deleted in the file; the element stays; the page is wider than the view; 2 cells name no element)",
  );
});

test("an imported edit is counted in the singular and applied first", () => {
  assert.deepEqual(
    importReport("car.drawio", result({ edit: {}, edits: [move] })),
    {
      severity: "information",
      message: "1 layout edit imported from car.drawio into Vehicle::Overview",
      applies: true,
    },
  );
});

test("imported edits that left something alone are a warning listing it", () => {
  assert.deepEqual(
    importReport(
      "car.drawio",
      result({ edit: {}, edits: [move, resize], unknown: ["c7"] }),
    ),
    {
      severity: "warning",
      message:
        "2 layout edits imported from car.drawio into Vehicle::Overview; 1 cells name no element",
      applies: true,
    },
  );
});

test("the import command sends inline when the setting writes beside the elements, and not otherwise", () => {
  const uri = "file:///models/car.sysml";
  assert.deepEqual(importParams(uri, "/models/car.drawio", "elements"), {
    textDocument: { uri },
    path: "/models/car.drawio",
    inline: true,
  });
  assert.deepEqual(importParams(uri, "/models/car.drawio", "view"), {
    textDocument: { uri },
    path: "/models/car.drawio",
  });
});

test("the import setting is the view's body or the elements, and the view's body for anything else", () => {
  assert.deepEqual([...IMPORT_INTOS], ["view", "elements"]);
  assert.equal(DEFAULT_IMPORT_INTO, "view");
  assert.equal(importIntoOf("elements"), "elements");
  for (const value of [undefined, null, "", "inline", "Elements", true]) {
    assert.equal(importIntoOf(value), "view");
  }
});

const add = { kind: "add", target: "add part engine to Rover", cell: "a" };
const connect = {
  kind: "connect",
  target: "add connection from engine.outlet to pump.inlet in Rover",
  cell: "e",
};
const remove = { kind: "delete", target: "delete Rover::spare", cell: "" };

test("the authoring import plans without writing, lets the file author the model, and names the view only when given one", () => {
  const uri = "file:///models/rover.sysml";
  assert.deepEqual(authoringParams(uri, "/models/sketch.drawio", "view"), {
    textDocument: { uri },
    path: "/models/sketch.drawio",
    structure: true,
    dryRun: true,
  });
  assert.deepEqual(
    authoringParams(
      uri,
      "/models/sketch.drawio",
      "elements",
      "Rover::structure",
    ),
    {
      textDocument: { uri },
      path: "/models/sketch.drawio",
      inline: true,
      structure: true,
      dryRun: true,
      view: "Rover::structure",
    },
  );
});

test("what an authoring import plans is counted by kind, structure before layout", () => {
  assert.equal(
    authoredSummary(
      result({ edits: [move, add, connect, add, resize, remove] }),
    ),
    "2 elements, 1 connection, 1 deletion and 2 layout edits",
  );
  assert.equal(authoredSummary(result({ edits: [add] })), "1 element");
  assert.equal(
    authoredSummary(result({ edits: [connect, move] })),
    "1 connection and 1 layout edit",
  );
  assert.equal(authoredSummary(result({})), "");
});

test("an applied authoring import says what was written, and warns of what was left alone", () => {
  assert.deepEqual(
    authoringReport(
      "sketch.drawio",
      result({ edit: {}, edits: [add, connect, move] }),
      true,
    ),
    {
      severity: "information",
      message:
        "1 element, 1 connection and 1 layout edit imported from sketch.drawio into Vehicle::Overview",
      applies: true,
    },
  );
  const noticed = authoringReport(
    "sketch.drawio",
    result({
      edit: {},
      edits: [add],
      notices: ["cell w (Wheel): not imported"],
    }),
    true,
  );
  assert.deepEqual(noticed, {
    severity: "warning",
    message:
      "1 element imported from sketch.drawio into Vehicle::Overview; cell w (Wheel): not imported",
    applies: true,
  });
});

test("a discarded preview writes nothing and says so", () => {
  assert.deepEqual(
    authoringReport(
      "sketch.drawio",
      result({ edit: {}, edits: [add, add] }),
      false,
    ),
    {
      severity: "information",
      message:
        "sketch.drawio: the preview was discarded; 2 elements not written to Vehicle::Overview",
      applies: false,
    },
  );
});

test("a refused or empty authoring import is reported as any import is, whatever the preview did", () => {
  const refused = result({
    edits: [add],
    refused: [
      {
        operation: 0,
        failure: "name-taken",
        message: "Rover::engine is already declared",
      },
    ],
  });
  const empty = result({ edit: {} });
  for (const applied of [true, false]) {
    assert.deepEqual(
      authoringReport("sketch.drawio", refused, applied),
      importReport("sketch.drawio", refused),
    );
    assert.deepEqual(
      authoringReport("sketch.drawio", empty, applied),
      importReport("sketch.drawio", empty),
    );
  }
});

test("an empty document is seeded with a package and a view of everything in it", () => {
  assert.equal(
    seedModel("Rover"),
    "package Rover {\n\tview structure {\n\t\texpose Rover::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n}\n",
  );
  assert.equal(seededView("Rover"), "Rover::structure");
});

test("the seeded package is suggested from the file's name only when that is a name", () => {
  assert.equal(seedName("Rover.sysml"), "Rover");
  assert.equal(seedName("rover_v2.kerml"), "rover_v2");
  for (const file of [
    "my rover.sysml",
    "2nd.sysml",
    "rover.draft.sysml",
    ".sysml",
  ]) {
    assert.equal(seedName(file), "", file);
  }
});

test("a file named by a reserved word suggests that word quoted, which is the name it can be", () => {
  assert.equal(seedName("part.sysml"), "'part'");
  assert.equal(
    seedModel(seedName("part.sysml")),
    "package 'part' {\n\tview structure {\n\t\texpose 'part'::**;\n\t\trender Views::asInterconnectionDiagram;\n\t}\n}\n",
  );
  // Each language reserves its own words: part is one in SysML alone, feature in KerML alone.
  assert.equal(seedName("part.kerml"), "part");
  assert.equal(seedName("feature.kerml"), "'feature'");
  assert.equal(seedName("feature.sysml"), "feature");
});

test("a reserved word typed as the package's name is refused with the name to write instead", () => {
  const sysml = validSeedName("Rover.sysml");
  assert.equal(
    sysml("part"),
    `"part" is a reserved word; write 'part' to use it as a name.`,
  );
  assert.equal(
    sysml(" part "),
    `"part" is a reserved word; write 'part' to use it as a name.`,
  );
  for (const name of ["'part'", "Part", "parts", "feature", "'my model'"]) {
    assert.equal(sysml(name), undefined, name);
  }
  assert.equal(
    sysml("my model"),
    "A name is an identifier, or any text in single quotes.",
  );
  const kerml = validSeedName("Rover.kerml");
  assert.equal(kerml("part"), undefined);
  assert.equal(
    kerml("feature"),
    `"feature" is a reserved word; write 'feature' to use it as a name.`,
  );
});

/** A document and its prompts as the import drives them, recording what was done to the document. */
function drawingHost(fields: {
  views?: string[];
  text?: string;
  dirty?: boolean;
  pick?: string;
  name?: string;
  typed?: string;
  listed?: false;
  replaces?: false;
}) {
  const done: string[] = [];
  const state = { text: fields.text ?? "", dirty: fields.dirty ?? false };
  const host: DrawingHost = {
    file: "Rover.sysml",
    views: async () =>
      fields.listed === false
        ? undefined
        : (fields.views ?? []).map((value) => ({ value, label: value })),
    pickView: async (views) => {
      done.push(`pick ${views.map((view) => view.value).join(",")}`);
      return fields.pick;
    },
    namePackage: async (suggested, valid) => {
      done.push(`name ${suggested}`);
      assert.equal(
        valid("part"),
        `"part" is a reserved word; write 'part' to use it as a name.`,
      );
      state.text = fields.typed ?? state.text;
      return fields.name;
    },
    text: () => state.text,
    dirty: () => state.dirty,
    replace: async (text) => {
      if (fields.replaces === false) {
        return false;
      }
      done.push("replace");
      state.text = text;
      state.dirty = true;
      return true;
    },
    saveAsIs: async () => {
      done.push("save as is");
      state.dirty = false;
      return true;
    },
  };
  return { host, done, state };
}

test("a drawn page goes into the document's one drawable view, unasked", async () => {
  const { host, done } = drawingHost({
    views: ["Rover::structure"],
    text: "package Rover {}",
  });
  assert.deepEqual(await drawnView(host), { view: "Rover::structure" });
  assert.deepEqual(done, []);
});

test("a view picked among several is the one drawn into, and leaving the pick cancels the import", async () => {
  const picked = drawingHost({
    views: ["A::one", "A::two"],
    text: "package A {}",
    pick: "A::two",
  });
  assert.deepEqual(await drawnView(picked.host), { view: "A::two" });
  assert.deepEqual(picked.done, ["pick A::one,A::two"]);
  const left = drawingHost({
    views: ["A::one", "A::two"],
    text: "package A {}",
  });
  assert.equal(await drawnView(left.host), "cancelled");
});

test("a document with text and no drawable view, or whose views cannot be listed, has no view to draw into", async () => {
  assert.equal(
    await drawnView(drawingHost({ text: "package A {}" }).host),
    undefined,
  );
  assert.equal(await drawnView(drawingHost({ listed: false }).host), undefined);
});

test("an empty document is seeded with the package the user names, and leaving the prompt cancels the import", async () => {
  const named = drawingHost({ text: "\r\n", name: " 'my model' " });
  const drawn = await drawnView(named.host);
  assert.deepEqual(drawn, {
    view: "'my model'::structure",
    seed: { text: seedModel("'my model'"), replaced: "\r\n", saved: true },
  });
  assert.deepEqual(named.done, ["name Rover", "replace"]);
  assert.equal(named.state.text, seedModel("'my model'"));

  const left = drawingHost({});
  assert.equal(await drawnView(left.host), "cancelled");
  assert.deepEqual(left.done, ["name Rover"]);
  assert.equal(left.state.text, "");
});

test("text typed while the package is named is not the seed's to replace", async () => {
  const typed = drawingHost({ name: "Rover", typed: "part x;" });
  assert.equal(await drawnView(typed.host), undefined);
  assert.equal(typed.state.text, "part x;");
  assert.equal(
    await drawnView(drawingHost({ name: "Rover", replaces: false }).host),
    undefined,
  );
});

test("a seed taken back leaves a saved document saved, and one with unsaved changes as it was", async () => {
  const saved = drawingHost({ name: "Rover" });
  const drawn = await drawnView(saved.host);
  assert.ok(
    drawn !== undefined && drawn !== "cancelled" && drawn.seed !== undefined,
  );
  assert.equal(saved.state.dirty, true);
  await unseed(saved.host, drawn.seed);
  assert.deepEqual(saved.done, [
    "name Rover",
    "replace",
    "replace",
    "save as is",
  ]);
  assert.deepEqual(saved.state, { text: "", dirty: false });

  // A saved file of blanks alone is written back as it was, which a save that trims would not do.
  const blanks = drawingHost({ text: "  \n\t\n", name: "Rover" });
  const blank = await drawnView(blanks.host);
  assert.ok(
    blank !== undefined && blank !== "cancelled" && blank.seed !== undefined,
  );
  await unseed(blanks.host, blank.seed);
  assert.deepEqual(blanks.done.slice(-1), ["save as is"]);
  assert.deepEqual(blanks.state, { text: "  \n\t\n", dirty: false });

  const unsaved = drawingHost({ text: " \n", dirty: true, name: "Rover" });
  const again = await drawnView(unsaved.host);
  assert.ok(
    again !== undefined && again !== "cancelled" && again.seed !== undefined,
  );
  assert.equal(again.seed.saved, false);
  await unseed(unsaved.host, again.seed);
  assert.deepEqual(unsaved.done, ["name Rover", "replace", "replace"]);
  assert.deepEqual(unsaved.state, { text: " \n", dirty: true });
});

test("a seed is not taken back from a document that holds more than the seed, whatever its line ends", async () => {
  const crlf = drawingHost({ name: "Rover" });
  const drawn = await drawnView(crlf.host);
  assert.ok(
    drawn !== undefined && drawn !== "cancelled" && drawn.seed !== undefined,
  );
  crlf.state.text = drawn.seed.text.replace(/\n/g, "\r\n");
  await unseed(crlf.host, drawn.seed);
  assert.equal(crlf.state.text, "");

  const edited = drawingHost({ name: "Rover" });
  const kept = await drawnView(edited.host);
  assert.ok(
    kept !== undefined && kept !== "cancelled" && kept.seed !== undefined,
  );
  edited.state.text += "part x;\n";
  await unseed(edited.host, kept.seed);
  assert.deepEqual(edited.done, ["name Rover", "replace"]);
  assert.equal(edited.state.dirty, true);
});

test("the command offers the layout first, then the model with it", () => {
  assert.deepEqual(
    IMPORT_SCOPES.map((scope) => scope.value),
    ["layout", "model"],
  );
  assert.match(IMPORT_SCOPES[1].detail, /previewed/);
});

test("a preview is the text with every planned range replaced, whatever order they come in", () => {
  const text = "package P {\n}\n";
  assert.equal(spliced(text, []), text);
  const edits = [
    { start: 12, end: 12, text: "\tpart b;\n" },
    { start: 0, end: 9, text: "package Q" },
    { start: 12, end: 12, text: "\tpart c;\n" },
  ];
  assert.equal(spliced(text, edits), "package Q {\n\tpart b;\n\tpart c;\n}\n");
});
