#!/usr/bin/env python3
"""Reproduce the documentation findings in review/reports/docs.md.

Run from the repository root:

    python3 review/repros/docs/verify.py            # all findings
    python3 review/repros/docs/verify.py 1 3 10     # selected findings

Each check asserts the desired/fixed state. It prints REPRODUCED and exits non-zero
while the finding is present; after an upstream fix the check prints OK. Read-only:
no repository file is modified (a temporary GOCACHE is not needed; `go run` uses the
normal build cache).
"""

from __future__ import annotations

import importlib.util
import pathlib
import re
import subprocess
import sys
from types import SimpleNamespace

ROOT = pathlib.Path(__file__).resolve().parents[3]

PROTO = ROOT / "api/proto/sysml.proto"
README = ROOT / "README.md"


def read(rel: str) -> str:
    return (ROOT / rel).read_text(encoding="utf-8")


def run(cmd: list[str], *, input_text: str | None = None) -> str:
    return subprocess.run(
        cmd,
        cwd=ROOT,
        input=input_text,
        capture_output=True,
        text=True,
        check=False,
    ).stdout


def header(n: int, title: str, command: str) -> None:
    print(f"\n=== [{n}] {title} ===")
    print(f"run: {command}")


def fail(n: int, lines: list[str]) -> bool:
    print(f"REPRODUCED [{n}]: finding is present (expected failing/wrong output above)")
    for line in lines:
        print(f"  observed: {line}")
    return False


def ok(n: int, detail: str) -> bool:
    print(f"OK [{n}]: {detail}")
    return True


def check_1() -> bool:
    header(1, "README client claims are stale", "python3 review/repros/docs/verify.py 1")
    readme = read("README.md")
    clients_doc = read("docs/reference/clients.md")
    problems = []
    go_out_of_scope = "with the edit API, conversion, verification, behaviour execution and Query out of scope" in readme
    go_convert = "func (c *client) Convert(" in read("client/opensysml/authoring.go")
    if go_out_of_scope and go_convert:
        problems.append("README.md:342 says Go API edit/convert/verify/exec/Query are out of scope; client/opensysml implements Convert/ApplyEdits/Verify*/ExecuteAction/Query")
    rust_v1 = "| Rust client library | 🚧 Blocking v1 client for parse, diagnostics, symbols, evaluation and instantiation" in readme
    rust_rpcs = "run_analysis" in read("client/rust/README.md") and "convert(" in read("client/rust/README.md")
    if rust_v1 and rust_rpcs:
        problems.append("README.md:345 calls Rust a v1 parse/eval/instantiate client; client/rust/README.md documents convert/verify/analysis/editing/queries")
    java_out = "the edit API, multi-document parsing, conversion, sweeps and the document RPCs are stated as out of scope" in readme
    java_all = "Every RPC the service offers is a method." in read("client/java/README.md")
    if java_out and java_all:
        problems.append("README.md:346 says Java edit/conversion/sweeps/documents are out of scope; client/java/README.md:373 says every RPC is a method")
    subset = "Node, Java and Rust cover a v1\nsubset" in readme or "Node, Java and Rust cover a v1 subset" in readme
    all_full = "The Go, Java, Julia and MATLAB clients each reach every RPC the service has" in clients_doc
    if subset and all_full:
        problems.append("README.md:613 says only Go/Python/.NET cover every RPC and Node/Java/Rust are a v1 subset; docs/reference/clients.md:56 says Go/Java/Julia/MATLAB reach every RPC (and Python/Node/Rust/.NET too)")
    central = "no release is on\n  Central yet" in readme or "no release is on Central yet" in readme
    central_now = "Maven Central from 0.10.1" in read("client/java/README.md") or "Maven Central from 0.10.1" in read("docs/reference/java-api.md")
    if central and central_now:
        problems.append("README.md:463 says no Java release is on Maven Central yet; client/java/README.md:14 and docs/reference/java-api.md:18 say it is on Central from 0.10.1")
    node_v1 = "Version 1 covers loading, evaluation, symbol lookup and instantiation" in readme
    node_full = "verification, analysis, editing," in read("docs/clients/node.md")
    if node_v1 and node_full:
        problems.append("README.md:668 says Node version 1 covers only load/eval/lookup/instantiate; docs/clients/node.md documents verification, analysis, editing, conversion, documents")
    if problems:
        return fail(1, problems)
    return ok(1, "README client claims agree with client code and docs/reference/clients.md")


def check_2() -> bool:
    header(2, "README Python quick example uses removed Instance.slots", "python3 review/repros/docs/verify.py 2")
    readme = read("README.md")
    uses_slots = 'instance.slots["mass"]' in readme
    has_slots = "class Instance" in read("client/python/opensysml/instance.py") and "def slots" in read("client/python/opensysml/instance.py")
    current_api = 'inst.mass' in read("docs/clients/python/instances.md")
    if uses_slots and not has_slots and current_api:
        return fail(2, [
            'README.md:642 uses print(instance.slots["mass"])',
            "client/python/opensysml/instance.py defines no slots member (hasattr(Instance, 'slots') is False)",
            "docs/clients/python/instances.md documents inst.mass / inst['mass']",
        ])
    return ok(2, "README Python example uses the current Instance API")


def check_3() -> bool:
    header(3, "Multiline markdown link to excluded page is not rewritten", "python3 review/repros/docs/verify.py 3")
    spec = importlib.util.spec_from_file_location("mkdocs_repo_links", ROOT / "scripts/mkdocs_repo_links.py")
    mod = importlib.util.module_from_spec(spec)
    assert spec.loader is not None
    spec.loader.exec_module(mod)

    class Files:
        def get_file_from_path(self, _path):
            return None  # excluded from the published site

    page = SimpleNamespace(file=SimpleNamespace(src_uri="reference/cli.md"))
    config = {
        "repo_url": "https://github.com/Open-MBEE/OpenSysML",
        "config_file_path": str(ROOT / "mkdocs.yml"),
        "docs_dir": str(ROOT / "docs"),
    }
    markdown = read("docs/reference/cli.md")
    out = mod.on_page_markdown(markdown, page, config, Files())
    # Desired: both links to excluded design notes are rewritten to GitHub.
    github_smt = re.search(r"https://github\.com/[^)\s]+/internals/design/smt-model-checking\.md", out)
    local_stale = "(../internals/design/smt-model-checking.md)" in out
    if local_stale or not github_smt:
        return fail(3, [
            "docs/reference/cli.md:2399-2400 wraps [SMT model\\nchecking](../internals/design/smt-model-checking.md)",
            "on_page_markdown leaves '(../internals/design/smt-model-checking.md)' unrewritten (built site emits href '../../internals/design/smt-model-checking/', a 404)",
            "the single-line bounded-model-checking link in the same file IS rewritten to GitHub",
        ])
    return ok(3, "all links to excluded docs are rewritten, including wrapped ones")


def check_4() -> bool:
    header(4, "Site hooks hard-code main while site builds from develop", "python3 review/repros/docs/verify.py 4")
    spec = importlib.util.spec_from_file_location("mkdocs_repo_links", ROOT / "scripts/mkdocs_repo_links.py")
    mod = importlib.util.module_from_spec(spec)
    assert spec.loader is not None
    spec.loader.exec_module(mod)
    files = SimpleNamespace(get_file_from_path=lambda _p: None)
    url = mod._rewrite(
        "../../docs/project/pilot-differential.md",
        (ROOT / "docs/guide").resolve(),
        (ROOT / "docs").resolve(),
        ROOT,
        "https://github.com/Open-MBEE/OpenSysML",
        files,
    )
    mkdocs = read("mkdocs.yml")
    edit_branch = re.search(r"edit_uri:\s*edit/([^/]+)/", mkdocs)
    branch = edit_branch.group(1) if edit_branch else "?"
    landing = read("scripts/mkdocs_landing.py")
    home = read("overrides/home.html")
    if f"/blob/{branch}/" not in url or "/blob/main/" in landing or "/blob/main/" in home:
        return fail(4, [
            f"mkdocs.yml edit_uri targets branch {branch!r}, but rewritten link is: {url}",
            "scripts/mkdocs_landing.py and overrides/home.html hard-code /blob/main/",
            "site pages built from develop link unpublished records/sources to the release branch main",
        ])
    return ok(4, "site hooks and landing template use the documented branch")


def check_5() -> bool:
    header(5, "Links to generated spec-compliance.md 404 on GitHub", "python3 review/repros/docs/verify.py 5")
    tracked = run(["git", "ls-files", "docs/project/spec-compliance.md"]).strip()
    present = (ROOT / "docs/project/spec-compliance.md").exists()
    refs = subprocess.run(
        ["git", "grep", "-n", "spec-compliance\\.md", "--", "README.md", "docs/guide", "docs/reference", "docs/project/README.md"],
        cwd=ROOT, capture_output=True, text=True, check=False,
    ).stdout.splitlines()
    ignore = ".gitignore:82:/docs/project/spec-compliance.md" if "/docs/project/spec-compliance.md" in read(".gitignore") else ""
    if not tracked and not present and refs:
        return fail(5, [
            "docs/project/spec-compliance.md is not tracked and does not exist on this branch",
            ignore or ".gitignore ignores it",
            f"{len(refs)} links in README/guide/reference/project README point at that missing file (e.g. {refs[0].split(':', 2)[0]}:{refs[0].split(':', 2)[1]})",
        ])
    return ok(5, "reader-facing links resolve on GitHub as well as the built site")


def check_6() -> bool:
    header(6, "Internals docs claim no faithful SysML printer exists", "python3 review/repros/docs/verify.py 6")
    testing = read("docs/internals/testing.md")
    arch = read("docs/internals/architecture.md")
    printer_claim = "no faithful SysML printer exists" in testing or "no faithful SysML printer exists" in arch
    has_format = (ROOT / "internal/syntax/format").is_dir() and any((ROOT / "internal/syntax/format").iterdir())
    writer_ref = "convert sysml" in read("docs/guide/07-saving-and-rdf.md")
    if printer_claim and has_format and writer_ref:
        hits = []
        for rel in ("docs/internals/testing.md", "docs/internals/architecture.md"):
            for i, line in enumerate(read(rel).splitlines(), 1):
                if "no faithful SysML printer exists" in line:
                    hits.append(f"{rel}:{i}: {line.strip()}")
        hits.append("internal/syntax/format exists and docs/guide/07-saving-and-rdf.md documents -convert sysml / %save notation writing")
        return fail(6, hits)
    return ok(6, "internals testing docs describe the current notation writer and round-trip gates")


def check_7() -> bool:
    header(7, "Stale version pins in install snippets", "python3 review/repros/docs/verify.py 7")
    version_match = re.search(r'VERSION\s*=\s*"([^"]+)"', read("client/python/opensysml/_version.py"))
    version = version_match.group(1) if version_match else "?"
    series = ".".join(version.split(".")[:2])
    pins = []
    for rel in ("docs/clients.md", "docs/clients/rust.md", "docs/reference/rust-api.md", "docs/guide/09-clients.md"):
        for i, line in enumerate(read(rel).splitlines(), 1):
            if 'opensysml = "0.9"' in line:
                pins.append(f"{rel}:{i}: {line.strip()}")
    go_pin = []
    for i, line in enumerate(read("README.md").splitlines(), 1):
        if "OpenSysML@v0.3.0" in line:
            go_pin.append(f"README.md:{i}: {line.strip()}")
    if version != series or pins or go_pin:
        if version != "0.9" and pins:
            return fail(7, [
                f"current release version is {version} (series {series})",
                *pins,
                *go_pin,
                'Cargo "0.9" matches only 0.9.x, so the snippets install an old client',
            ])
    return ok(7, f"install snippets match the current release series {series}")


def check_8() -> bool:
    header(8, "service-transports RPC count and capability table are stale", "python3 review/repros/docs/verify.py 8")
    proto = read("api/proto/sysml.proto")
    rpcs = re.findall(r"^  rpc ", proto, re.M)
    page = read("docs/reference/service-transports.md")
    stale_count = re.search(r"same (twenty-five|\d+) RPCs", page)
    caps = set()
    for path in (ROOT / "internal/frontend/grpc").glob("*.go"):
        if path.name.endswith("_test.go"):
            continue
        caps.update(re.findall(r'Capability[A-Za-z0-9_]+\s*=\s*"([^"]+)"', path.read_text(encoding="utf-8", errors="ignore")))
    missing = sorted(c for c in caps if f"`{c}`" not in page)
    bad_count = stale_count is not None and ("twenty-five" in stale_count.group(0) and len(rpcs) != 25)
    if bad_count or missing:
        lines = []
        if bad_count:
            lines.append(f"api/proto/sysml.proto defines {len(rpcs)} rpc declarations; service-transports.md:23 says 'same {stale_count.group(1)} RPCs'")
        if missing:
            lines.append(f"capabilities defined in internal/frontend/grpc but absent from the capability table: {', '.join(missing)}")
        return fail(8, lines)
    return ok(8, f"service-transports.md states {len(rpcs)} RPCs and documents every capability")


def check_9() -> bool:
    header(9, "architecture.md duplicates a stale status table", "python3 review/repros/docs/verify.py 9")
    arch = read("docs/internals/architecture.md")
    readme = read("README.md")
    lines = []
    if "| Expression evaluator & instance model (Tiers 1-3) | ✅ Complete |" in arch and "Supported subset" in readme:
        lines.append("docs/internals/architecture.md:709 says evaluator/instance model is ✅ Complete; README.md:325 says ✅ Supported subset with restrictions")
    if "| LSP server implementation | ✅ Complete |" in arch and "semantic token deltas not implemented" in readme:
        lines.append("docs/internals/architecture.md:716 says LSP server ✅ Complete; README.md:340 notes semantic token deltas are not implemented")
    if "gRPC service layer" not in arch.split("## Development Status", 1)[1].split("---", 1)[0]:
        lines.append("architecture.md Development Status table omits gRPC, MCP, document generation, migration, view rendering and clients present in README.md:317-350")
    if lines:
        return fail(9, lines)
    return ok(9, "architecture status agrees with the README status table")


def check_10() -> bool:
    header(10, "%budget reference says five bounds; REPL shows eight", "python3 review/repros/docs/verify.py 10")
    doc = read("docs/reference/repl-commands.md")
    doc_row = next((l for l in doc.splitlines() if l.startswith("| `%budget`")), "")
    out = run(["go", "run", "./cmd/sysml"], input_text="%budget\n%quit\n")
    bounds = [l.strip() for l in out.splitlines() if "OPENSYSML_MAX_" in l]
    says_five = "Show the five bounds" in doc_row
    if says_five and len(bounds) != 5:
        return fail(10, [
            f"docs/reference/repl-commands.md:63 says 'Show the five bounds'; %budget prints {len(bounds)} bounds:",
            *bounds,
        ])
    return ok(10, f"%budget documentation matches the {len(bounds)} bounds printed")


def check_11() -> bool:
    header(11, "environment.md says three OPENSYSML_SMT* variables; four listed", "python3 review/repros/docs/verify.py 11")
    text = read("docs/reference/environment.md")
    rows = [l for l in text.splitlines() if l.startswith("| `OPENSYSML_SMT")]
    says_three = "The three `OPENSYSML_SMT*` variables" in text
    if says_three and len(rows) == 4:
        return fail(11, [
            f"docs/reference/environment.md:59 says 'The three OPENSYSML_SMT* variables'; the table lists {len(rows)}:",
            *[r.split("|")[1].strip() for r in rows],
        ])
    return ok(11, f"environment.md count matches its {len(rows)} SMT variables")


def check_12() -> bool:
    header(12, "reference/README says seven ways; clients.md says eight", "python3 review/repros/docs/verify.py 12")
    ref = read("docs/reference/README.md")
    clients = read("docs/reference/clients.md")
    seven = "the seven ways to reach the engine" in ref
    eight = "reached from a program in eight ways" in clients
    if seven and eight:
        return fail(12, [
            "docs/reference/README.md:21: 'the seven ways to reach the engine from a program'",
            "docs/reference/clients.md:3: 'OpenSysML can be reached from a program in eight ways'",
        ])
    return ok(12, "reference index and client page agree on the number of ways")


def check_13() -> bool:
    header(13, "docs/project/roadmap.md is still the v0.11.0 snapshot", "python3 review/repros/docs/verify.py 13")
    roadmap = read("docs/project/roadmap.md")
    current = re.search(r'VERSION\s*=\s*"([^"]+)"', read("client/python/opensysml/_version.py")).group(1)
    latest_changelog = re.search(r"^## (\d+\.\d+\.\d+)", read("CHANGELOG.md"), re.M).group(1)
    baseline = re.search(r"Baseline: `(v\d+\.\d+\.\d+)`", roadmap)
    has_current = (f"v{current}" in roadmap) or ("historical snapshot" in roadmap.lower()) or (latest_changelog in roadmap)
    fragments = [p for p in (ROOT / "changes/unreleased").glob("*.md") if p.name != "README.md"]
    if baseline and baseline.group(1) == "v0.11.0" and not has_current:
        return fail(13, [
            f"docs/project/roadmap.md states Baseline {baseline.group(1)} (develop head 76c98694c, 2026-10-24) and mentions no v0.12/v0.13 update",
            f"current version is {current} (CHANGELOG.md latest {latest_changelog}), changes/unreleased has {len(fragments)} fragments",
        ])
    return ok(13, "roadmap reflects the current release or is marked historical")


def check_14() -> bool:
    header(14, "Visible contact placeholder in README", "python3 review/repros/docs/verify.py 14")
    readme = read("README.md")
    if "[Contact information to be added]" in readme:
        line = next(i for i, l in enumerate(readme.splitlines(), 1) if "[Contact information to be added]" in l)
        return fail(14, [f"README.md:{line}: ## Contact followed by [Contact information to be added]"])
    return ok(14, "README has no unfinished contact placeholder")


def check_15() -> bool:
    header(15, "Stray untracked root prose files", "python3 review/repros/docs/verify.py 15")
    names = ["ROADMAP.md", "GO_REVIEW_FINDINGS.md", "GO_REVIEW_FINDINGS.backup.md", "UPSTREAM_ASK_STATUS.md"]
    present = [n for n in names if (ROOT / n).exists()]
    if not present:
        print("N/A [15]: files absent (clean checkout); this finding is local-tree-only")
        return True
    status = run(["git", "status", "--short", "--", *names])
    untracked = [l[3:] for l in status.splitlines() if l.startswith("?? ")]
    if untracked and len(untracked) == len(present):
        lines = [f"{n} is untracked and unignored" for n in untracked]
        if (ROOT / "ROADMAP.md").exists() and "third_party/OpenSysML" in read("ROADMAP.md"):
            lines.append("ROADMAP.md refers to third_party/OpenSysML and library/docs paths absent from this repository")
        return fail(15, lines)
    return ok(15, "no stray untracked root prose files")


CHECKS = {
    1: check_1, 2: check_2, 3: check_3, 4: check_4, 5: check_5,
    6: check_6, 7: check_7, 8: check_8, 9: check_9, 10: check_10,
    11: check_11, 12: check_12, 13: check_13, 14: check_14, 15: check_15,
}


def main() -> int:
    ids = [int(a) for a in sys.argv[1:]] or sorted(CHECKS)
    unknown = [i for i in ids if i not in CHECKS]
    if unknown:
        print(f"unknown finding number(s): {unknown}; choose from {sorted(CHECKS)}", file=sys.stderr)
        return 2
    results = [(i, CHECKS[i]()) for i in ids]
    reproduced = [i for i, good in results if not good]
    print(f"\nSummary: {len(reproduced)} reproduced, {len(results) - len(reproduced)} clean: {reproduced}")
    return 1 if reproduced else 0


if __name__ == "__main__":
    sys.exit(main())
