"""The sysml-wasm module the in-process engine tests run, and what its absence means.

A developer without Go or Wasmtime skips them. CI provides both, so there
``$OPENSYSML_REQUIRE_WASM`` turns the skip into a failure, as for the Node
client's tests of the same module.
"""

import os
import shutil
import subprocess

import pytest

from opensysml.wasm import WASM_ENV

#: Set where the module and Wasmtime are provided, so their absence fails instead of skipping.
REQUIRE_WASM_ENV = "OPENSYSML_REQUIRE_WASM"

_PACKAGE_ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
_REPO_ROOT = os.path.dirname(os.path.dirname(_PACKAGE_ROOT))


def skip_or_fail_without_wasm(reason):
    """Skip for a developer without the module or Wasmtime; fail where they were promised."""
    if os.environ.get(REQUIRE_WASM_ENV, "").strip().lower() not in ("", "0", "false", "no"):
        pytest.fail(f"${REQUIRE_WASM_ENV} is set, so the in-process engine must run, but {reason}")
    pytest.skip(reason)


def wasm_module():
    """Path of a wasip1 sysml-wasm build: the one $OPENSYSML_WASM_WASIP1 names, or one built once.

    Returns:
        str: The module
    """
    named = os.environ.get(WASM_ENV)
    if named:
        if not os.path.isfile(named):
            pytest.fail(f"${WASM_ENV} names {named}, which does not exist")
        return named
    output = os.path.join(_PACKAGE_ROOT, "build", "wasm", "sysml-wasm.wasm")
    if os.path.isfile(output):
        return output
    go = shutil.which("go")
    if go is None:
        skip_or_fail_without_wasm(
            f"Go is unavailable to build sysml-wasm, and ${WASM_ENV} names no build")
    os.makedirs(os.path.dirname(output), exist_ok=True)
    staged = f"{output}.{os.getpid()}.stage"
    try:
        subprocess.run(
            [go, "build", "-trimpath", "-ldflags=-s -w", "-o", staged, "./cmd/sysml-wasm"],
            cwd=_REPO_ROOT, env={**os.environ, "GOOS": "wasip1", "GOARCH": "wasm"},
            check=True,
        )
        os.replace(staged, output)
    finally:
        if os.path.exists(staged):
            os.unlink(staged)
    return output


def require_wasmtime():
    """Wasmtime, or a skip (a failure where it was promised) without it."""
    try:
        import wasmtime
    except ImportError:
        skip_or_fail_without_wasm("Wasmtime is not installed (pip install 'opensysml[wasm]')")
    return wasmtime
