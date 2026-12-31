"""A platform wheel installed into a new environment: the kernelspec Jupyter finds there, and a
session with the kernel it starts, driven as a front end drives it, through jupyter_client.

The kernel is the one the checkout built (`make build-jupyter-kernel`); without it the test
skips, unless $OPENSYSML_REQUIRE_KERNEL says one is provided."""

import json
import os
import shutil
import subprocess
import venv

import jupyter_client
import pytest
import zmq

from jupyter_opensysml_kernel import binary

from .test_wheel import build, built, copy_source, stage, stage_labextension

REQUIRE_ENV = "OPENSYSML_REQUIRE_KERNEL"
REPO = os.path.dirname(os.path.dirname(os.path.dirname(os.path.dirname(os.path.abspath(__file__)))))

MODEL = """private import ScalarValues::*;
private import Views::*;
package Vehicles {
  part def Vehicle { attribute mass : Real default = 1500.5; }
  part sedan : Vehicle { attribute :>> mass = 1800.0; }
}
view def Table { render asElementTable; }
view parts : Table { expose Vehicles::*; }
view def Inter { render asInterconnectionDiagram; }
view diag : Inter { expose Vehicles::*; }
"""

CELLS = {
    "model": MODEL,
    "value": "Vehicles::sedan.mass",
    "table": "%render parts markdown",
    "diagram": "%render diag mermaid",
    "broken": "part x : Missing;",
}
COMPLETED = "part v : Vehicles::"

# Run by the new environment's interpreter: what it reports is what a front end there would see.
DRIVER = r"""
import json, sys

import jupyter_opensysml_kernel
from jupyter_client.kernelspec import KernelSpecManager
from jupyter_client.manager import KernelManager

cells, completed = json.load(sys.stdin)
spec = KernelSpecManager().get_kernel_spec("sysml")
report = {
    "package": jupyter_opensysml_kernel.__file__,
    "spec": {"dir": spec.resource_dir, "argv": spec.argv, "language": spec.language, "name": spec.display_name},
    "cells": {},
}
manager = KernelManager(kernel_name="sysml")
manager.start_kernel()
client = manager.client()
client.start_channels()
try:
    client.wait_for_ready(timeout=120)
    client.kernel_info()
    report["info"] = client.get_shell_msg(timeout=60)["content"]
    for name, code in cells.items():
        sent = client.execute(code)
        outputs = []
        while True:
            message = client.get_iopub_msg(timeout=120)
            if message["parent_header"].get("msg_id") != sent:
                continue
            kind, content = message["msg_type"], message["content"]
            if kind == "status" and content["execution_state"] == "idle":
                break
            if kind in ("stream", "error", "execute_result", "display_data"):
                outputs.append({"type": kind, **content})
        reply = client.get_shell_msg(timeout=60)["content"]
        report["cells"][name] = {"status": reply["status"], "outputs": outputs}
    client.complete(completed, len(completed))
    report["matches"] = client.get_shell_msg(timeout=60)["content"]["matches"]
finally:
    client.stop_channels()
    manager.shutdown_kernel(now=True)
json.dump(report, sys.stdout)
"""


@pytest.fixture(scope="module")
def kernel():
    """The kernel the checkout built for this machine."""
    path = os.path.join(REPO, "bin", binary.binary_name())
    if not os.path.isfile(path):
        message = f"no kernel at {path}: `make build-jupyter-kernel` builds one"
        if os.environ.get(REQUIRE_ENV):
            pytest.fail(f"${REQUIRE_ENV} is set, but there is {message}")
        pytest.skip(message)
    return path


@pytest.fixture
def session(kernel, tmp_path):
    """What the driver reports from a new environment holding only the wheel and its dependency."""
    source_tree = copy_source(tmp_path)
    stage_labextension(source_tree)
    goos, goarch = binary.detect_platform()
    staged = stage(source_tree, goos)
    shutil.copyfile(kernel, staged)
    result = build(source_tree, "wheel", f"{goos}-{goarch}")
    assert result.returncode == 0, result.output
    wheel = built(source_tree, ".whl")

    # jupyter_client, the wheel's one dependency, is read from the environment the tests run
    # in, so nothing is fetched; the package and its kernelspec come from the wheel alone.
    prefix = tmp_path / "fresh"
    venv.create(prefix, with_pip=True)
    scripts = prefix / ("Scripts" if os.name == "nt" else "bin")
    python = str(scripts / ("python.exe" if os.name == "nt" else "python"))
    home = tmp_path / "home"
    home.mkdir()
    env = {k: v for k, v in os.environ.items() if not k.startswith(("JUPYTER_", "PYTHON", "PIP_", "CONDA_"))}
    env.update(
        PATH=str(scripts) + os.pathsep + env.get("PATH", ""),
        HOME=str(home),
        USERPROFILE=str(home),
        JUPYTER_DATA_DIR=str(tmp_path / "user-data"),
        JUPYTER_RUNTIME_DIR=str(tmp_path / "runtime"),
        JUPYTER_CONFIG_DIR=str(tmp_path / "config"),
    )
    site_packages = subprocess.run(
        [python, "-c", "import sysconfig; print(sysconfig.get_path('purelib'))"],
        env=env,
        capture_output=True,
        text=True,
        check=True,
    ).stdout.strip()
    with open(os.path.join(site_packages, "dependencies.pth"), "w", encoding="utf-8") as pth:
        pth.write("\n".join(sorted({os.path.dirname(os.path.dirname(m.__file__)) for m in (jupyter_client, zmq)})) + "\n")
    installed = subprocess.run(
        [python, "-m", "pip", "install", "--no-index", "--no-deps", "--disable-pip-version-check", str(wheel)],
        env=env,
        capture_output=True,
        text=True,
        check=False,
    )
    assert installed.returncode == 0, installed.stdout + installed.stderr
    driven = subprocess.run(
        [python, "-c", DRIVER],
        input=json.dumps([CELLS, COMPLETED]),
        env=env,
        cwd=home,
        capture_output=True,
        text=True,
        timeout=600,
        check=False,
    )
    assert driven.returncode == 0, driven.stdout + driven.stderr
    report = json.loads(driven.stdout)
    report["prefix"] = os.path.realpath(prefix)
    return report


def displayed(cell):
    """The MIME bundles a cell showed."""
    return [o["data"] for o in cell["outputs"] if o["type"] in ("execute_result", "display_data")]


def test_a_fresh_install_registers_the_kernel_and_runs_a_session(session):
    prefix = session["prefix"]
    assert os.path.realpath(session["package"]).startswith(prefix + os.sep), "the wheel's package was not the one imported"

    spec = session["spec"]
    assert os.path.realpath(spec["dir"]) == os.path.join(prefix, "share", "jupyter", "kernels", "sysml")
    assert spec["argv"] == ["python", "-m", "jupyter_opensysml_kernel", "-connection-file", "{connection_file}"]
    assert (spec["language"], spec["name"]) == ("sysml", "SysML v2 (OpenSysML)")

    info = session["info"]
    assert info["implementation"] == "sysml-jupyter-kernel"
    assert info["language_info"]["name"] == "sysml"
    assert info["language_info"]["file_extension"] == ".sysml"

    cells = session["cells"]
    assert {name: cell["status"] for name, cell in cells.items()} == {
        "model": "ok",
        "value": "ok",
        "table": "ok",
        "diagram": "ok",
        "broken": "error",
    }
    (value,) = displayed(cells["value"])
    assert "1800.0" in value["text/plain"]

    (table,) = displayed(cells["table"])
    assert "| Element |" in table["text/markdown"]
    assert table["text/plain"], "a front end that renders no Markdown has nothing to show"
    (diagram,) = displayed(cells["diagram"])
    assert "flowchart" in diagram["text/vnd.mermaid"]
    assert diagram["text/plain"]

    (error,) = [o for o in cells["broken"]["outputs"] if o["type"] == "error"]
    assert "Missing" in error["evalue"]
    assert error["traceback"]

    assert session["matches"] == ["Vehicles::Vehicle", "Vehicles::sedan"]
