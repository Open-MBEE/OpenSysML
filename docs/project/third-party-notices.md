# Third-party notices

The landing-page diagrams and the draw.io rendering form use these third-party
packages:

- **@hpcc-js/wasm-graphviz** 1.30.0 — licensed under Apache-2.0. Source:
  https://github.com/hpcc-systems/hpcc-js-wasm. It carries **Graphviz**
  16.1.0 compiled to WebAssembly, licensed under EPL-2.0; source:
  https://gitlab.com/graphviz/graphviz/-/tree/16.1.0. Both are compiled into
  `assets/landing/diagram.js`, where Graphviz lays out and draws the DOT form
  the engine renders of a view. `make docs-landing-assets` rebuilds the
  script from `editors/vscode/src/landing` and the npm release.
- **libavoid-js** 0.4.5 — licensed under LGPL-2.1-or-later. The licence covers
  `internal/ir/view/route/libavoid.wasm`: libavoid compiled to WebAssembly, its
  exception-handling instructions translated to the standard `exnref` form
  by Binaryen's `wasm-opt --translate-to-exnref` and its
  `__throw_exception_with_stack_trace` import replaced by
  `scripts/libavoid-throw.wat`, which `wasm-merge` links in;
  `scripts/build-libavoid-wasm.sh` reproduces it from the npm release. The
  `sysml` command embeds it and runs it with wazero to route the edges of a
  draw.io rendering.

  Copyright:
  - libavoid: Copyright (C) 2004–2015 Monash University; authors Michael
    Wybrow, Tim Dwyer and Vladyslav Hnatiuk. Its geometry code is partly based
    on "Computational Geometry in C" (Second Edition), Copyright (C) 1998
    Joseph O'Rourke.
  - libavoid-js: Vladyslav Hnatiuk.

  Source:
  - libavoid-js 0.4.5:
    https://github.com/Aksem/libavoid-js/tree/v0.4.5 (commit
    `28a6fe20c2f1f809afdbeca8d789e65357614c4f`).
  - libavoid as that release builds it (`ADAPTAGRAMS_VERSION = "1.0.4"` in
    `tools/generate.py`): `cola/libavoid` in
    https://github.com/Aksem/adaptagrams/tree/v1.0.4 (commit
    `dd3236536399e5297b353d02c0b751eeaaf63aee`), a fork of
    https://github.com/mjwybrow/adaptagrams.
    Before compiling, libavoid-js's build (`tools/generate.py` at v0.4.5) adds
    two forward declarations, `class Router;` and
    `struct HyperedgeNewAndDeletedObjectLists;`, to
    `cola/libavoid/hyperedgeimprover.h`; no other libavoid source is changed.

To use modified libavoid sources, build one against the libavoid-js 0.4.5
bindings and translate it the same way: the `sysml` command loads the module
named by the `OPENSYSML_LIBAVOID_WASM` environment variable in place of its
embedded copy, so it routes draw.io renderings without rebuilding the command.
