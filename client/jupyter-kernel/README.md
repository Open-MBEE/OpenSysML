# jupyter-opensysml-kernel

A [Jupyter](https://jupyter.org) kernel for SysML v2, backed by the
[OpenSysML](https://github.com/Open-MBEE/OpenSysML) REPL. A notebook cell is a
REPL submission: declarations accumulate into one model across cells, a bare
expression is evaluated, and every `%` command of the `sysml` REPL — `%eval`,
`%instantiate`, `%action`, `%render`, `%render-document`, `%load`, … — works as
it does at the prompt. Views render as Mermaid, Graphviz (SVG), Markdown, CSV
and JSON; documents as Markdown and HTML.

## Install

Python 3.10 or later and a Jupyter front end (JupyterLab, Notebook, VS Code,
`nbconvert`, …) are required.

```bash
pip install jupyter-opensysml-kernel
```

The wheel for your platform (Linux x64 and arm64, macOS Intel and Apple
Silicon, Windows x64) bundles the `sysml-jupyter-kernel` binary of the OpenSysML
release this package was built for and registers the `sysml` kernelspec under
the Python environment it is installed into, so that is the whole install:

```bash
jupyter kernelspec list            # shows: sysml  …/share/jupyter/kernels/sysml
jupyter lab                        # pick "SysML v2 (OpenSysML)"
```

Install with the Python that runs your notebook server (or in its environment);
`pip uninstall` removes the kernel and its kernelspec together.

Where no wheel applies, `pip` installs the sdist, which bundles no binary. Then
one more command downloads the release's binary, verifies it against the SHA-256
digest the package ships for that release, and registers the kernelspec with the
binary inside it:

```bash
python -m jupyter_opensysml_kernel install
```

Nothing unverified is installed: a download that does not hash to the pinned
digest is refused, and so is a release the package pins no digest for. The same
command registers the kernel for the user (`--user`) or under another prefix
(`--prefix DIR`, `--system`) when the notebook server does not run in the
environment the package is in, copying the bundled binary when there is one. To
use a kernel built from source (`go build ./cmd/sysml-jupyter-kernel`) or
installed another way, pass it explicitly:

```bash
python -m jupyter_opensysml_kernel install --binary ./sysml-jupyter-kernel
```

`python -m jupyter_opensysml_kernel uninstall` removes a kernelspec `install`
wrote and the binary in it; `jupyter kernelspec remove sysml` does the same.

The conda-forge recipe for this package is kept in the OpenSysML repository
under `packaging/conda`; once it is accepted there,
`conda install -c conda-forge jupyter-opensysml-kernel` installs the kernel and
its kernelspec into the environment directly. Until then, `pip install` inside
the conda environment registers the kernel under that environment's prefix the
same way.

A development snapshot of this package is published every night as
`jupyter-opensysml-kernel==<next release>.dev<yyyymmdd>`, which `pip install`
never picks up on its own; it carries the kernel of the same night's snapshot.

## Support and compatibility

`jupyter-opensysml-kernel` is published as `Development Status :: 5 -
Production/Stable`. What that covers:

- **Python.** 3.10 and later, with `jupyter_client` 7.0 and later.
- **Platforms.** The release wheels bundle the kernel for Linux x64 and arm64,
  macOS Intel and Apple Silicon, and Windows x64; elsewhere the source
  distribution installs the launcher and the kernel is registered with
  `--binary`.
- **Front ends.** Any front end that speaks Jupyter messaging protocol 5.3
  through a kernelspec, which is a statement of protocol interoperability, not
  of each front end's features. The project's CI runs a session through
  `jupyter_client` whenever its Python and kernel job is selected, from a
  wheel installed into a new environment: the `sysml` kernelspec, execution,
  errors, completion and the rich output of `%render`.
- **Rich output.** Every display carries a `text/plain` form beside its rich
  one, so a front end that cannot draw a form still shows it. JupyterLab 4.1
  and later draw Mermaid output; Notebook 7 shows it as its source.
- **Syntax highlighting.** The bundled `jupyterlab-opensysml` extension is
  prebuilt for JupyterLab 4 and Notebook 7. Other front ends run the kernel
  without it.
- **The language.** What a cell accepts is the `sysml` REPL's notation and `%`
  commands of the same release, with the differences a notebook brings:
  `%quit`, for one, does not shut the kernel down, which the front end does.
  The [changelog](https://github.com/Open-MBEE/OpenSysML/blob/main/CHANGELOG.md)
  records changes to them.

Report a problem at
[Open-MBEE/OpenSysML issues](https://github.com/Open-MBEE/OpenSysML/issues).

## Documentation

- [Using SysML in Jupyter](https://runtime.opensysml.org/guide/12-jupyter/) — the guide
  chapter: cells, `%` commands, rich output, interrupts.
- [REPL commands](https://runtime.opensysml.org/reference/repl-commands/) — every `%`
  command the kernel serves.

## Development

```bash
pip install -e '.[dev]'
pytest
mypy jupyter_opensysml_kernel
```

The tests need no network: downloads are served from fixtures, and the wheel
tests build from a staged stand-in binary (`python -m build` is required). The
package's copy of `release-digests.json` is synced from
`client/release-digests.json` by `scripts/sync-release-digests.py`; the release
pipeline stamps the digests of the kernel binaries it built into the copy, then
`scripts/build-jupyter-kernel-dist.sh` builds the sdist and, with each binary
staged under `jupyter_opensysml_kernel/bin/` and
`JUPYTER_OPENSYSML_KERNEL_PLATFORM=<goos>-<goarch>` set, one wheel per platform
(`setup.py` tags the wheel and adds the kernelspec as shared data).

## License

Apache-2.0.
