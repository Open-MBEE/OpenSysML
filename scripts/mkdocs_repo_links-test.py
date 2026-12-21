#!/usr/bin/env python3
"""Tests for scripts/mkdocs_repo_links.py. Run: python3 scripts/mkdocs_repo_links-test.py"""

import importlib.util
import pathlib
import tempfile
import types
import unittest

HERE = pathlib.Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("mkdocs_repo_links", HERE / "mkdocs_repo_links.py")
hook = importlib.util.module_from_spec(spec)
spec.loader.exec_module(hook)

REPO = "https://github.com/Acme/Tool"


class Files:
    """The published pages: every other file under docs/ is excluded from the site."""

    def __init__(self, published):
        self.published = set(published)

    def get_file_from_path(self, path):
        if path not in self.published:
            return None
        return types.SimpleNamespace(inclusion=types.SimpleNamespace(is_included=lambda: True))


class RepoLinksTest(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        root = pathlib.Path(self.tmp.name).resolve()
        for path in ("docs/reference/cli.md", "docs/guide/01-install.md", "docs/internals/design/smt.md"):
            (root / path).parent.mkdir(parents=True, exist_ok=True)
            (root / path).write_text("# page\n")
        self.config = {
            "repo_url": REPO,
            "config_file_path": str(root / "mkdocs.yml"),
            "docs_dir": str(root / "docs"),
        }
        self.page = types.SimpleNamespace(file=types.SimpleNamespace(src_uri="reference/cli.md"))
        self.files = Files({"reference/cli.md", "guide/01-install.md"})

    def render(self, markdown):
        return hook.on_page_markdown(markdown, self.page, self.config, self.files)

    def test_excluded_page_goes_to_the_repository(self):
        got = self.render("See [the design](../internals/design/smt.md#scope).\n")
        self.assertEqual(got, f"See [the design]({REPO}/blob/develop/docs/internals/design/smt.md#scope).\n")

    def test_link_text_wrapped_over_two_lines_is_rewritten(self):
        got = self.render("The design is in [SMT model\nchecking](../internals/design/smt.md).\n")
        self.assertEqual(
            got, f"The design is in [SMT model\nchecking]({REPO}/blob/develop/docs/internals/design/smt.md).\n"
        )

    def test_published_page_is_left_as_written(self):
        source = "See [install](../guide/01-install.md) and [the\nguide](../guide/01-install.md#verify).\n"
        self.assertEqual(self.render(source), source)

    def test_fenced_code_is_left_as_written(self):
        source = "```markdown\n[x](../internals/design/smt.md)\n```\n"
        self.assertEqual(self.render(source), source)

    def test_prose_on_both_sides_of_a_fence_is_rewritten(self):
        link = "[d](../internals/design/smt.md)"
        want = f"[d]({REPO}/blob/develop/docs/internals/design/smt.md)"
        got = self.render(f"{link}\n```\n{link}\n```\n{link}\n")
        self.assertEqual(got, f"{want}\n```\n{link}\n```\n{want}\n")


if __name__ == "__main__":
    unittest.main()
