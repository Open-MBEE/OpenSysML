#!/usr/bin/env python3
"""The .NET client's coverage, sample, API and golden gates, which MSBuild cannot express.

    python3 client/dotnet/scripts/dotnet-gates.py coverage RESULTS_DIR [--generated PATH ...]
    python3 client/dotnet/scripts/dotnet-gates.py sample --expect LINE [--dotnet DOTNET] [--binary PATH]
    python3 client/dotnet/scripts/dotnet-gates.py metamodel-sample --expect LINE [--dotnet DOTNET]
    python3 client/dotnet/scripts/dotnet-gates.py conformance-check --report R --log L --junit J \
        --reference-report RR --reference-log RL --expected-skips E
    python3 client/dotnet/scripts/dotnet-gates.py promote-api [--check]
    python3 client/dotnet/scripts/dotnet-gates.py goldens [--check] [--dotnet DOTNET]
    python3 client/dotnet/scripts/dotnet-gates.py adjacent-releases [--count N] [--directory DIR]

`coverage` fails unless RESULTS_DIR holds at least one coverlet Cobertura report,
each measuring some handwritten library code under client/dotnet/src and none of
the generated files named by --generated, which the run must exclude by path.
There is no percentage threshold.

`sample` runs the built Vehicle sample twice: with $OPENSYSML_SERVICE naming a sysml-grpc the
gate starts on a port the kernel chooses, and with $OPENSYSML_GRPC_BINARY alone naming the
binary, which the sample starts as its private service. Each run must print exactly the version
that binary reports and its capability count, then the sedan it parsed, looked up and evaluated
the redefined mass of. The binary is --binary or $OPENSYSML_GRPC_BINARY; without one the sample
is not run, unless $OPENSYSML_REQUIRE_SERVICE is set, which makes it a failure.

`metamodel-sample` runs the built MetamodelReader sample over the sysml-toolkit export the metamodel
reader's tests read, with neither a service nor a binary named: it references the metamodel alone and
needs neither. It must print exactly what it read.

`conformance-check` holds a run of the .NET conformance runner to the reference runner's run of
the same suite against the same service. Both reports must have the reference report's members in
its order and totals that add up, and the .NET JUnit report the same totals, one suite per
configuration and protocol and one case per scenario with its matching outcome. Then, scenario by
scenario, both runs must agree on the outcome, the status, the capabilities missing and whether the without-capability
expectation applied, and their -v logs on the normalized response. Timing and what answered are
not compared, the wall time each row of a sweep, of runs or of a comparison reports included, nor the time a recording
states in the records it generates and the hash of the recorded model that follows from it, which is
compared only as present or not. A .NET skip the expected skips list is excluded, as reviewed; nothing else is. The
service's capabilities are compared as a set, since the client holds them as one.

`promote-api` moves each library's PublicAPI.Unshipped.txt into the PublicAPI.Shipped.txt beside
it, as a release does: entries are added, `*REMOVED*` entries delete what they name, and the
shipped baseline is written in ordinal order. With --check it changes nothing and fails while
anything is unshipped, which the release workflow runs at the tag.

`goldens` regenerates each committed golden file of the typed-code generator from the documents
client/dotnet/test/testdata/generate/goldens.json names, by running the built generator with the
arguments the manifest records, as a user would. With --check it writes nothing and fails unless
every golden is what its documents generate. The service is the generator's default: the one
$OPENSYSML_SERVICE names, else a private one from $OPENSYSML_GRPC_BINARY.

`adjacent-releases` installs this platform's `sysml-grpc` of the newest N releases (two by default)
that client/release-digests.json pins, under DIR/<tag>/ (build/adjacent-releases by default), and
prints their paths joined by the platform's path separator: the value of
$OPENSYSML_ADJACENT_GRPC_BINARIES, which the client's adjacent-release tests run the built client
against. A download is kept only when its SHA-256 is the pinned one, and one already there with
that digest is not fetched again.
"""

import argparse
import glob
import hashlib
import http.client
import json
import os
import platform
import re
import socket
import subprocess
import sys
import tempfile
import threading
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

REPO_ROOT = os.path.dirname(
    os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
)
HANDWRITTEN_ROOT = "client/dotnet/src/"
SAMPLE_PROJECT = "client/dotnet/samples/Vehicle"
SERVICE_VARIABLE = "OPENSYSML_SERVICE"
SAMPLE_MODEL_LINE = "Demo::sedan (partUsage): mass = 1800.0"
BINARY_VARIABLE = "OPENSYSML_GRPC_BINARY"
REQUIRE_VARIABLE = "OPENSYSML_REQUIRE_SERVICE"
STARTUP_TIMEOUT = 30
RUN_TIMEOUT = 120
SHUTDOWN_GRACE = 10
API_ROOT = os.path.join(REPO_ROOT, "client", "dotnet", "src")
API_SHIPPED = "PublicAPI.Shipped.txt"
API_UNSHIPPED = "PublicAPI.Unshipped.txt"
API_REMOVED = "*REMOVED*"
API_NULLABLE = "#nullable enable"
GOLDENS_MANIFEST = os.path.join(REPO_ROOT, "client", "dotnet", "test", "testdata", "generate", "goldens.json")
GENERATE_PROJECT = "client/dotnet/src/OpenMBEE.OpenSysML.Generate"
RELEASE_DIGESTS = os.path.join(REPO_ROOT, "client", "release-digests.json")
RELEASE_REPO = "Open-MBEE/OpenSysML"
RELEASE_DOWNLOADS = "https://github.com/"
ADJACENT_DIRECTORY = os.path.join(REPO_ROOT, "build", "adjacent-releases")
ADJACENT_COUNT = 2
ADJACENT_VARIABLE = "OPENSYSML_ADJACENT_GRPC_BINARIES"
DOWNLOAD_SCHEMES = ("https",)
# A read that stalls this long, a transfer this long or a body this large fails: a release binary is under 80 MiB.
DOWNLOAD_TIMEOUT = 30
DOWNLOAD_DEADLINE = 240
DOWNLOAD_LIMIT = 512 << 20
DOWNLOAD_REDIRECTS = 5
RELEASE_TAG = re.compile(r"v(\d+)\.(\d+)\.(\d+)")
RELEASE_SYSTEMS = {"Linux": "linux", "Darwin": "darwin", "Windows": "windows"}
RELEASE_MACHINES = {"x86_64": "amd64", "amd64": "amd64", "aarch64": "arm64", "arm64": "arm64"}
METAMODEL_SAMPLE_PROJECT = "client/dotnet/samples/MetamodelReader"
METAMODEL_SAMPLE_INPUT = "client/python/tests/fixtures/metamodel/bigger.full.json"
# What the sample prints, each line a pattern: the metamodel release may change.
METAMODEL_SAMPLE_LINES = (
    r"87 elements, 1 root namespace\(s\), metamodel [0-9]{8}",
    r"part def Base owns mass",
    r"part def Vehicle owns mass2, wheel, p, cargo, a, c, s",
    r"part wheel : \(none\)",
    r"part v : Vehicle",
)


class GateError(Exception):
    """A gate's condition does not hold."""


def _normalized(path):
    return path.replace("\\", "/")


def check_report(path, generated=()):
    """Check one Cobertura report.

    Args:
        path (str): The report
        generated (iterable[str]): Path suffixes of generated files the run excludes

    Returns:
        tuple[int, int]: Lines covered and lines valid

    Raises:
        GateError: If the report measures nothing, measures a generated file, or
            measures a file outside the handwritten library sources
    """
    try:
        root = ET.parse(path).getroot()
    except ET.ParseError as e:
        raise GateError(f"{path} is not XML: {e}") from e
    if root.tag != "coverage":
        raise GateError(f"{path} is not a Cobertura report")
    classes = root.findall("./packages/package/classes/class")
    valid = int(root.get("lines-valid", "0"))
    if not classes or valid <= 0:
        raise GateError(f"{path} measures no code")
    sources = [_normalized(source.text or "") for source in root.findall("./sources/source")]
    for cls in classes:
        filename = _normalized(cls.get("filename", ""))
        candidates = _resolved(filename, sources)
        if any(c.endswith("/" + _normalized(g).lstrip("/")) for c in candidates for g in generated):
            raise GateError(f"{path} measures generated {filename}; exclude it by path")
        if not any(f"/{HANDWRITTEN_ROOT}" in f"/{c}" for c in candidates):
            raise GateError(f"{path} measures {filename}, outside {HANDWRITTEN_ROOT}")
    return int(root.get("lines-covered", "0")), valid


def _resolved(filename, sources):
    """The paths a class's filename may name: itself when absolute or when the report lists
    no sources, otherwise relative to each source, as Cobertura reads it."""
    if not sources or filename.startswith("/") or re.match(r"^[A-Za-z]:/", filename):
        return [filename]
    return [source.rstrip("/") + "/" + filename for source in sources if source]


def coverage(results_dir, generated=()):
    """Check every Cobertura report a coverage run wrote.

    Args:
        results_dir (str): The run's results directory
        generated (iterable[str]): Path suffixes of generated files the run excludes

    Returns:
        list[tuple[str, int, int]]: Each report with its lines covered and valid

    Raises:
        GateError: If there is no report or any report fails check_report
    """
    reports = sorted(glob.glob(os.path.join(results_dir, "**", "*.cobertura*.xml"), recursive=True))
    if not reports:
        raise GateError(f"{results_dir} holds no Cobertura report")
    return [(report, *check_report(report, generated)) for report in reports]


def _required(environ):
    value = (environ.get(REQUIRE_VARIABLE) or "").strip().lower()
    return value not in ("", "0", "false", "no")


def _run_sample(dotnet, project, environ, args=()):
    try:
        result = subprocess.run(
            [dotnet, "run", "--project", project, "-c", "Release", "--no-build", *(["--", *args] if args else [])],
            cwd=REPO_ROOT, env=environ, capture_output=True, text=True, timeout=RUN_TIMEOUT, check=False,
        )
    except (OSError, subprocess.TimeoutExpired) as e:
        raise GateError(f"cannot run the sample {project}: {e}") from e
    if result.returncode != 0:
        raise GateError(
            f"the sample {project} exited {result.returncode}:\n{(result.stdout + result.stderr).strip()}"
        )
    return result.stdout.splitlines()


def _binary_version(binary):
    try:
        result = subprocess.run([binary, "-version"], capture_output=True, text=True, timeout=RUN_TIMEOUT, check=False)
    except (OSError, subprocess.TimeoutExpired) as e:
        raise GateError(f"cannot run {binary} -version: {e}") from e
    first = result.stdout.splitlines()[0] if result.stdout else ""
    match = re.fullmatch(r"sysml-grpc version (\S+)", first.strip())
    if result.returncode != 0 or not match:
        raise GateError(f"{binary} -version exited {result.returncode} and printed {first!r}")
    return match.group(1)


def _read_line(stream, timeout):
    line = []
    reader = threading.Thread(target=lambda: line.append(stream.readline()), daemon=True)
    reader.start()
    reader.join(timeout)
    return line[0] if line else None


def _check_served(lines, version, how):
    pattern = rf"sysml-grpc {re.escape(version)}, [1-9][0-9]* capabilities"
    if len(lines) != 2 or not re.fullmatch(pattern, lines[0]) or lines[1] != SAMPLE_MODEL_LINE:
        raise GateError(f"{how}, the sample printed {lines!r}, not a line matching {pattern!r} and {SAMPLE_MODEL_LINE!r}")


def sample(dotnet="dotnet", binary=None, project=SAMPLE_PROJECT, environ=None):
    """Run the sample against a service the gate starts, and against one it starts privately.

    Args:
        dotnet (str): The dotnet host to run
        binary (str): The sysml-grpc binary; $OPENSYSML_GRPC_BINARY when None
        project (str): The sample project, relative to the repository root
        environ (dict): The environment to run in; this process's when None

    Returns:
        str | None: The service line the sample printed, or None when no binary was configured

    Raises:
        GateError: If the sample's output is not what it must be, or a required service is absent
    """
    environ = dict(os.environ if environ is None else environ)
    environ.pop(SERVICE_VARIABLE, None)
    binary = binary or environ.get(BINARY_VARIABLE)
    environ.pop(BINARY_VARIABLE, None)
    if not binary:
        if _required(environ):
            raise GateError(f"${REQUIRE_VARIABLE} is set, but ${BINARY_VARIABLE} names no sysml-grpc for the sample")
        return None
    if not os.path.isfile(binary):
        raise GateError(f"{binary}, the sysml-grpc the sample is to connect to, is not a file")
    version = _binary_version(binary)

    try:
        service = subprocess.Popen(
            [binary, "-port", "0", "-health-port", "0", "-report-address", "-exit-with-parent"],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True,
        )
    except OSError as e:
        raise GateError(f"cannot start {binary}: {e}") from e
    try:
        address = _read_line(service.stdout, STARTUP_TIMEOUT)
        if not address or not address.strip():
            raise GateError(f"{binary} reported no address within {STARTUP_TIMEOUT}s")
        named = dict(environ)
        named[SERVICE_VARIABLE] = address.strip()
        lines = _run_sample(dotnet, project, named)
    finally:
        service.stdin.close()
        try:
            service.wait(SHUTDOWN_GRACE)
        except subprocess.TimeoutExpired:
            service.kill()
            service.wait()
        service.stdout.close()

    _check_served(lines, version, f"connected to sysml-grpc {version}")

    private = dict(environ)
    private[BINARY_VARIABLE] = binary
    lines = _run_sample(dotnet, project, private)
    _check_served(lines, version, f"starting sysml-grpc {version} privately")
    return lines[0]


def metamodel_sample(dotnet="dotnet", project=METAMODEL_SAMPLE_PROJECT, environ=None):
    """Run the metamodel sample over the toolkit fixture, with no service or binary named.

    Args:
        dotnet (str): The dotnet host to run
        project (str): The sample project, relative to the repository root
        environ (dict): The environment to run in; this process's when None

    Returns:
        list[str]: The lines the sample printed

    Raises:
        GateError: If the sample fails or prints anything but what the fixture holds
    """
    environ = dict(os.environ if environ is None else environ)
    environ.pop(SERVICE_VARIABLE, None)
    environ.pop(BINARY_VARIABLE, None)
    lines = _run_sample(dotnet, project, environ, [os.path.join(REPO_ROOT, METAMODEL_SAMPLE_INPUT)])
    patterns = METAMODEL_SAMPLE_LINES
    if len(lines) != len(patterns) or not all(re.fullmatch(p, line) for p, line in zip(patterns, lines)):
        raise GateError(f"reading {METAMODEL_SAMPLE_INPUT}, the sample printed {lines!r}, not lines matching {list(patterns)!r}")
    return lines


TOTALS = ("total", "passed", "failed", "skipped", "errored", "without_capability")
OUTCOME_TOTALS = {"pass": "passed", "fail": "failed", "skip": "skipped", "error": "errored"}
# Each object of a report, its members in the reference runner's order; True marks a member it may omit.
REPORT_MEMBERS = [("service", False), ("mcp_server", True)] + [(t, False) for t in TOTALS] + [("configurations", False)]
CONFIGURATION_MEMBERS = (
    [("name", False), ("unavailable_capabilities", True)] + [(t, False) for t in TOTALS] + [("protocols", False)]
)
PROTOCOL_MEMBERS = (
    [("protocol", False), ("service", False), ("capabilities", False)] + [(t, False) for t in TOTALS] + [("results", False)]
)
RESULT_MEMBERS = [
    ("id", False),
    ("outcome", False),
    ("rpc", False),
    ("reason", True),
    ("failures", True),
    ("status", False),
    ("without_capability", True),
    ("missing_capabilities", True),
    ("duration_ms", False),
]
LOG_MARK = re.compile(r"^(PASS|FAIL|SKIP|ERR) +(\S+) +(\S+)$")
LOG_SUMMARY = re.compile(r"^\[(\S+)\] \d+ scenarios: ")
LOG_INDENT = " " * 7


def _object(value, where, members):
    """Check an object has only the members named, in their order, and every one not optional."""
    if not isinstance(value, dict):
        raise GateError(f"{where} is not an object")
    names = [name for name, _ in members]
    unknown = [key for key in value if key not in names]
    if unknown:
        raise GateError(f"{where} has unknown member {unknown[0]!r}")
    missing = [name for name, optional in members if not optional and name not in value]
    if missing:
        raise GateError(f"{where} has no {missing[0]!r}")
    order = [name for name in names if name in value]
    if list(value) != order:
        raise GateError(f"{where} orders its members {list(value)}, want {order}")
    return value


def _totals(value, where, counted):
    for name in TOTALS:
        if value[name] != counted[name]:
            raise GateError(f"{where}: {name} is {value[name]}, but its parts add up to {counted[name]}")


def check_conformance_report(path):
    """Check a conformance report has the reference runner's shape and that its totals add up.

    Args:
        path (str): The report

    Returns:
        dict: The report

    Raises:
        GateError: If it is not JSON, has another shape, or a total disagrees with its parts
    """
    try:
        with open(path, encoding="utf-8") as f:
            report = json.load(f)
    except (OSError, ValueError) as e:
        raise GateError(f"{path} is not a readable JSON report: {e}") from e
    _object(report, path, REPORT_MEMBERS)
    report_counted = dict.fromkeys(TOTALS, 0)
    for c, configuration in enumerate(report["configurations"]):
        where = f"{path}: configuration {c}"
        _object(configuration, where, CONFIGURATION_MEMBERS)
        configuration_counted = dict.fromkeys(TOTALS, 0)
        for p, protocol in enumerate(configuration["protocols"]):
            at = f"{where} protocol {p}"
            _object(protocol, at, PROTOCOL_MEMBERS)
            counted = dict.fromkeys(TOTALS, 0)
            for r, result in enumerate(protocol["results"]):
                _object(result, f"{at} result {r}", RESULT_MEMBERS)
                if result["outcome"] not in OUTCOME_TOTALS:
                    raise GateError(f"{at} result {r} ends {result['outcome']!r}")
                counted["total"] += 1
                counted[OUTCOME_TOTALS[result["outcome"]]] += 1
                counted["without_capability"] += 1 if result.get("without_capability") else 0
            _totals(protocol, at, counted)
            for name in TOTALS:
                configuration_counted[name] += counted[name]
        _totals(configuration, where, configuration_counted)
        for name in TOTALS:
            report_counted[name] += configuration_counted[name]
    _totals(report, path, report_counted)
    return report


def check_conformance_junit(path, report):
    """Check a JUnit report states a JSON report's results: its totals, a suite per configuration
    and protocol, and a case per scenario, in order, with its matching outcome.

    Raises:
        GateError: If it is not JUnit XML or disagrees with the report
    """
    try:
        root = ET.parse(path).getroot()
    except (OSError, ET.ParseError) as e:
        raise GateError(f"{path} is not readable XML: {e}") from e
    if root.tag != "testsuites":
        raise GateError(f"{path} is not a JUnit report")

    def counts(element, totals, where):
        for attribute, total in (("tests", "total"), ("failures", "failed"), ("errors", "errored"), ("skipped", "skipped")):
            if element.get(attribute) != str(totals[total]):
                raise GateError(f"{where}: {attribute}={element.get(attribute)!r}, but the report counts {totals[total]}")

    counts(root, report, path)
    protocols = [(c, p) for c in report["configurations"] for p in c["protocols"]]
    suites = root.findall("testsuite")
    if len(suites) != len(protocols):
        raise GateError(f"{path} has {len(suites)} suites, but the report runs {len(protocols)} protocols")
    for suite, (configuration, protocol) in zip(suites, protocols):
        name = f"{configuration['name']}/{protocol['protocol']}"
        if suite.get("name") != name:
            raise GateError(f"{path}: suite {suite.get('name')!r}, want {name!r}")
        counts(suite, protocol, f"{path} suite {name}")
        cases = suite.findall("testcase")
        ids = [result["id"] for result in protocol["results"]]
        if [case.get("name") for case in cases] != ids:
            raise GateError(f"{path} suite {name}: its cases are not the report's scenarios, in order")
        dispositions = {"pass": [], "fail": ["failure"], "skip": ["skipped"], "error": ["error"]}
        for case, result in zip(cases, protocol["results"]):
            actual = [child.tag for child in case if child.tag in ("failure", "skipped", "error")]
            want = dispositions[result["outcome"]]
            if actual != want:
                raise GateError(f"{path} suite {name} case {result['id']}: outcome elements {actual}, want {want}")


def read_conformance_log(path):
    """Read a runner's -v output: per configuration and protocol, each scenario's mark, status and
    normalized response, the response None where none was printed.

    Returns:
        dict: (configuration, protocol) -> {id: (mark, status, response)}

    Raises:
        GateError: If a response is not JSON or a scenario line comes before any configuration
    """
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.read().split("\n")
    except OSError as e:
        raise GateError(f"{path} cannot be read: {e}") from e
    runs = {}
    configuration = None
    current = {}
    response = None
    collecting = None
    for number, line in enumerate(lines, 1):
        if collecting is not None:
            collecting.append(line)
            if line == LOG_INDENT + "}":
                try:
                    response = json.loads("\n".join(entry[len(LOG_INDENT):] for entry in collecting))
                except ValueError as e:
                    raise GateError(f"{path}:{number}: a response that is not JSON: {e}") from e
                collecting = None
            continue
        if line.startswith("Configuration "):
            configuration = line[len("Configuration "):]
            current = {}
        elif line == LOG_INDENT + "{":
            collecting = [line]
        elif (mark := LOG_MARK.match(line)) is not None:
            if configuration is None:
                raise GateError(f"{path}:{number}: a scenario before any configuration")
            current[mark.group(2)] = (mark.group(1), mark.group(3), response)
            response = None
        elif (summary := LOG_SUMMARY.match(line)) is not None:
            runs[(configuration, summary.group(1))] = current
            current = {}
    return runs


def _sorted_capabilities(rpc, response):
    if rpc == "GetServerInfo" and isinstance(response, dict) and isinstance(response.get("capabilities"), list):
        response = dict(response, capabilities=sorted(response["capabilities"]))
    return response


# The wall times a service measures inside a response, which no two runs share: by RPC, each path to
# one, "*" standing for every entry of a list. Every other response field is compared.
TIMING_FIELDS = {
    "RunSweep": (("rows", "*", "elapsed_micros"),),
    "RunRuns": (("rows", "*", "elapsed_micros"),),
    "RecordRun": (("sweep", "rows", "*", "elapsed_micros"), ("sample", "rows", "*", "elapsed_micros")),
    "CompareResults": (("configurations", "*", "rows", "*", "elapsed_micros"),),
}

# The time a recording was made, which every record it generates states as `runAt = "<UTC, to the
# second>"`, and the hash of the model holding the records, which follows from that text: by RPC, the
# paths to text stating the time, whose time alone is replaced, and to the hash, which is compared as
# present, absent or the scenario model's own. The rest of the text is compared.
RECORDED_TIME = re.compile(r'(runAt = )"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z"')
RECORDED_TIME_FIELDS = {
    "RecordRun": (("source",), ("content",), ("documents", "*", "content")),
}
RECORDED_HASH_FIELDS = {
    "RecordRun": (("model_hash",),),
}
RECORDED_TIME_PLACEHOLDER = '"${run_at}"'
RECORDED_HASH_PLACEHOLDER = "${recorded_model_hash}"
MODEL_HASH_PLACEHOLDER = "${model_hash}"


# The held population an object belongs to, which the service draws at random for every load: compared
# as held (nonzero) or not, under any RPC.
GENERATION_FIELD = "generation"
GENERATION_PLACEHOLDER = "${generation}"


def _without_generation(value):
    if isinstance(value, list):
        return [_without_generation(entry) for entry in value]
    if not isinstance(value, dict):
        return value
    return {
        key: GENERATION_PLACEHOLDER if key == GENERATION_FIELD and entry not in (0, "0") else _without_generation(entry)
        for key, entry in value.items()
    }


def _without_timing(rpc, response):
    response = _without_generation(response)
    for path in TIMING_FIELDS.get(rpc, ()):
        response = _mapped(response, path, None)
    for path in RECORDED_TIME_FIELDS.get(rpc, ()):
        response = _mapped(response, path, _without_recorded_time)
    for path in RECORDED_HASH_FIELDS.get(rpc, ()):
        response = _mapped(response, path, _without_recorded_hash)
    return response


def _without_recorded_time(text):
    return RECORDED_TIME.sub(lambda m: m.group(1) + RECORDED_TIME_PLACEHOLDER, text) if isinstance(text, str) else text


def _without_recorded_hash(value):
    return RECORDED_HASH_PLACEHOLDER if isinstance(value, str) and value not in ("", MODEL_HASH_PLACEHOLDER) else value


def _mapped(value, path, change):
    """value with the entry at path dropped, when change is None, or replaced by change(entry)."""
    head, rest = path[0], path[1:]
    if head == "*":
        return [_mapped(entry, rest, change) for entry in value] if isinstance(value, list) else value
    if not isinstance(value, dict) or head not in value:
        return value
    if not rest:
        if change is None:
            return {key: entry for key, entry in value.items() if key != head}
        return dict(value, **{head: change(value[head])})
    return dict(value, **{head: _mapped(value[head], rest, change)})


def _difference(got, want, path=""):
    """The first path at which two normalized responses differ, or None."""
    if isinstance(got, dict) and isinstance(want, dict):
        for key in sorted(set(got) | set(want)):
            if key not in got or key not in want:
                return f"{path}{key}: only the {'.NET' if key in got else 'reference'} run has it"
            found = _difference(got[key], want[key], f"{path}{key}.")
            if found:
                return found
        return None
    if isinstance(got, list) and isinstance(want, list):
        if len(got) != len(want):
            return f"{path.rstrip('.')}: {len(got)} entries, the reference {len(want)}"
        for i, (g, w) in enumerate(zip(got, want)):
            found = _difference(g, w, f"{path}{i}.")
            if found:
                return found
        return None
    if got != want or type(got) is not type(want):
        return f"{path.rstrip('.')}: {got!r}, the reference {want!r}"
    return None


def conformance_check(report, log, junit, reference_report, reference_log, expected_skips):
    """Compare a .NET conformance run with the reference runner's, scenario by scenario.

    Args:
        report (str): The .NET runner's -report
        log (str): Its -v output
        junit (str): Its -junit
        reference_report (str): The reference runner's -report
        reference_log (str): Its -v output
        expected_skips (str): The .NET client's expected-skips.json

    Returns:
        tuple[int, int]: Results that agree, and reviewed skips excluded

    Raises:
        GateError: Naming every disagreement, if there is any
    """
    ours = check_conformance_report(report)
    check_conformance_junit(junit, ours)
    theirs = check_conformance_report(reference_report)
    our_log = read_conformance_log(log)
    their_log = read_conformance_log(reference_log)
    try:
        with open(expected_skips, encoding="utf-8") as f:
            skips = json.load(f)
    except (OSError, ValueError) as e:
        raise GateError(f"{expected_skips} is not a readable list: {e}") from e
    uncovered = set(skips.get("uncovered_rpcs", []))
    unexpressible = skips.get("unexpressible", {})

    problems = []
    agreed = excluded = 0
    our_configurations = [(c["name"], c.get("unavailable_capabilities", [])) for c in ours["configurations"]]
    their_configurations = [(c["name"], c.get("unavailable_capabilities", [])) for c in theirs["configurations"]]
    if our_configurations != their_configurations:
        raise GateError(f"the runs test configurations {our_configurations} and {their_configurations}")
    for our_configuration, their_configuration in zip(ours["configurations"], theirs["configurations"]):
        name = our_configuration["name"]
        our_protocols = [p["protocol"] for p in our_configuration["protocols"]]
        their_protocols = [p["protocol"] for p in their_configuration["protocols"]]
        if our_protocols != their_protocols:
            problems.append(f"{name}: the runs test protocols {our_protocols} and {their_protocols}")
            continue
        for our_protocol, their_protocol in zip(our_configuration["protocols"], their_configuration["protocols"]):
            where = f"{name} {our_protocol['protocol']}"
            if set(our_protocol["capabilities"]) != set(their_protocol["capabilities"]):
                problems.append(f"{where}: the services advertised different capabilities")
            our_results = {r["id"]: r for r in our_protocol["results"]}
            their_results = {r["id"]: r for r in their_protocol["results"]}
            if list(our_results) != list(their_results):
                problems.append(f"{where}: the runs judged different scenarios")
                continue
            our_responses = our_log.get((name, our_protocol["protocol"]))
            their_responses = their_log.get((name, their_protocol["protocol"]))
            if our_responses is None or their_responses is None:
                problems.append(f"{where}: a log has no run of it")
                continue
            for scenario, our in our_results.items():
                their = their_results[scenario]
                if our["outcome"] == "skip" and (
                    our["rpc"] in uncovered or unexpressible.get(scenario) == our.get("reason")
                ):
                    excluded += 1
                    continue
                if scenario not in our_responses or scenario not in their_responses:
                    problems.append(f"{where}: {scenario}: a log has no line for it")
                    continue
                differences = [
                    f"{field} {our.get(field, default)!r}, the reference {their.get(field, default)!r}"
                    for field, default in (
                        ("outcome", None),
                        ("status", None),
                        ("without_capability", False),
                        ("missing_capabilities", []),
                    )
                    if our.get(field, default) != their.get(field, default)
                ]
                difference = _difference(
                    _without_timing(our["rpc"], _sorted_capabilities(our["rpc"], our_responses[scenario][2])),
                    _without_timing(their["rpc"], _sorted_capabilities(their["rpc"], their_responses[scenario][2])),
                )
                if difference:
                    differences.append(f"response {difference}")
                if differences:
                    problems.append(f"{where}: {scenario}: " + "; ".join(differences))
                else:
                    agreed += 1
    if problems:
        raise GateError("the .NET run disagrees with the reference runner:\n  " + "\n  ".join(problems))
    return agreed, excluded


def _api_baseline(path):
    """Read a public API baseline file.

    Args:
        path (str): A PublicAPI.Shipped.txt or PublicAPI.Unshipped.txt

    Returns:
        tuple[bool, list[str]]: Whether it opens with `#nullable enable`, and its entries in order

    Raises:
        GateError: If it is missing, or holds a directive other than the leading `#nullable enable`
    """
    try:
        with open(path, encoding="utf-8") as f:
            lines = f.read().splitlines()
    except OSError as e:
        raise GateError(f"cannot read {path}: {e}") from e
    nullable = bool(lines) and lines[0] == API_NULLABLE
    entries = [line for line in lines[1 if nullable else 0:] if line.strip()]
    for entry in entries:
        if entry.startswith("#"):
            raise GateError(f"{path}: {entry!r} is a directive the baseline does not place there")
    return nullable, entries


def promote_api(root=None, check=False):
    """Move every project's unshipped public API into its shipped baseline, as a release does.

    Each `PublicAPI.Unshipped.txt` under ROOT/<project> is folded into the `PublicAPI.Shipped.txt`
    beside it: an entry is added, a `*REMOVED*` entry deletes the shipped entry it names, the
    shipped baseline is written in ordinal order, and the unshipped one is left with its header
    alone. Every project is validated before any file is written.

    Args:
        root (str, optional): The directory whose projects are promoted; client/dotnet/src by default
        check (bool): Fail if anything is unshipped, instead of promoting it

    Returns:
        list[tuple[str, int, int]]: Per project, its path from the repository root and the
            entries added to and removed from its shipped baseline

    Raises:
        GateError: If no project has a baseline, the two files of a project disagree on
            `#nullable enable`, an entry is unshipped twice or is already shipped, a removal names
            no shipped entry, or, with check, a project has anything unshipped
    """
    root = API_ROOT if root is None else root
    unshipped_paths = sorted(glob.glob(os.path.join(root, "*", API_UNSHIPPED)))
    if not unshipped_paths:
        raise GateError(f"no project under {root} has a {API_UNSHIPPED}")
    plans, pending = [], []
    for unshipped_path in unshipped_paths:
        directory = os.path.dirname(unshipped_path)
        project = _normalized(os.path.relpath(directory, REPO_ROOT))
        shipped_path = os.path.join(directory, API_SHIPPED)
        shipped_nullable, shipped = _api_baseline(shipped_path)
        unshipped_nullable, unshipped = _api_baseline(unshipped_path)
        if shipped_nullable != unshipped_nullable:
            raise GateError(f"{project}: {API_SHIPPED} and {API_UNSHIPPED} disagree on {API_NULLABLE!r}")
        added = [entry for entry in unshipped if not entry.startswith(API_REMOVED)]
        removed = [entry[len(API_REMOVED):] for entry in unshipped if entry.startswith(API_REMOVED)]
        problems = sorted({entry for entry in added if added.count(entry) > 1})
        problems = [f"{entry!r} is unshipped twice" for entry in problems]
        problems += [f"{entry!r} is unshipped but already shipped" for entry in added if entry in shipped]
        problems += [f"{entry!r} is removed but was never shipped" for entry in removed if entry not in shipped]
        if problems:
            raise GateError(f"{project}:\n  " + "\n  ".join(problems))
        if check:
            if added or removed:
                pending.append(f"{project}: {len(added)} unshipped and {len(removed)} removed entries")
            continue
        result = sorted(set(shipped).difference(removed).union(added))
        header = [API_NULLABLE] if shipped_nullable else []
        plans.append((project, shipped_path, unshipped_path, header, result, len(added), len(removed)))
    if pending:
        raise GateError(
            "the public API is not promoted to shipped:\n  " + "\n  ".join(pending)
            + "\nrun python3 client/dotnet/scripts/dotnet-gates.py promote-api on the release branch"
        )
    if check:
        return [(_normalized(os.path.relpath(os.path.dirname(p), REPO_ROOT)), 0, 0) for p in unshipped_paths]
    for _, shipped_path, unshipped_path, header, result, _, _ in plans:
        with open(shipped_path, "w", encoding="utf-8", newline="\n") as f:
            f.write("\n".join(header + result) + "\n")
        with open(unshipped_path, "w", encoding="utf-8", newline="\n") as f:
            f.write("\n".join(header) + "\n" if header else "")
    return [(project, added, removed) for project, _, _, _, _, added, removed in plans]


def release_asset(system=None, machine=None):
    """Name the sysml-grpc release asset for a platform.

    Args:
        system (str, optional): A platform.system() value; this machine's by default
        machine (str, optional): A platform.machine() value; this machine's by default

    Returns:
        str: The asset, as sysml-grpc-linux-amd64 or sysml-grpc-windows-amd64.exe

    Raises:
        GateError: If no release is built for the platform
    """
    system = platform.system() if system is None else system
    machine = platform.machine() if machine is None else machine
    goos, goarch = RELEASE_SYSTEMS.get(system), RELEASE_MACHINES.get(machine.lower())
    if goos is None or goarch is None:
        raise GateError(f"no sysml-grpc release is built for {system} {machine}")
    return f"sysml-grpc-{goos}-{goarch}" + (".exe" if goos == "windows" else "")


def _sha256(path):
    digest = hashlib.sha256()
    with open(path, "rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            digest.update(block)
    return digest.hexdigest()


def _require_download_scheme(url):
    scheme = urllib.parse.urlsplit(url).scheme
    if scheme not in DOWNLOAD_SCHEMES:
        raise GateError(f"refusing to download {url}: only {', '.join(DOWNLOAD_SCHEMES)} is allowed, not {scheme or 'no scheme'}")


class _UnfollowedRedirects(urllib.request.HTTPRedirectHandler):
    """Leaves a redirect to _fetch as an HTTPError: urllib would read the redirect's whole body before following it."""

    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return None


class _Deadline:
    """The one wall-clock limit of a download: at it, every socket the download opened is shut, whatever it waits in."""

    def __init__(self, seconds):
        self.seconds = seconds
        self.at = time.monotonic() + seconds
        self.expired = False
        self.connections = []
        self.sockets = []
        self.timer = threading.Timer(seconds, self._expire)
        self.timer.daemon = True

    def remaining(self):
        return self.at - time.monotonic()

    def over(self):
        return self.expired or self.remaining() <= 0

    def _expire(self):
        self.expired = True
        for sock in self.sockets + [connection.sock for connection in self.connections]:
            try:
                sock.shutdown(socket.SHUT_RDWR)
            except (OSError, AttributeError):
                pass

    def watch(self, http_class):
        """The connection class, registering each connection before it connects and its socket once it has."""
        deadline = self

        class Watched(http_class):
            def connect(self):
                deadline.connections.append(self)
                http.client.HTTPConnection.connect(self)
                if isinstance(self, http.client.HTTPSConnection):
                    # wrap_socket detaches the plain socket, so the handshake waits on one the deadline can shut.
                    name = self._tunnel_host or self.host
                    self.sock = self._context.wrap_socket(self.sock, server_hostname=name, do_handshake_on_connect=False)
                deadline.sockets.append(self.sock)
                if deadline.over():
                    raise TimeoutError("the download deadline passed")
                if isinstance(self, http.client.HTTPSConnection):
                    self.sock.settimeout(min(DOWNLOAD_TIMEOUT, deadline.remaining()))
                    self.sock.do_handshake()

        return Watched


def _deadline_handler(handler, deadline):
    class Handler(handler):
        def do_open(self, http_class, req, **args):
            return super().do_open(deadline.watch(http_class), req, **args)

    return Handler()


def _open_download(url, opener, deadline):
    """Open a URL, following at most DOWNLOAD_REDIRECTS redirects within DOWNLOAD_SCHEMES and closing each one unread."""
    at = url
    for _ in range(DOWNLOAD_REDIRECTS + 1):
        _require_download_scheme(at)
        if deadline.over():
            raise TimeoutError("the download deadline passed")
        try:
            return opener.open(at, timeout=min(DOWNLOAD_TIMEOUT, deadline.remaining()))
        except urllib.error.HTTPError as e:
            location = e.headers.get("Location") if e.code in (301, 302, 303, 307, 308) else None
            e.close()
            if not location:
                raise
            at = urllib.parse.urljoin(at, location)
    raise GateError(f"cannot download {url}: it redirects more than {DOWNLOAD_REDIRECTS} times")


def _fetch(url, target, opener=None):
    """Download a URL to a path, within DOWNLOAD_SCHEMES and DOWNLOAD_LIMIT bytes.
    DOWNLOAD_DEADLINE seconds bound it from the first connection on; name resolution is outside that deadline."""
    deadline = _Deadline(DOWNLOAD_DEADLINE)
    if opener is None:
        watched = [_deadline_handler(h, deadline) for h in (urllib.request.HTTPHandler, urllib.request.HTTPSHandler)]
        opener = urllib.request.build_opener(_UnfollowedRedirects, *watched)
    late = GateError(f"cannot download {url}: it took longer than the {DOWNLOAD_DEADLINE} seconds allowed")
    written = 0
    deadline.timer.start()
    try:
        with _open_download(url, opener, deadline) as response, open(target, "wb") as f:
            # read1 returns what one read of the socket gave, so a slow drip still reaches the deadline check.
            for block in iter(lambda: response.read1(1 << 16), b""):
                written += len(block)
                if written > DOWNLOAD_LIMIT:
                    raise GateError(f"cannot download {url}: it is larger than the {DOWNLOAD_LIMIT} bytes allowed")
                if deadline.over():
                    raise late
                f.write(block)
        # A socket shut at the deadline reads as an end of the body.
        if deadline.over():
            raise late
    except (OSError, urllib.error.URLError, http.client.HTTPException) as e:
        if deadline.over():
            raise late from e
        raise GateError(f"cannot download {url}: {e}") from e
    finally:
        deadline.timer.cancel()


def adjacent_releases(directory=None, count=ADJACENT_COUNT, digests=None, asset=None, fetch=None):
    """Install the sysml-grpc of the newest pinned releases, each verified against its pin.

    Args:
        directory (str, optional): Where each release's binary is installed, as DIRECTORY/<tag>/<asset>;
            build/adjacent-releases by default
        count (int): How many releases, newest first
        digests (str, optional): A table in the format of client/release-digests.json, which is the default
        asset (str, optional): The asset to install; this platform's by default
        fetch (callable, optional): Downloads a URL to a path, raising GateError when it cannot; over HTTPS by default

    Returns:
        list[tuple[str, str]]: Each release's tag and the path of its binary, newest first

    Raises:
        GateError: If count is not positive, the table cannot be read or pins fewer than count
            releases of the asset, or a download fails or has another digest than the pinned one
    """
    if count < 1:
        raise GateError(f"--count must be at least 1, not {count}")
    directory = ADJACENT_DIRECTORY if directory is None else directory
    digests = RELEASE_DIGESTS if digests is None else digests
    asset = release_asset() if asset is None else asset
    fetch = _fetch if fetch is None else fetch
    try:
        with open(digests, encoding="utf-8") as f:
            table = json.load(f)[RELEASE_REPO]
    except (OSError, ValueError, KeyError) as e:
        raise GateError(f"cannot read the pinned releases of {RELEASE_REPO} from {digests}: {e}") from e
    pinned = {}
    for tag, assets in table.items():
        match = RELEASE_TAG.fullmatch(tag)
        if match and asset in assets:
            pinned[tuple(int(part) for part in match.groups())] = (tag, assets[asset])
    if len(pinned) < count:
        raise GateError(f"{digests} pins {len(pinned)} releases of {asset}, fewer than the {count} asked for")
    installed = []
    for _, (tag, want) in sorted(pinned.items(), reverse=True)[:count]:
        target_dir = os.path.join(directory, tag)
        target = os.path.join(target_dir, asset)
        if not (os.path.isfile(target) and _sha256(target) == want):
            os.makedirs(target_dir, exist_ok=True)
            handle, work = tempfile.mkstemp(dir=target_dir, prefix=asset + ".")
            os.close(handle)
            try:
                fetch(f"{RELEASE_DOWNLOADS}{RELEASE_REPO}/releases/download/{tag}/{asset}", work)
                got = _sha256(work)
                if got != want:
                    raise GateError(f"{tag}/{asset} has sha256 {got}, not the {want} that {digests} pins")
                os.chmod(work, 0o755)
                os.replace(work, target)
            finally:
                if os.path.exists(work):
                    os.remove(work)
        installed.append((tag, target))
    return installed


def read_goldens(manifest=GOLDENS_MANIFEST):
    """The goldens a manifest names: each its sources, namespace and output, repository-relative."""
    try:
        with open(manifest, encoding="utf-8") as f:
            entries = json.load(f)
    except (OSError, ValueError) as e:
        raise GateError(f"cannot read {manifest}: {e}") from e
    if not isinstance(entries, list) or not entries:
        raise GateError(f"{manifest} names no golden")
    goldens_read = []
    for i, entry in enumerate(entries):
        where = f"{manifest}[{i}]"
        if not isinstance(entry, dict) or set(entry) != {"sources", "namespace", "output"}:
            raise GateError(f"{where} is not an object of exactly sources, namespace and output")
        sources, namespace, output = entry["sources"], entry["namespace"], entry["output"]
        if not isinstance(sources, list) or not sources or not all(isinstance(s, str) and s for s in sources):
            raise GateError(f"{where}.sources is not a list of paths")
        if not isinstance(namespace, str) or not namespace or not isinstance(output, str) or not output:
            raise GateError(f"{where} names no namespace or output")
        goldens_read.append((sources, namespace, output))
    return goldens_read


def goldens(dotnet="dotnet", check=False, manifest=GOLDENS_MANIFEST, environ=None):
    """Regenerates, or checks, every golden the manifest names with the built generator."""
    done = []
    for sources, namespace, output in read_goldens(manifest):
        command = [dotnet, "run", "--project", GENERATE_PROJECT, "-c", "Release", "--no-build", "--",
                   *sources, "-o", output, "--namespace", namespace]
        if check:
            command.append("--check")
        try:
            result = subprocess.run(
                command, cwd=REPO_ROOT, env=environ, capture_output=True, text=True, timeout=RUN_TIMEOUT, check=False
            )
        except (OSError, subprocess.TimeoutExpired) as e:
            raise GateError(f"cannot run the generator for {output}: {e}") from e
        if result.returncode != 0:
            raise GateError(
                f"the generator exited {result.returncode} for {output}:\n{(result.stdout + result.stderr).strip()}"
            )
        done.append(output)
    return done


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    commands = parser.add_subparsers(dest="command", required=True)
    cov = commands.add_parser("coverage", help="check a coverage run's Cobertura reports")
    cov.add_argument("results_dir")
    cov.add_argument("--generated", nargs="*", default=[], help="generated file path suffixes the run excludes")
    smp = commands.add_parser("sample", help="run the Vehicle sample against a service the gate starts and a private one")
    smp.add_argument("--dotnet", default="dotnet", help="the dotnet host (default: dotnet on PATH)")
    smp.add_argument("--binary", help=f"the sysml-grpc binary (default: ${BINARY_VARIABLE})")
    mms = commands.add_parser("metamodel-sample", help="run the MetamodelReader sample over the toolkit fixture, without a service")
    mms.add_argument("--dotnet", default="dotnet", help="the dotnet host (default: dotnet on PATH)")
    chk = commands.add_parser("conformance-check", help="compare a .NET conformance run with the reference runner's")
    chk.add_argument("--report", required=True, help="the .NET runner's -report")
    chk.add_argument("--log", required=True, help="the .NET runner's -v output")
    chk.add_argument("--junit", required=True, help="the .NET runner's -junit")
    chk.add_argument("--reference-report", required=True, help="the reference runner's -report")
    chk.add_argument("--reference-log", required=True, help="the reference runner's -v output")
    chk.add_argument("--expected-skips", required=True, help="the .NET client's expected-skips.json")
    api = commands.add_parser("promote-api", help="move the unshipped public API into the shipped baseline")
    api.add_argument("--check", action="store_true", help="fail if anything is unshipped instead of promoting it")
    gld = commands.add_parser("goldens", help="regenerate, or check, the typed-code generator's committed goldens")
    gld.add_argument("--check", action="store_true", help="write nothing; fail unless every golden is current")
    gld.add_argument("--dotnet", default="dotnet", help="the dotnet host (default: dotnet on PATH)")
    adj = commands.add_parser("adjacent-releases", help="install the newest pinned releases' sysml-grpc and print their paths")
    adj.add_argument("--count", type=int, default=ADJACENT_COUNT, help=f"how many releases (default: {ADJACENT_COUNT})")
    adj.add_argument("--directory", default=ADJACENT_DIRECTORY, help="where they are installed (default: build/adjacent-releases)")
    args = parser.parse_args(argv)

    try:
        if args.command == "adjacent-releases":
            print(os.pathsep.join(path for _, path in adjacent_releases(args.directory, args.count)))
        elif args.command == "promote-api":
            for project, added, removed in promote_api(check=args.check):
                print(f"OK {project}: nothing unshipped" if args.check else f"OK {project}: shipped {added} entries, removed {removed}")
        elif args.command == "sample":
            served = sample(args.dotnet, args.binary)
            print(f"OK {served}" if served else f"- no sysml-grpc configured (${BINARY_VARIABLE}); skipped the sample")
        elif args.command == "metamodel-sample":
            lines = metamodel_sample(args.dotnet)
            print(f"OK {lines[0]}")
        elif args.command == "goldens":
            for output in goldens(args.dotnet, args.check):
                print(f"OK {output} {'is current' if args.check else 'regenerated'}")
        elif args.command == "conformance-check":
            agreed, excluded = conformance_check(
                args.report, args.log, args.junit, args.reference_report, args.reference_log, args.expected_skips
            )
            print(f"OK {agreed} results agree with the reference runner; {excluded} reviewed skips excluded")
        else:
            for report, covered, valid in coverage(args.results_dir, args.generated):
                print(f"OK {report}: {covered} of {valid} lines covered")
    except GateError as e:
        print(f"error: {e}", file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    sys.exit(main())
