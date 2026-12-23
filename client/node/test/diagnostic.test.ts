import assert from "node:assert/strict";
import { test } from "node:test";
import { fromJson } from "@bufbuild/protobuf";
import { decodeDiagnostic } from "../src/core/index.js";
import { DiagnosticSchema } from "../src/generated/sysml_pb.js";

test("diagnostics expose quick fixes in order and default to an empty list", () => {
  const diagnostic = fromJson(DiagnosticSchema, {
    fixes: [{
      title: "Declare a type",
      preferred: true,
      edits: [
        { span: { file: "a.sysml", startLine: 2, startCol: 5, endLine: 2, endCol: 5 }, newText: " : Vehicle" },
        { newText: ";" },
      ],
    }, { title: "Alternative" }],
  });
  assert.deepEqual(decodeDiagnostic(diagnostic).fixes, [{
    title: "Declare a type",
    preferred: true,
    edits: [
      { span: { file: "a.sysml", startLine: 2, startColumn: 5, endLine: 2, endColumn: 5 }, newText: " : Vehicle" },
      { newText: ";" },
    ],
  }, { title: "Alternative", preferred: false, edits: [] }]);
  assert.deepEqual(decodeDiagnostic(fromJson(DiagnosticSchema, {})).fixes, []);
});
