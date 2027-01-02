"""Render the architecture document from the self-model when the site is built, not in git.

`examples/self-model/document.sysml` declares the architecture document: its sections and
prose, the diagrams it embeds from the model's views and the tables it generates from the
model. The page docs/internals/architecture-model.md holds only the marker MARKER; this hook
renders the document with COMMAND (`go run ./cmd/sysml examples/self-model/*.sysml
-render-documents <directory>`) and puts it in the marker's place, so the published
architecture is what the model states on the commit the site is built from. A model that
no longer renders fails the strict build rather than publishing the page without it.
"""

import logging
import pathlib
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
# Mermaid's default limits refuse the larger diagrams; this script raises them for the site.
LIMITS_SCRIPT = "overrides/javascripts/mermaid-limits.js"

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
    for number, diagram in enumerate(re.findall(r"^```mermaid\n(.*?)^```", text, re.M | re.S), 1):
        edges = sum(1 for line in diagram.splitlines() if re.search(r" (-->|---|-\.->|-\.-|===|~~~)[ |]|->>|-\)", line))
        if len(diagram) >= limits["maxTextSize"] or edges >= limits["maxEdges"]:
            raise ValueError(
                f"{document}: diagram {number} ({len(diagram)} characters, {edges} edges) is over the limits"
                f" {LIMITS_SCRIPT} draws under ({limits['maxTextSize']}, {limits['maxEdges']})"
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


def on_pre_build(**_kwargs) -> None:
    global _document
    try:
        _document = render_document()
    except ValueError as e:
        _document = None
        log.warning("%s", e)


def on_page_markdown(markdown: str, page, **_kwargs) -> str:
    if page.file.src_uri != PAGE:
        return markdown
    if _document is None:
        log.warning("%s: the architecture document was not rendered", PAGE)
        return markdown
    try:
        return splice(markdown, page.file.src_uri, _document)
    except ValueError as e:
        log.warning("%s", e)
        return markdown
