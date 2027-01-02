"""Render the architecture document from the self-model when the site is built, not in git.

`examples/self-model/document.sysml` declares the architecture document: its sections and
prose, the diagrams it embeds from the model's views and the tables it generates from the
model. The page docs/internals/architecture-model.md holds only the marker MARKER; this hook
renders the document with COMMAND (`go run ./cmd/sysml examples/self-model/*.sysml
-render-documents <directory>`) and puts it in the marker's place, so the published
architecture is what the model states on the commit the site is built from. A model that
no longer renders fails the strict build rather than publishing the page without it.

The diagrams are Mermaid blocks, and this page alone draws them: the hook states each as the
element the theme draws and loads the one Mermaid release `extra.mermaid` in mkdocs.yml pins,
checked against its integrity hash, so no other page's code blocks change and the theme never
fetches a release of its own choosing.
"""

import html
import logging
import pathlib
import posixpath
import re
import subprocess
import tempfile

log = logging.getLogger("mkdocs.hooks.self_model")

ROOT = pathlib.Path(__file__).resolve().parent.parent
MODEL_DIR = "examples/self-model"
PAGE = "internals/architecture-model.md"
MARKER = "<!-- self-model:document -->"
DOCUMENT = "OpenSysMLDocument-ArchitectureDocument.md"
COMMAND = ("go", "run", "./cmd/sysml")
# Mermaid's default limits refuse the larger diagrams; this script raises them for the page.
LIMITS_SCRIPT = "overrides/javascripts/mermaid-limits.js"
# Where the theme publishes LIMITS_SCRIPT, and the function in it a refused Mermaid script calls.
LIMITS_URI = "javascripts/mermaid-limits.js"
REFUSED = "mermaidRefused(this)"
# The diagrams the document holds. One more or fewer fails the build until this says so: a new
# diagram is looked at on the built page first, since one too large to read opens on a blank box.
DIAGRAMS = 22
# A diagram, with the caption the document states on the line before it.
FENCE = re.compile(r"(?:^\*(?P<caption>[^*\n]+)\*\n\n)?^```mermaid\n(?P<source>.*?)^```$", re.M | re.S)
# An element the theme would draw as a diagram.
DRAWN = re.compile(r'<(?:pre|div)\b[^>]*\bclass="(?:[^"]*\s)?mermaid(?:\s[^"]*)?"')

_document: str | None = None


def render_document(command=COMMAND, root=ROOT, model_dir=MODEL_DIR, document=DOCUMENT) -> str:
    """Render the model's architecture document and return its Markdown."""
    models = sorted(str(path.relative_to(root)) for path in (pathlib.Path(root) / model_dir).glob("*.sysml"))
    if not models:
        raise ValueError(f"{model_dir}: no model file")
    with tempfile.TemporaryDirectory() as out:
        full = (*command, *models, "-render-documents", out)
        try:
            subprocess.run(full, cwd=root, capture_output=True, text=True, check=True)
        except FileNotFoundError as e:
            raise ValueError(f"{command[0]}: not found; the architecture document needs the Go toolchain") from e
        except subprocess.CalledProcessError as e:
            detail = (e.stderr.strip() or e.stdout.strip() or f"exit status {e.returncode}").splitlines()
            raise ValueError(f"{' '.join(command)} -render-documents: {' | '.join(detail[-5:])}") from e
        rendered = pathlib.Path(out) / document
        if not rendered.is_file():
            raise ValueError(f"{' '.join(command)} -render-documents: {document} was not rendered")
        text = rendered.read_text(encoding="utf-8")
    if not text.lstrip().startswith("# "):
        raise ValueError(f"{document}: the rendered document has no title")
    check_diagrams_fit(text, document)
    return text


def check_diagrams_fit(text: str, document: str, limits: dict | None = None) -> None:
    """Refuse a document holding a diagram the site would not draw under LIMITS_SCRIPT."""
    limits = site_limits() if limits is None else limits
    for number, diagram in enumerate((match["source"] for match in FENCE.finditer(text)), 1):
        edges = sum(1 for line in diagram.splitlines() if re.search(r" (-->|---|-\.->|-\.-|===|~~~)[ |]|->>|-\)", line))
        if len(diagram) >= limits["maxTextSize"] or edges >= limits["maxEdges"]:
            raise ValueError(
                f"{document}: diagram {number} ({len(diagram)} characters, {edges} edges) is over the limits"
                f" {LIMITS_SCRIPT} draws under ({limits['maxTextSize']}, {limits['maxEdges']})"
            )


def check_diagram_count(text: str, document: str, expected: int = DIAGRAMS) -> None:
    """Refuse a document whose diagrams are not the ones this hook was last told of."""
    found = sum(1 for _ in FENCE.finditer(text))
    if found != expected:
        raise ValueError(
            f"{document}: {found} diagrams, {expected} expected; look at each new one on the built page"
            f" ({PAGE}), then state the new count as DIAGRAMS in scripts/mkdocs_self_model.py"
        )


def site_limits(root=ROOT) -> dict:
    """The maxTextSize and maxEdges LIMITS_SCRIPT gives Mermaid."""
    script = (pathlib.Path(root) / LIMITS_SCRIPT).read_text(encoding="utf-8")
    found = {name: re.search(rf"\b{name}: (\d+)", script) for name in ("maxTextSize", "maxEdges")}
    missing = [name for name, match in found.items() if match is None]
    if missing:
        raise ValueError(f"{LIMITS_SCRIPT}: no {' or '.join(missing)}")
    return {name: int(match.group(1)) for name, match in found.items()}


def splice(markdown: str, page: str, document: str) -> str:
    """Return the page with the marker replaced by the rendered document, its title dropped for the page's own."""
    if markdown.count(MARKER) != 1:
        raise ValueError(f"{page}: exactly one {MARKER} required")
    _title, _, body = document.lstrip().partition("\n")
    return markdown.replace(MARKER, body.strip("\n"))


def drawn(document: str, page_uri: str, mermaid: dict | None) -> str:
    """Return the document with the pinned Mermaid script ahead of it and each diagram as the element the theme draws."""
    pinned = {key: (mermaid or {}).get(key) for key in ("script", "integrity")}
    missing = [key for key, value in pinned.items() if not value]
    if missing:
        raise ValueError(f"mkdocs.yml: extra.mermaid states no {' or '.join(missing)}")
    if not re.fullmatch(r"sha(256|384|512)-[A-Za-z0-9+/]+=*", pinned["integrity"]):
        raise ValueError(f"mkdocs.yml: extra.mermaid.integrity {pinned['integrity']!r} is not a subresource integrity hash")
    limits = posixpath.relpath(LIMITS_URI, posixpath.dirname(page_uri.removesuffix(".md") + "/index.html"))
    scripts = (
        f'<script src="{html.escape(limits)}"></script>\n'
        f'<script src="{html.escape(pinned["script"])}" integrity="{html.escape(pinned["integrity"])}"'
        f' crossorigin="anonymous" onerror="{REFUSED}"></script>'
    )
    count = 0

    def box(match: re.Match) -> str:
        """The diagram in a box a keyboard can reach and scroll, named by its caption."""
        nonlocal count
        count += 1
        caption = match["caption"]
        label = html.escape(f"Diagram: {caption}" if caption else f"Diagram {count}")
        return (
            (f"*{caption}*\n\n" if caption else "")
            + f'<div class="diagram" tabindex="0" role="group" aria-label="{label}">'
            + f'<pre class="mermaid"><code>{html.escape(match["source"])}</code></pre></div>'
        )

    return f"{scripts}\n\n{FENCE.sub(box, document)}"


def on_pre_build(**_kwargs) -> None:
    global _document
    try:
        _document = render_document()
        check_diagram_count(_document, DOCUMENT)
    except ValueError as e:
        _document = None
        log.warning("%s", e)


def on_page_markdown(markdown: str, page, config=None, **_kwargs) -> str:
    if page.file.src_uri != PAGE:
        return markdown
    if _document is None:
        log.warning("%s: the architecture document was not rendered", PAGE)
        return markdown
    try:
        title, _, body = _document.lstrip().partition("\n")
        mermaid = (config or {}).get("extra", {}).get("mermaid")
        return splice(markdown, page.file.src_uri, f"{title}\n{drawn(body, page.file.src_uri, mermaid)}")
    except ValueError as e:
        log.warning("%s", e)
        return markdown


def on_post_page(output: str, page, **_kwargs) -> str:
    """Hold every other page to what it was: only the architecture page draws diagrams."""
    if page.file.src_uri != PAGE and DRAWN.search(output):
        log.warning("%s: the page holds a diagram the theme would draw; only %s loads Mermaid", page.file.src_uri, PAGE)
    return output
