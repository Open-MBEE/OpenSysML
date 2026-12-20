#!/usr/bin/env python3
"""Keep CHANGELOG.md out of every pull request.

A change describes itself in a fragment under changes/unreleased/ instead of
editing the shared "## Unreleased" section, so two branches that both add an
entry never touch the same lines. The fragments are folded into CHANGELOG.md
when a release is prepared.

    changes/unreleased/<slug>.<section>.md

<slug> is free-form (the branch or topic name); <section> is one of the
Keep a Changelog headings this file uses, lower-cased: added, changed,
deprecated, removed, fixed, security, performance. The body is the entry as it
will appear — one or more list items in the changelog's own style.

Run from the repository root:

    python3 scripts/changelog.py check              # every fragment is well-formed (CI)
    python3 scripts/changelog.py render             # fold fragments into "## Unreleased", delete them
    python3 scripts/changelog.py summary            # one line per unreleased entry, for a snapshot's notes
    python3 scripts/changelog.py release 0.5.0      # render, then date the section as a release
    python3 scripts/changelog.py release 0.5.0 --date 2026-09-10
    python3 scripts/changelog.py release-notes 0.5.0  # a GitHub release body: that section, then the support statement
    python3 scripts/changelog.py release-notes        # the support statement and verification link alone (nightly notes)
    python3 scripts/changelog.py pull-requests <rev>  # one line per pull request merged after <rev> (nightly notes)
"""

from __future__ import annotations

import argparse
import datetime as _dt
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parent.parent
CHANGELOG = ROOT / "CHANGELOG.md"
FRAGMENTS = ROOT / "changes" / "unreleased"
SECURITY = ROOT / "SECURITY.md"
MKDOCS = ROOT / "mkdocs.yml"
SUPPORT_BEGIN = "<!-- support-statement:begin -->"
SUPPORT_END = "<!-- support-statement:end -->"
# The section of docs/guide/security.md the release notes send a reader to.
VERIFY_PAGE = "guide/security/#verifying-a-release"
# GitHub refuses a release body over 125,000 characters; the changelog part stays under this so
# the footer and whatever GitHub appends fit.
SECTION_BUDGET = 100_000

# A snapshot's notes spend their other 100,000 characters on the changelog summary.
PULL_REQUEST_BUDGET = 12_000
# The two subjects GitHub writes: a merge commit, whose body opens with the title, and a squash.
MERGE_SUBJECT = re.compile(r"^Merge pull request #(?P<number>\d+) from \S+$")
SQUASH_SUBJECT = re.compile(r"^(?P<title>.+) \(#(?P<number>\d+)\)$")
LOG_FIELD, LOG_RECORD = "\x1f", "\x1e"
# What `git rev-parse --verify` answers with: a SHA-1 or SHA-256 object name.
OBJECT_NAME = re.compile(r"[0-9a-f]{40}(?:[0-9a-f]{24})?")

SECTIONS = ["Added", "Changed", "Deprecated", "Removed", "Fixed", "Security", "Performance"]
SECTION_BY_KEY = {s.lower(): s for s in SECTIONS}

FRAGMENT_NAME = re.compile(r"^(?P<slug>[A-Za-z0-9][A-Za-z0-9._-]*)\.(?P<section>[a-z]+)\.md$")
UNRELEASED = re.compile(r"^## Unreleased[ \t]*\n", re.MULTILINE)
VERSION_HEADING = re.compile(r"^## (?!Unreleased)", re.MULTILINE)
SECTION_HEADING = re.compile(r"^### (?P<name>.*)$", re.MULTILINE)
LIST_ITEM = re.compile(r"^- ", re.MULTILINE)
BOLD_LEAD = re.compile(r"\A\*\*(?P<lead>.+?)\*\*", re.DOTALL)
FIRST_SENTENCE = re.compile(r".+?[.!?](?:\s|$)")
# Semantic Versioning 2.0.0, as published at semver.org.
_NUM = r"(?:0|[1-9][0-9]*)"
_PRE_ID = rf"(?:{_NUM}|[0-9]*[A-Za-z-][0-9A-Za-z-]*)"
VERSION = re.compile(
    rf"^{_NUM}\.{_NUM}\.{_NUM}"
    rf"(?:-{_PRE_ID}(?:\.{_PRE_ID})*)?"
    r"(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$"
)


class FragmentError(Exception):
    pass


def _rel(path: pathlib.Path) -> str:
    try:
        return str(path.relative_to(ROOT))
    except ValueError:
        return str(path)


def fragments() -> list[pathlib.Path]:
    if not FRAGMENTS.is_dir():
        return []
    return sorted(p for p in FRAGMENTS.iterdir() if p.is_file() and p.name != "README.md" and not p.name.startswith("."))


def parse_fragment(path: pathlib.Path) -> tuple[str, str]:
    """Return (section, body) for one fragment, or raise FragmentError."""
    m = FRAGMENT_NAME.match(path.name)
    if not m:
        raise FragmentError(f"{_rel(path)}: name must be <slug>.<section>.md")
    key = m.group("section")
    if key not in SECTION_BY_KEY:
        raise FragmentError(
            f"{_rel(path)}: section {key!r} is not one of {', '.join(SECTION_BY_KEY)}"
        )
    body = path.read_text(encoding="utf-8").strip("\n")
    if not body.strip():
        raise FragmentError(f"{_rel(path)}: fragment is empty")
    for line in body.splitlines():
        if line.startswith("#"):
            raise FragmentError(
                f"{_rel(path)}: fragments hold list items only; the heading comes from the file name"
            )
    if not body.lstrip().startswith("- "):
        raise FragmentError(f"{_rel(path)}: body must start with a list item ('- ')")
    return SECTION_BY_KEY[key], body


def check() -> int:
    """Exit 1 when a fragment is malformed. A fragment a fold would skip is reported but not an
    error: a hotfix branch legitimately carries the fragments its previous release folded."""
    errors: list[str] = []
    text = CHANGELOG.read_text(encoding="utf-8")
    for p in fragments():
        try:
            section, body = parse_fragment(p)
        except FragmentError as e:
            errors.append(str(e))
            continue
        found = _already_folded(text, section, body)
        if found:
            _report_skipped(p, section, found)
    for e in errors:
        print(e, file=sys.stderr)
    return 1 if errors else 0


def _unreleased_bounds(text: str) -> tuple[int, int]:
    """Offsets of the body of "## Unreleased": after its heading line, up to the next version heading."""
    m = UNRELEASED.search(text)
    if not m:
        raise SystemExit("CHANGELOG.md has no '## Unreleased' heading")
    start = m.end()
    nxt = VERSION_HEADING.search(text, start)
    end = nxt.start() if nxt else len(text)
    return start, end


def _split_sections(body: str) -> tuple[str, list[tuple[str, str]]]:
    """Split an Unreleased body into its preamble and (heading, content) pairs."""
    heads = list(SECTION_HEADING.finditer(body))
    preamble = body[: heads[0].start()] if heads else body
    sections: list[tuple[str, str]] = []
    for i, h in enumerate(heads):
        content_end = heads[i + 1].start() if i + 1 < len(heads) else len(body)
        sections.append((h.group("name").strip(), body[h.end() : content_end]))
    return preamble, sections


def _already_folded(text: str, section: str, entry: str) -> str | None:
    """The heading of the version whose `section` already carries `entry` whole, on item boundaries,
    or None. Only "## Unreleased" and the latest release are searched: a render that died before
    deleting its fragments wrote them to the former, and a hotfix cut from `main` before the previous
    release was merged back folds them into the latter; an older release cannot hold a live fragment,
    so an entry that merely repeats one of its lines is new and must not be dropped."""
    at_boundaries = re.compile(rf"(?:\A|\n\n){re.escape(entry)}(?:\Z|\n\n)")
    start, end = _unreleased_bounds(text)
    candidates = [("## Unreleased", text[start:end])]
    if end < len(text):
        heading, _, rest = text[end:].partition("\n")
        nxt = VERSION_HEADING.search(rest)
        candidates.append((heading.rstrip(), rest[: nxt.start()] if nxt else rest))
    for heading, body in candidates:
        for name, content in _split_sections(body)[1]:
            if name == section and at_boundaries.search(content.strip("\n")):
                return heading
    return None


def _report_skipped(path: pathlib.Path, section: str, heading: str) -> None:
    """Name the fragment a fold leaves out, so an entry that merely repeats an old line is noticed."""
    print(f"{_rel(path)}: not folded, '### {section}' of '{heading}' already carries it", file=sys.stderr)


def fold(text: str, entries: dict[str, list[str]]) -> str:
    """Return CHANGELOG text with entries appended under their sections in "## Unreleased"."""
    start, end = _unreleased_bounds(text)
    body = text[start:end]
    preamble, sections = _split_sections(body)

    for section in SECTIONS:
        items = entries.get(section)
        if not items:
            continue
        block = "\n\n".join(items)
        names = [n for n, _ in sections]
        if section in names:
            i = names.index(section)
            content = sections[i][1].strip("\n")
            sections[i] = (section, (content + "\n\n" if content else "") + block)
        else:
            # Insert after the last existing section that precedes it canonically.
            rank = SECTIONS.index(section)
            at = 0
            for i, n in enumerate(names):
                if n in SECTIONS and SECTIONS.index(n) < rank:
                    at = i + 1
            sections.insert(at, (section, block))

    out = preamble.rstrip("\n") + "\n\n" if preamble.strip() else "\n"
    for name, content in sections:
        out += f"### {name}\n\n" + content.strip("\n") + "\n\n"
    return text[:start] + out + text[end:]


def _folded(paths: list[pathlib.Path]) -> str:
    """CHANGELOG text with every fragment folded into "## Unreleased", written nowhere."""
    text = CHANGELOG.read_text(encoding="utf-8")
    entries: dict[str, list[str]] = {}
    for p in paths:
        section, body = parse_fragment(p)
        found = _already_folded(text, section, body)
        if found:
            _report_skipped(p, section, found)
            continue
        entries.setdefault(section, []).append(body)
    return fold(text, entries) if entries else text


def render(dry_run: bool = False) -> None:
    paths = fragments()
    if not paths:
        print("no fragments under changes/unreleased/")
        return
    new = _folded(paths)
    if dry_run:
        start, end = _unreleased_bounds(new)
        sys.stdout.write("## Unreleased\n" + new[start:end])
        return
    CHANGELOG.write_text(new, encoding="utf-8")
    for p in paths:
        p.unlink()
    print(f"folded {len(paths)} fragment(s) into CHANGELOG.md")


def _lead(item: str) -> str:
    """The bold sentence an entry opens with, or its first sentence when it has none."""
    m = BOLD_LEAD.match(item)
    if m:
        return " ".join(m.group("lead").split())
    text = " ".join(item.split())
    m = FIRST_SENTENCE.match(text)
    return m.group(0).rstrip() if m else text


def _outline(body: str) -> str:
    """Each entry of a version body as one line under its section heading."""
    out = []
    for name, content in _split_sections(body)[1]:
        items = [i.strip() for i in LIST_ITEM.split(content.strip("\n")) if i.strip()]
        if not items:
            continue
        out.append(f"### {name}\n")
        out.extend(f"- {_lead(item)}" for item in items)
        out.append("")
    return "\n".join(out)


def summary() -> None:
    """Print each unreleased entry as one line under its section, fragments included."""
    new = _folded(fragments())
    start, end = _unreleased_bounds(new)
    sys.stdout.write(_outline(new[start:end]))


def release(version: str, date: str | None) -> int:
    version = version.lstrip("v")
    if not VERSION.match(version):
        raise SystemExit(f"version {version!r} is not a semantic version")
    if date is None:
        date = _dt.date.today().isoformat()
    else:
        try:
            date = _dt.date.fromisoformat(date).isoformat()
        except ValueError:
            raise SystemExit(f"date {date!r} is not YYYY-MM-DD") from None
    render()
    text = CHANGELOG.read_text(encoding="utf-8")
    m = UNRELEASED.search(text)
    if not m:
        raise SystemExit("CHANGELOG.md has no '## Unreleased' heading")
    heading = f"## Unreleased\n\n## {version} — {date}\n"
    text = text[: m.start()] + heading + text[m.end() :]
    CHANGELOG.write_text(text, encoding="utf-8")
    print(f"CHANGELOG.md: Unreleased is now {version} — {date}")
    return 0


def support_statement() -> str:
    """The support period as SECURITY.md states it, between its support-statement markers."""
    text = SECURITY.read_text(encoding="utf-8")
    begin, end = text.find(SUPPORT_BEGIN), text.find(SUPPORT_END)
    if begin < 0 or end < begin:
        raise SystemExit(f"{_rel(SECURITY)} has no {SUPPORT_BEGIN} … {SUPPORT_END} block")
    return " ".join(text[begin + len(SUPPORT_BEGIN) : end].split())


def _mkdocs_url(key: str) -> str:
    m = re.search(rf"^{key}:[ \t]*(\S+)", MKDOCS.read_text(encoding="utf-8"), re.MULTILINE)
    if not m:
        raise SystemExit(f"{_rel(MKDOCS)} sets no {key}")
    return m.group(1).rstrip("/")


def version_section(version: str) -> str:
    """The body of CHANGELOG.md's section for `version`, heading excluded."""
    text = CHANGELOG.read_text(encoding="utf-8")
    m = re.search(rf"^## {re.escape(version)}(?: — .*)?\n", text, re.MULTILINE)
    if not m:
        raise SystemExit(f"CHANGELOG.md has no section for {version}")
    nxt = re.compile(r"^## ", re.MULTILINE).search(text, m.end())
    return text[m.end() : nxt.start() if nxt else len(text)].strip("\n")


def _entries(text: str) -> int:
    return sum(1 for line in text.splitlines() if line.startswith("- "))


def within_budget(section: str, version: str, repo: str) -> str:
    """The section as written when a release body holds it; else one line per entry, cut at an
    entry when even that is too long, with the full text pointed at in CHANGELOG.md at the tag."""
    if len(section) <= SECTION_BUDGET:
        return section
    full = f"[`CHANGELOG.md`]({repo}/blob/v{version}/CHANGELOG.md) at this tag"
    outline = _outline(section)
    body = f"One line per entry, the section being longer than a release body holds; the full text is in {full}.\n\n{outline}"
    if len(body) > SECTION_BUDGET:
        kept = body[: body.rfind("\n- ", 0, SECTION_BUDGET - 200)]
        body = f"{kept}\n\n… and {_entries(outline) - _entries(kept)} more entries, in {full}.\n"
    return body.rstrip("\n")


def release_notes(version: str | None) -> str:
    """A GitHub release body: the version's changelog section when one is named, then the
    support period from SECURITY.md and where the site explains verifying a download."""
    repo, site = _mkdocs_url("repo_url"), _mkdocs_url("site_url")
    parts = []
    if version is not None:
        version = version.lstrip("v")
        if not VERSION.match(version):
            raise SystemExit(f"version {version!r} is not a semantic version")
        parts.append(within_budget(version_section(version), version, repo))
    parts.append(
        f"**Supported versions.** {support_statement()} How to report a vulnerability, and what to"
        f" expect, is in [SECURITY.md]({repo}/security/policy)."
    )
    parts.append(
        f"**Verify your download.** Check `SHA256SUMS.txt` and its cosign signature before running"
        f" anything: [{site}/{VERIFY_PAGE}]({site}/{VERIFY_PAGE})."
    )
    return "\n\n".join(parts) + "\n"


def pull_requests(log: str) -> list[tuple[int, str]]:
    """The pull requests a `git log --format=%s%x1f%b%x1e` names, in its order: (number, title)."""
    found = []
    for record in log.split(LOG_RECORD):
        subject, _, body = record.strip("\n").partition(LOG_FIELD)
        if m := MERGE_SUBJECT.match(subject):
            title = next((line.strip() for line in body.splitlines() if line.strip()), "")
        elif m := SQUASH_SUBJECT.match(subject):
            title = m.group("title")
        else:
            continue
        found.append((int(m.group("number")), title))
    return found


def _plain_title(title: str) -> str:
    """A title as text: outside its code spans, the characters that open a link, an image or a tag are escaped.

    A code span closes on the next run of as many backticks as opened it; a run with none is text.
    A start that would open a block inside the list item (a heading, a list, a rule, a fence) is escaped too.
    """
    title = title.lstrip()

    def text(part: str) -> str:
        return re.sub(r"([\\\[\]<>])", r"\\\1", part)

    runs = list(re.finditer(r"`+", title))
    out, at, i = [], 0, 0
    while i < len(runs):
        opener = runs[i]
        closer = next((j for j in range(i + 1, len(runs)) if len(runs[j].group()) == len(opener.group())), None)
        end = opener.end() if closer is None else runs[closer].end()
        out.append(text(title[at : opener.start()]))
        out.append(title[opener.start() : end].replace("`", "\\`") if closer is None else title[opener.start() : end])
        at, i = end, i + 1 if closer is None else closer + 1
    plain = "".join(out) + text(title[at:])
    plain = re.sub(r"^([#+\-*_~=])", r"\\\1", plain)
    return re.sub(r"^(\d+)([.)])(?=\s|$)", r"\1\\\2", plain)


def pull_request_list(found: list[tuple[int, str]], repo: str, compare: str) -> str:
    """One linked line per pull request, cut at an entry when a release body has no room for all."""
    if not found:
        return "None.\n"
    lines = [
        f"- {_plain_title(title)} ([#{n}]({repo}/pull/{n}))" if title else f"- [#{n}]({repo}/pull/{n})"
        for n, title in found
    ]
    kept, size = 0, 0
    for line in lines:
        if size + len(line) + 1 > PULL_REQUEST_BUDGET:
            break
        kept, size = kept + 1, size + len(line) + 1
    out = "\n".join(lines[:kept]) + "\n"
    if kept < len(lines):
        out += f"\n… and {len(lines) - kept} more, in the [comparison]({repo}/compare/{compare}).\n"
    return out


def merged_pull_requests(since: str, head: str) -> str:
    """The pull requests merged into `head`'s own line after `since`, newest first."""

    def git(*args: str) -> str:
        done = subprocess.run(["git", "-C", str(ROOT), *args], capture_output=True, text=True)
        if done.returncode != 0:
            raise SystemExit(f"git {' '.join(args)}: {done.stderr.strip()}")
        return done.stdout

    def commit(rev: str) -> str:
        # A revision is never an option: one opening with `-` is refused before git sees it, and
        # only the full object name git answers with goes into the commands that follow.
        if not rev or rev.startswith("-"):
            raise SystemExit(f"not a revision: {rev!r}")
        name = git("rev-parse", "--verify", "--end-of-options", f"{rev}^{{commit}}").strip()
        if not OBJECT_NAME.fullmatch(name):
            raise SystemExit(f"git rev-parse {rev}: not an object name: {name!r}")
        return name

    first, last = commit(since), commit(head)
    log = git("log", "--first-parent", f"--format=%s{LOG_FIELD}%b{LOG_RECORD}", "--end-of-options", f"{first}..{last}")
    return pull_request_list(pull_requests(log), _mkdocs_url("repo_url"), f"{first}...{last}")


def main(argv: list[str] | None = None) -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    sub = ap.add_subparsers(dest="cmd", required=True)
    sub.add_parser("check", help="validate every fragment")
    r = sub.add_parser("render", help="fold fragments into CHANGELOG.md and delete them")
    r.add_argument("--dry-run", action="store_true", help="print the resulting Unreleased section, change nothing")
    sub.add_parser("summary", help="print one line per unreleased entry, fragments included; change nothing")
    rel = sub.add_parser("release", help="render, then turn Unreleased into a dated version section")
    rel.add_argument("version")
    rel.add_argument("--date", help="YYYY-MM-DD (default: today)")
    notes = sub.add_parser("release-notes", help="print a GitHub release body; without a version, only its support footer")
    notes.add_argument("version", nargs="?")
    prs = sub.add_parser("pull-requests", help="print one line per pull request merged after a revision")
    prs.add_argument("since", help="the revision the list starts after")
    prs.add_argument("--head", default="HEAD", help="the revision the list ends at (default: HEAD)")
    a = ap.parse_args(argv)
    if a.cmd == "check":
        return check()
    if a.cmd == "render":
        render(dry_run=a.dry_run)
        return 0
    if a.cmd == "summary":
        summary()
        return 0
    if a.cmd == "release-notes":
        sys.stdout.write(release_notes(a.version))
        return 0
    if a.cmd == "pull-requests":
        sys.stdout.write(merged_pull_requests(a.since, a.head))
        return 0
    return release(a.version, a.date)


if __name__ == "__main__":
    sys.exit(main())
