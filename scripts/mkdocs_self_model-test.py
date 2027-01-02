#!/usr/bin/env python3
"""Tests for scripts/mkdocs_self_model.py. Run: python3 scripts/mkdocs_self_model-test.py"""

import importlib.util
import io
import json
import logging
import pathlib
import re
import shutil
import subprocess
import sys
import tempfile
import types
import unittest
from unittest import mock

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("mkdocs_self_model", HERE / "mkdocs_self_model.py")
hook = importlib.util.module_from_spec(spec)
spec.loader.exec_module(hook)

DOCUMENT = "# OpenSysML Architecture\n\nIntro.\n\n## The analysis pipeline\n\n| stage |\n"


def page(src_uri: str):
    return types.SimpleNamespace(file=types.SimpleNamespace(src_uri=src_uri))


def tree(root: pathlib.Path, script: str) -> tuple:
    """A tree holding one model file and a command that stands in for sysml."""
    (root / "model").mkdir()
    (root / "model" / "a.sysml").write_text("package A;\n", encoding="utf-8")
    (root / "render.py").write_text(script, encoding="utf-8")
    return (sys.executable, "render.py")


WRITES = "import pathlib, sys\npathlib.Path(sys.argv[-1], 'Doc.md').write_text(%r)\n"



class SpliceTest(unittest.TestCase):
    def test_document_replaces_the_marker_without_its_title(self):
        out = hook.splice(f"# Page\n\nLead.\n\n{hook.MARKER}\n", hook.PAGE, DOCUMENT)
        self.assertEqual(out, "# Page\n\nLead.\n\nIntro.\n\n## The analysis pipeline\n\n| stage |\n")

    def test_a_page_without_the_marker_is_refused(self):
        with self.assertRaisesRegex(ValueError, "exactly one"):
            hook.splice("# Page\n", hook.PAGE, DOCUMENT)

    def test_a_page_with_two_markers_is_refused(self):
        with self.assertRaisesRegex(ValueError, "exactly one"):
            hook.splice(f"{hook.MARKER}\n{hook.MARKER}\n", hook.PAGE, DOCUMENT)


class RenderTest(unittest.TestCase):
    def render(self, script: str, **kwargs):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            command = tree(root, script)
            return hook.render_document(command=command, root=root, model_dir="model", document="Doc.md", **kwargs)

    def test_the_rendered_document_is_returned(self):
        self.assertEqual(self.render(WRITES % DOCUMENT), DOCUMENT)

    def test_the_command_is_given_the_model_files(self):
        script = "import pathlib, sys\npathlib.Path(sys.argv[-1], 'Doc.md').write_text('# ' + ' '.join(sys.argv[1:-1]))\n"
        self.assertEqual(self.render(script), "# model/a.sysml -render-documents")

    def test_a_failing_render_is_an_error_naming_what_failed(self):
        with self.assertRaisesRegex(ValueError, "unresolved name"):
            self.render("import sys\nprint('unresolved name', file=sys.stderr)\nsys.exit(1)\n")

    def test_a_render_that_writes_no_document_is_an_error(self):
        with self.assertRaisesRegex(ValueError, "was not rendered"):
            self.render("pass\n")

    def test_a_document_without_a_title_is_an_error(self):
        with self.assertRaisesRegex(ValueError, "no title"):
            self.render(WRITES % "Intro.\n")

    def test_no_model_file_is_an_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            with self.assertRaisesRegex(ValueError, "no model file"):
                hook.render_document(command=("true",), root=pathlib.Path(tmp), model_dir="model")

    def test_a_missing_toolchain_is_an_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = pathlib.Path(tmp)
            tree(root, "")
            with self.assertRaisesRegex(ValueError, "not found"):
                hook.render_document(command=("no-such-command-here",), root=root, model_dir="model")


class DiagramLimitsTest(unittest.TestCase):
    DIAGRAM = "# T\n\n```mermaid\nflowchart TD\n  a --> b\n  b --> c\n```\n"

    def test_a_diagram_within_the_limits_is_accepted(self):
        hook.check_diagrams_fit(self.DIAGRAM, "Doc.md", {"maxTextSize": 1000, "maxEdges": 3})

    def test_a_diagram_over_the_text_limit_is_an_error(self):
        with self.assertRaisesRegex(ValueError, "diagram 1 .* is over the limits"):
            hook.check_diagrams_fit(self.DIAGRAM, "Doc.md", {"maxTextSize": 10, "maxEdges": 3})

    def test_a_diagram_over_the_edge_limit_is_an_error(self):
        with self.assertRaisesRegex(ValueError, "2 edges"):
            hook.check_diagrams_fit(self.DIAGRAM, "Doc.md", {"maxTextSize": 1000, "maxEdges": 2})

    def test_the_expected_diagrams_are_accepted(self):
        hook.check_diagram_count(self.DIAGRAM, "Doc.md", 1)
        self.assertEqual(hook.DIAGRAMS, 17)

    def test_a_diagram_more_or_fewer_is_an_error(self):
        for text in (self.DIAGRAM * 2, "# T\n"):
            with self.assertRaisesRegex(ValueError, r"Doc.md: [02] diagrams, 1 expected; look at each new one"):
                hook.check_diagram_count(text, "Doc.md", 1)

    def test_a_build_refuses_a_document_with_another_count(self):
        saved, render = hook._document, hook.render_document
        hook.render_document = lambda: self.DIAGRAM
        try:
            with self.assertLogs(hook.log, logging.WARNING) as logs:
                hook.on_pre_build()
            self.assertIn("1 diagrams, 17 expected", logs.output[0])
            self.assertIsNone(hook._document)
        finally:
            hook._document, hook.render_document = saved, render

    def test_the_site_limits_are_the_ceilings_the_html_documents_draw_under(self):
        go = (hook.ROOT / "internal/ir/view/mermaid.go").read_text(encoding="utf-8")
        ceilings = {
            "maxTextSize": int(re.search(r"MermaidTextCeiling = ([\d_]+)", go).group(1).replace("_", "")),
            "maxEdges": int(re.search(r"MermaidEdgeCeiling = ([\d_]+)", go).group(1).replace("_", "")),
        }
        self.assertEqual(hook.site_limits(), ceilings)

    def test_the_site_draws_a_diagram_at_its_own_size_in_a_scrolling_box(self):
        config = (hook.ROOT / "mkdocs.yml").read_text(encoding="utf-8")
        self.assertIn("  - stylesheets/diagrams.css", config)
        style = (hook.ROOT / "overrides/stylesheets/diagrams.css").read_text(encoding="utf-8")
        self.assertRegex(style, r"\.md-typeset \.diagram \{[^}]*overflow: auto;")
        script = (hook.ROOT / hook.LIMITS_SCRIPT).read_text(encoding="utf-8")
        self.assertIn("useMaxWidth: false", script)
        for kind in ("flowchart", "state", "sequence"):
            self.assertIn(f"{kind}: {{ ...config?.{kind}, ...ownSize }}", script)

    def test_a_limits_script_without_a_limit_is_an_error(self):
        with tempfile.TemporaryDirectory() as tmp:
            script = pathlib.Path(tmp) / hook.LIMITS_SCRIPT
            script.parent.mkdir(parents=True)
            script.write_text("const limits = { maxTextSize: 5 };\n", encoding="utf-8")
            with self.assertRaisesRegex(ValueError, "no maxEdges"):
                hook.site_limits(root=tmp)


MERMAID = {"script": "https://cdn.example/mermaid@1.2.3/mermaid.min.js", "integrity": "sha384-AbC+/123="}
CONFIG = {"extra": {"mermaid": MERMAID}}


# A page, as the limits script sees it: each visit runs the script again with a new element of its own.
VISITS = """
const source = require("fs").readFileSync(process.argv[1], "utf8");
const requested = [], initialized = [], rendered = [], notices = [];
let visits = 0;
const element = (tag) => ({ tag, children: [], setAttribute() {}, append(child) { this.children.push(child); } });
globalThis.window = globalThis;
globalThis.document = { createElement: element, head: { append: (script) => requested.push(script) } };
const library = {
  initialize: (settings) => initialized.push(settings),
  render: (id, text) => (rendered.push([id, text]), Promise.resolve("svg " + id)),
};
const visit = () => {
  const visited = ++visits;
  document.currentScript = {
    dataset: { release: %s, integrity: %s },
    after: (notice) => notices.push({ visit: visited, text: notice.children[0].textContent }),
  };
  new Function(source)();
};
""" % (json.dumps(MERMAID["script"]), json.dumps(MERMAID["integrity"]))


def site_mermaid() -> dict:
    """The release mkdocs.yml pins under extra.mermaid."""
    config = (hook.ROOT / "mkdocs.yml").read_text(encoding="utf-8")
    block = re.search(r"^  mermaid:\n    script: (\S+)\n    integrity: (\S+)\n", config, re.M)
    return {"script": block.group(1), "integrity": block.group(2)}


class DrawnTest(unittest.TestCase):
    DIAGRAM = 'Intro.\n\n```mermaid\nflowchart TD\n  a["x <b>"] --> b\n\n  b --> c\n```\n\nAfter.\n'

    def test_a_diagram_becomes_the_element_the_theme_draws(self):
        out = hook.drawn(self.DIAGRAM, hook.PAGE, MERMAID)
        self.assertIn(
            '<pre class="mermaid"><code>flowchart TD\n  a[&quot;x &lt;b&gt;&quot;] --&gt; b\n\n  b --&gt; c\n</code></pre></div>\n\nAfter.', out
        )
        self.assertNotIn("```", out)

    def test_a_diagram_is_in_a_box_a_keyboard_reaches_named_by_its_caption(self):
        captioned = 'Intro.\n\n*The "tier" ladder & more*\n\n```mermaid\nflowchart TD\n```\n\n```mermaid\nflowchart LR\n```\n'
        out = hook.drawn(captioned, hook.PAGE, MERMAID)
        self.assertIn(
            '*The "tier" ladder & more*\n\n<div class="diagram" tabindex="0" role="group"'
            ' aria-label="Diagram: The &quot;tier&quot; ladder &amp; more"><pre class="mermaid">',
            out,
        )
        self.assertIn('<div class="diagram" tabindex="0" role="group" aria-label="Diagram 2"><pre class="mermaid">', out)
        self.assertEqual(out.count('tabindex="0"'), 2)

    def test_the_page_names_the_pinned_release_to_the_script_that_loads_it(self):
        out = hook.drawn(self.DIAGRAM, hook.PAGE, MERMAID)
        loader = (
            '<script src="../../javascripts/mermaid-limits.js"'
            f' data-release="{MERMAID["script"]}" data-integrity="{MERMAID["integrity"]}"></script>'
        )
        self.assertTrue(out.startswith(f"{loader}\n\nIntro."), out)
        self.assertEqual(out.count("<script"), 1)
        self.assertTrue((hook.ROOT / "overrides" / hook.LIMITS_URI).is_file())
        self.assertEqual("overrides/" + hook.LIMITS_URI, hook.LIMITS_SCRIPT)

    def test_a_release_without_an_integrity_hash_is_refused(self):
        for mermaid in (None, {}, {"script": MERMAID["script"]}, {**MERMAID, "integrity": ""}):
            with self.assertRaisesRegex(ValueError, "extra.mermaid states no .*integrity"):
                hook.drawn(self.DIAGRAM, hook.PAGE, mermaid)
        with self.assertRaisesRegex(ValueError, "extra.mermaid states no script"):
            hook.drawn(self.DIAGRAM, hook.PAGE, {"integrity": MERMAID["integrity"]})

    def test_an_integrity_value_that_is_not_a_hash_is_refused(self):
        for integrity in ("aBQX", "md5-AbC=", 'sha384-AbC" onload="x'):
            with self.assertRaisesRegex(ValueError, "is not a subresource integrity hash"):
                hook.drawn(self.DIAGRAM, hook.PAGE, {**MERMAID, "integrity": integrity})

    def test_the_site_pins_the_release_the_html_documents_load(self):
        go = (hook.ROOT / "internal/doc/docrender/html.go").read_text(encoding="utf-8")
        pinned = site_mermaid()
        self.assertEqual(pinned["script"], re.search(r'MermaidScriptURL = "([^"]+)"', go).group(1))
        self.assertRegex(pinned["script"], r"/mermaid@\d+\.\d+\.\d+/")
        self.assertRegex(pinned["integrity"], r"^sha384-[A-Za-z0-9+/]{64}$")
        hook.drawn(self.DIAGRAM, hook.PAGE, pinned)

    def visits(self, steps: str) -> dict:
        """Run the limits script as a browser would over several visits to the page and return what the steps recorded."""
        node = shutil.which("node")
        if node is None:
            reason = f"node is not on PATH, so {hook.LIMITS_SCRIPT} is not run here; the docs job of pr.yml runs it"
            print(f"{self.id()}: skipped: {reason}", file=sys.stderr)
            self.skipTest(reason)
        result = subprocess.run(
            [node, "-e", VISITS + steps, str(hook.ROOT / hook.LIMITS_SCRIPT)], capture_output=True, text=True, timeout=60
        )
        self.assertEqual(result.returncode, 0, result.stderr)
        return json.loads(result.stdout)

    def test_the_visits_are_skipped_only_where_node_is_absent(self):
        ran = []

        def run(command, **_):
            ran.append(command[0])
            return subprocess.CompletedProcess(command, 0, stdout="{}", stderr="")

        with mock.patch.object(subprocess, "run", run):
            with mock.patch.object(shutil, "which", lambda name: None), mock.patch.object(sys, "stderr", io.StringIO()) as said:
                with self.assertRaises(unittest.SkipTest):
                    self.visits("")
            self.assertIn("node is not on PATH", said.getvalue())
            self.assertEqual(ran, [])
            with mock.patch.object(shutil, "which", lambda name: f"/opt/{name}"), mock.patch.object(sys, "stderr", io.StringIO()):
                try:
                    seen = self.visits("")
                except unittest.SkipTest as skipped:
                    self.fail(f"the visits were skipped although node is present: {skipped}")
            self.assertEqual(seen, {})
            self.assertEqual(ran, ["/opt/node"])

    def test_a_return_visit_draws_under_the_same_settings_and_requests_the_release_once(self):
        seen = self.visits(
            """
            visit();
            window.mermaid.initialize({ startOnLoad: false, sequence: { actorFontSize: "16px" } });
            const early = window.mermaid.render("a", "flowchart TD");
            window.mermaid = library;
            visit();
            visit();
            Promise.all([early, window.mermaid.render("b", "stateDiagram-v2")]).then((drawn) =>
              console.log(JSON.stringify({ requested, initialized, rendered, drawn, notices })));
            """
        )
        release = {"src": MERMAID["script"], "integrity": MERMAID["integrity"], "crossOrigin": "anonymous"}
        self.assertEqual([{key: script[key] for key in release} for script in seen["requested"]], [release])
        own = {"useMaxWidth": False}
        self.assertEqual(
            seen["initialized"],
            [
                {
                    "startOnLoad": False,
                    "maxTextSize": 1000000,
                    "maxEdges": 10000,
                    "flowchart": own,
                    "state": own,
                    "sequence": {"actorFontSize": "16px", **own},
                }
            ],
        )
        self.assertEqual(seen["rendered"], [["a", "flowchart TD"], ["b", "stateDiagram-v2"]])
        self.assertEqual(seen["drawn"], ["svg a", "svg b"])
        self.assertEqual(seen["notices"], [])

    def test_a_refused_release_is_reported_on_every_visit_and_never_replaced(self):
        seen = self.visits(
            """
            visit();
            window.mermaid.initialize({});
            requested[0].onerror();
            visit();
            window.mermaid.render("a", "flowchart TD").catch((refused) =>
              console.log(JSON.stringify({ requested, notices, refused: refused.message, defined: typeof window.mermaid })));
            """
        )
        refusal = f"The diagrams on this page are not drawn: {MERMAID['script']} did not pass its integrity check."
        self.assertEqual(len(seen["requested"]), 1)
        self.assertEqual(seen["notices"], [{"visit": 1, "text": refusal}, {"visit": 2, "text": refusal}])
        self.assertEqual(seen["refused"], refusal)
        self.assertEqual(seen["defined"], "object")

    def test_no_other_page_draws_its_mermaid_blocks(self):
        config = (hook.ROOT / "mkdocs.yml").read_text(encoding="utf-8")
        self.assertIn("\n  - pymdownx.superfences\n", config)
        self.assertNotIn("custom_fences", config)
        self.assertNotIn("extra_javascript", config)


class SiteTest(unittest.TestCase):
    def test_a_diagram_on_another_page_warns_so_a_strict_build_fails(self):
        for drawn in ('<pre class="mermaid"><code>flowchart TD</code></pre>', '<div id="x" class="a mermaid">'):
            with self.assertLogs(hook.log, logging.WARNING) as logs:
                self.assertEqual(hook.on_post_page(drawn, page("manual/examples/observatory.md")), drawn)
            self.assertIn("manual/examples/observatory.md: the page holds a diagram the theme would draw", logs.output[0])

    def test_mermaid_shown_as_source_or_named_in_prose_is_left_alone(self):
        for shown in (
            '<div class="language-mermaid highlight"><pre><code>flowchart TD</code></pre></div>',
            "<code>&lt;pre class=&quot;mermaid&quot;&gt;</code>",
        ):
            with self.assertNoLogs(hook.log, logging.WARNING):
                hook.on_post_page(shown, page("manual/outputs.md"))

    def test_the_architecture_page_draws_its_diagrams(self):
        with self.assertNoLogs(hook.log, logging.WARNING):
            hook.on_post_page('<pre class="mermaid"><code>flowchart TD</code></pre>', page(hook.PAGE))

    def test_a_model_change_republishes_the_site(self):
        pages = (hook.ROOT / ".github/workflows/pages.yml").read_text(encoding="utf-8")
        self.assertIn(f"\n      - {hook.MODEL_DIR}/**\n", pages)

    def test_a_preview_watches_the_model(self):
        config = (hook.ROOT / "mkdocs.yml").read_text(encoding="utf-8")
        self.assertIn(f"\nwatch:\n  - {hook.MODEL_DIR}\n", config)


class HookTest(unittest.TestCase):
    def setUp(self):
        self.saved = hook._document

    def tearDown(self):
        hook._document = self.saved

    def test_other_pages_are_left_alone(self):
        hook._document = DOCUMENT
        self.assertEqual(hook.on_page_markdown(f"x {hook.MARKER}", page("internals/architecture.md")), f"x {hook.MARKER}")

    def test_the_page_takes_the_document(self):
        hook._document = DOCUMENT
        out = hook.on_page_markdown(f"# Page\n\n{hook.MARKER}\n", page(hook.PAGE), config=CONFIG)
        self.assertIn("## The analysis pipeline", out)
        self.assertNotIn(hook.MARKER, out)
        self.assertNotIn("# OpenSysML Architecture", out)
        self.assertIn(f'data-release="{MERMAID["script"]}"', out)

    def test_a_site_that_pins_no_release_warns_so_a_strict_build_fails(self):
        hook._document = DOCUMENT
        with self.assertLogs(hook.log, logging.WARNING) as logs:
            out = hook.on_page_markdown(f"{hook.MARKER}\n", page(hook.PAGE), config={"extra": {}})
        self.assertIn("extra.mermaid states no script or integrity", logs.output[0])
        self.assertIn(hook.MARKER, out)

    def test_an_unrendered_document_warns_so_a_strict_build_fails(self):
        hook._document = None
        with self.assertLogs(hook.log, logging.WARNING):
            hook.on_page_markdown(f"{hook.MARKER}\n", page(hook.PAGE))

    def test_the_committed_page_holds_the_marker_once(self):
        text = (hook.ROOT / "docs" / hook.PAGE).read_text(encoding="utf-8")
        self.assertEqual(text.count(hook.MARKER), 1)

    def test_the_model_declares_the_document_the_hook_reads(self):
        model = (hook.ROOT / hook.MODEL_DIR / "document.sysml").read_text(encoding="utf-8")
        package, _, name = hook.DOCUMENT.removesuffix(".md").partition("-")
        self.assertIn(f"package {package}", model)
        self.assertIn(name, model)


if __name__ == "__main__":
    unittest.main()
