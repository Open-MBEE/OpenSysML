#!/usr/bin/env python3
"""Check a JSON migration report without changing the migrated model."""

import argparse
import errno
import hashlib
import json
import ntpath
import os
import posixpath
import re
import signal
import stat
import subprocess
import sys

VERDICTS = {"mapped", "approximated", "unmapped", "skipped"}
# The report format versions read. A report without formatVersion was written
# before reports were versioned: its entries are read, but it binds nothing.
FORMAT_VERSIONS = {1}
# The layout summary's counts of diagram content the migration did not write.
LAYOUT_LOSS_COUNTS = (
    "diagramsUnmatched", "geometryOmitted", "placementsUnexposed", "placementsDangling",
    "routesUnexposed", "routesDangling", "malformed", "picturesUndrawn",
)
LAYOUT_LOSS_TALLIES = ("unsupported", "dropped")
# The reparse tag of a Windows junction, a directory that leads elsewhere as a link does.
JUNCTION = 0xA0000003
# The seconds --validate-with lets its tool run unless --validate-timeout says otherwise.
VALIDATE_SECONDS = 600
# The names Windows reserves for devices, whatever directory or extension they are given.
WINDOWS_DEVICES = frozenset(["con", "prn", "aux", "nul", "conin$", "conout$"]
                            + [f"{port}{digit}" for port in ("com", "lpt") for digit in "0123456789\u00b9\u00b2\u00b3"])


def is_count(value):
    return isinstance(value, int) and not isinstance(value, bool) and value >= 0


def validate_fingerprint(value, what):
    if not isinstance(value, dict) or not is_count(value.get("bytes")):
        raise ValueError(f"{what} is not a digest and a byte count")
    digest = value.get("sha256")
    if not isinstance(digest, str) or len(digest) != 64 or set(digest) - set("0123456789abcdef"):
        raise ValueError(f"{what} is not a digest and a byte count")


def validate_entries(entries):
    """Validate the report's entries: each an object with a known verdict and its names."""
    for index, entry in enumerate(entries):
        if not isinstance(entry, dict):
            raise ValueError(f"entry {index} is not an object")
        verdict = entry.get("verdict")
        if not isinstance(verdict, str) or verdict not in VERDICTS:
            raise ValueError(f"entry {index} has an unknown or missing verdict")
        for field in ("id", "kind", "name"):
            if not isinstance(entry.get(field), str):
                raise ValueError(f"entry {index} has a missing or invalid {field}")


def validate_files(files):
    """Validate the report's files: each a fingerprint under a path beside the model."""
    if not isinstance(files, dict):
        raise ValueError("report files is not an object")
    for name, fingerprint in files.items():
        if (not name or posixpath.isabs(name) or ".." in name.split("/") or "\\" in name
                or any(ntpath.splitdrive(part)[0] for part in name.split("/"))):
            raise ValueError(f"report file {json.dumps(name)} is not a path beside the model")
        validate_fingerprint(fingerprint, f"report file {json.dumps(name)}")


def validate_layout(layout):
    """Validate the report's layout summary: its loss counts and its tallies of counts."""
    if not isinstance(layout, dict):
        raise ValueError("report layout is not an object")
    for field in LAYOUT_LOSS_COUNTS:
        if field in layout and not is_count(layout[field]):
            raise ValueError(f"report layout {field} is not a count")
    for field in LAYOUT_LOSS_TALLIES:
        tally = layout.get(field, {})
        if not isinstance(tally, dict) or not all(is_count(count) for count in tally.values()):
            raise ValueError(f"report layout {field} is not an object of counts")


def validate_report(report):
    """Validate the report fields used by acceptance."""
    if not isinstance(report, dict) or not isinstance(report.get("entries"), list):
        raise ValueError("expected a migration report object with an entries array")
    if not report["entries"]:
        raise ValueError("report contains no entries; acceptance cannot be established")
    validate_entries(report["entries"])
    if "formatVersion" in report:
        version = report["formatVersion"]
        if not is_count(version) or version not in FORMAT_VERSIONS:
            raise ValueError(f"report format version {json.dumps(version)} is not supported; "
                             f"this checker reads {', '.join(map(str, sorted(FORMAT_VERSIONS)))} "
                             "and reports without a version")
    for field in ("input", "output"):
        if field in report:
            validate_fingerprint(report[field], f"report {field}")
    validate_files(report.get("files", {}))
    if "layout" in report:
        validate_layout(report["layout"])
    return report


def layout_loss(report):
    """Return the validated report's nonzero layout loss counts, by field."""
    layout = report.get("layout", {})
    loss = {field: layout[field] for field in LAYOUT_LOSS_COUNTS if layout.get(field)}
    for field in LAYOUT_LOSS_TALLIES:
        total = sum(layout.get(field, {}).values())
        if total:
            loss[field] = total
    return loss


def is_device_name(name):
    """Report whether a name is one Windows opens as a device or a pipe rather than a file."""
    if name.replace("/", "\\").startswith(("\\\\.\\", "\\\\?\\")):
        return True
    stem = re.split(r"[\\/]", name)[-1].split(".")[0].split(":")[0].rstrip(" ").lower()
    return stem in WINDOWS_DEVICES


def open_regular(name):
    """Open a file to read its bytes without waiting on a pipe or a device."""
    if hasattr(os, "O_NONBLOCK"):
        # A pipe opens at once, and is refused by its kind once open.
        return os.open(name, os.O_RDONLY | os.O_NONBLOCK)
    # Without a non-blocking open, as on Windows, the kind is asked before opening.
    if is_device_name(name) or not stat.S_ISREG(os.stat(name).st_mode):
        raise ValueError(f"{name} is not a regular file")
    return os.open(name, os.O_RDONLY | getattr(os, "O_BINARY", 0))


def matches(name, expected, opened=open_regular):
    """Report whether the regular file named has the size and digest expected."""
    with open(opened(name), "rb") as source:
        status = os.fstat(source.fileno())
        if not stat.S_ISREG(status.st_mode):
            raise ValueError(f"{name} is not a regular file")
        if status.st_size != expected["bytes"]:
            return False
        digest = hashlib.sha256()
        for block in iter(lambda: source.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest() == expected["sha256"]


def is_link(status):
    """Report whether a file's own status is that of a symbolic link or a Windows junction."""
    return stat.S_ISLNK(status.st_mode) or getattr(status, "st_reparse_tag", 0) == JUNCTION


def open_beside(directory, parts):
    """Open the file the parts name under the directory, following no link on the way to it."""
    def refused(steps):
        link = os.path.join(directory, *parts[:steps])
        return ValueError(f"{os.path.join(directory, *parts)} is reached through a link, {link}; "
                          "a file beside the model is read as itself")
    if os.open not in os.supports_dir_fd or not hasattr(os, "O_NOFOLLOW"):
        # Without an open relative to a directory, as on Windows, each step is asked before opening.
        path = directory
        for index, part in enumerate(parts):
            path = os.path.join(path, part)
            if is_link(os.lstat(path)):
                raise refused(index + 1)
        return open_regular(path)
    # Each step is opened inside the one before, so no step can be swapped for a link once it is passed.
    # A directory is opened to be passed through, which asks only the permission to search it.
    through = getattr(os, "O_PATH", os.O_RDONLY) | os.O_DIRECTORY
    at = os.open(directory, through)
    try:
        for index, part in enumerate(parts):
            last = index == len(parts) - 1
            flags = os.O_NOFOLLOW | (os.O_RDONLY | getattr(os, "O_NONBLOCK", 0) if last else through)
            if is_link(os.stat(part, dir_fd=at, follow_symlinks=False)):
                raise refused(index + 1)
            try:
                step = os.open(part, flags, dir_fd=at)
            except OSError as err:
                # The step became a link after it was asked about; a file where a directory is due is not one.
                if err.errno in (errno.ELOOP, errno.EMLINK) or (
                        err.errno == errno.ENOTDIR and is_link(os.stat(part, dir_fd=at, follow_symlinks=False))):
                    raise refused(index + 1) from None
                raise
            os.close(at)
            at = step
        opened, at = at, None
        return opened
    finally:
        if at is not None:
            os.close(at)


def check_bound(report, field, name):
    """Fail unless the file named is the one the validated report's field fingerprints."""
    if field not in report:
        raise ValueError(f"report records no {field} digest, so it cannot be bound to {name}")
    if not matches(name, report[field]):
        raise ValueError(f"{name} is not the {field} this report was written for")


def check_binding(report, source, model):
    """Fail unless the files named are the ones the validated report accounts for."""
    if source is not None:
        check_bound(report, "input", source)
    if model is not None:
        check_bound(report, "output", model)
        # The migration writes its files beside the model file itself, not beside a link to it.
        beside = os.path.dirname(os.path.realpath(model))
        for name, expected in sorted(report.get("files", {}).items()):
            parts = name.split("/")
            if not matches(os.path.join(beside, *parts), expected, lambda _, parts=parts: open_beside(beside, parts)):
                raise ValueError(f"{os.path.join(beside, *parts)} is not the file this report was written for")


def validate_model(tool, model, seconds):
    """Run the tool's validation of the model; return its exit status, or fail past the time allowed."""
    # An absolute path cannot be read as an option, whatever the file is named.
    # The tool leads a process group of its own where there are groups, so what it starts ends with it.
    with subprocess.Popen([tool, "-validate", os.path.abspath(model)], stdin=subprocess.DEVNULL,
                          stdout=subprocess.DEVNULL, start_new_session=True) as process:
        try:
            return process.wait(timeout=seconds)
        except BaseException as stopped:
            # An interrupt of the checker does not reach the tool's group, so the tool is stopped here too.
            if hasattr(os, "killpg"):
                os.killpg(process.pid, signal.SIGKILL)
            else:
                process.kill()
            process.wait()
            if not isinstance(stopped, subprocess.TimeoutExpired):
                raise
            raise ValueError(f"{tool} -validate did not finish within {seconds:g} seconds and was stopped; "
                             "nothing was validated") from None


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
    parser.add_argument("--model", metavar="FILE",
                        help="the migrated model; refuse a report written for other bytes, "
                             "or whose image files beside the model differ")
    parser.add_argument("--source", metavar="FILE",
                        help="the SysML v1 input; refuse a report written for other bytes")
    parser.add_argument("--reject-layout-loss", action="store_true",
                        help="reject a report whose layout summary counts diagram content left unwritten")
    parser.add_argument("--validate-with", metavar="SYSML",
                        help="reject unless `SYSML -validate` passes the model; needs --model")
    parser.add_argument("--validate-timeout", metavar="SECONDS", type=float, default=VALIDATE_SECONDS,
                        help="stop the --validate-with tool and fail when it runs longer "
                             f"(default: {VALIDATE_SECONDS})")
    args = parser.parse_args(argv)
    if args.validate_with and not args.model:
        parser.error("--validate-with needs --model")
    if not 0 < args.validate_timeout < float("inf"):
        parser.error("--validate-timeout needs a positive number of seconds")
    try:
        report = read_report(args.report)
        decision = evaluate(report, args.reject or ["unmapped"])
        check_binding(report, args.source, args.model)
        loss = layout_loss(report) if args.reject_layout_loss else {}
        invalid = args.validate_with and validate_model(args.validate_with, args.model, args.validate_timeout)
    except (OSError, ValueError, RecursionError) as error:
        print(f"migration acceptance: {error}", file=sys.stderr)
        return 2
    failures = decision["violations"]
    rejected = bool(failures or loss or invalid)
    print("migration acceptance: " + ("rejected" if rejected else "accepted"))
    print("reject verdicts: " + ", ".join(decision["rejected"]))
    print(", ".join(f"{count} {verdict}" for verdict, count in decision["counts"].items()))
    for entry in failures:
        print(json.dumps(entry, ensure_ascii=True, sort_keys=True))
    for name, what in ((args.source, "input"), (args.model, "output")):
        if name is not None:
            print(f"{what}: {name} is the {what} the report was written for")
    if args.reject_layout_loss:
        if loss:
            recorded = json.dumps(loss, sort_keys=True)
        else:
            recorded = "none recorded" if "layout" in report else "the report has no layout summary"
        print("layout loss: " + recorded)
    if args.validate_with:
        print(f"validation: {args.validate_with} -validate " +
              (f"exited {invalid}" if invalid else "passed"))
    return 1 if rejected else 0


if __name__ == "__main__":
    sys.exit(main())
