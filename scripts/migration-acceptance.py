#!/usr/bin/env python3
"""Check a JSON migration report without changing the migrated model."""

import argparse
import json
import os
import stat
import sys

VERDICTS = {"mapped", "approximated", "unmapped", "skipped"}


def validate_report(report):
    """Validate the report fields used by acceptance."""
    if not isinstance(report, dict) or not isinstance(report.get("entries"), list):
        raise ValueError("expected a migration report object with an entries array")
    if not report["entries"]:
        raise ValueError("report contains no entries; acceptance cannot be established")
    for index, entry in enumerate(report["entries"]):
        if not isinstance(entry, dict):
            raise ValueError(f"entry {index} is not an object")
        verdict = entry.get("verdict")
        if not isinstance(verdict, str) or verdict not in VERDICTS:
            raise ValueError(f"entry {index} has an unknown or missing verdict")
        for field in ("id", "kind", "name"):
            if not isinstance(entry.get(field), str):
                raise ValueError(f"entry {index} has a missing or invalid {field}")
    return report


def evaluate(report, rejected):
    """Return a decision without reading files or modifying report entries."""
    validate_report(report)
    rejected = frozenset(rejected)
    if not rejected or not rejected <= VERDICTS - {"mapped"}:
        raise ValueError("select at least one of approximated, unmapped or skipped")
    if not any(entry["verdict"] in {"mapped", "approximated"} for entry in report["entries"]):
        raise ValueError("report records no mapped or approximated elements; no useful output established")
    counts = dict.fromkeys(sorted(VERDICTS), 0)
    for entry in report["entries"]:
        counts[entry["verdict"]] += 1
    failures = [dict(entry) for entry in report["entries"] if entry["verdict"] in rejected]
    return {"accepted": not failures, "rejected": sorted(rejected),
            "counts": counts, "violations": failures}


def read_report(name):
    """Read the report the operator named: a regular file, or a pipe such as /dev/stdin or <(...)."""
    with open(name, encoding="utf-8") as source:
        # The kind is asked of the open file, so it is the kind of what is then read.
        mode = os.fstat(source.fileno()).st_mode
        if not (stat.S_ISREG(mode) or stat.S_ISFIFO(mode)):
            raise ValueError(f"{name} is neither a regular file nor a pipe")
        return json.loads(source.read())


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("report", help="JSON file written by -migration-report")
    parser.add_argument(
        "--reject", choices=sorted(VERDICTS - {"mapped"}), action="append",
        help="reject this verdict; repeat to select several (default: unmapped)",
    )
    args = parser.parse_args(argv)
    try:
        report = read_report(args.report)
        decision = evaluate(report, args.reject or ["unmapped"])
    except (OSError, ValueError, RecursionError) as error:
        print(f"migration acceptance: {error}", file=sys.stderr)
        return 2
    failures = decision["violations"]
    print("migration acceptance: " + ("rejected" if failures else "accepted"))
    print("reject verdicts: " + ", ".join(decision["rejected"]))
    print(", ".join(f"{count} {verdict}" for verdict, count in decision["counts"].items()))
    for entry in failures:
        print(json.dumps(entry, ensure_ascii=True, sort_keys=True))
    return 1 if failures else 0


if __name__ == "__main__":
    sys.exit(main())
