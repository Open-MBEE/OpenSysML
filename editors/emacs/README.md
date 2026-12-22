# SysML v2 for Emacs (OpenSysML)

Major modes for `.sysml` and `.kerml` files, with highlighting generated from
OpenSysML's lexer, indentation that agrees with the language server's formatter,
clients for `sysml-lsp` through lsp-mode or Eglot, and a buffer showing views of
the model.

| File | What it gives you | Needs |
| --- | --- | --- |
| `sysml-mode.el` | `sysml-mode` and `kerml-mode`: highlighting, indentation, comments, imenu | Emacs 29.1+ |
| `sysml-lsp.el` | Diagnostics, hover, go-to-definition, references, symbols, completion, formatting, rename, quick fixes, semantic tokens | [lsp-mode](https://emacs-lsp.github.io/lsp-mode/) 9.0+ and `sysml-lsp` |
| `sysml-eglot.el` | The same through Eglot, which serves them itself; this file adds the OpenSysML methods the model views use | [Eglot](https://github.com/joaotavora/eglot) 1.20+ (GNU ELPA on Emacs 29 and 30) and `sysml-lsp` |
| `sysml-diagram.el` | `M-x sysml-diagram-show`: a view of the model, redrawn as you type | `sysml-lsp.el` or `sysml-eglot.el`; [Mermaid CLI](https://github.com/mermaid-js/mermaid-cli) for pictures |

The package is installed from this repository. Like the VS Code extension, it is
deliberately not published to MELPA.

## Install

Build the server once (the modes work without it, highlighting only):

```bash
make build-lsp # from the repo root: writes bin/sysml-lsp
```

Then, with `use-package` (adjust the path to your checkout):

```elisp
(use-package sysml-mode
  :load-path "~/src/OpenSysML/editors/emacs"
  :mode (("\\.sysml\\'" . sysml-mode)
         ("\\.kerml\\'" . kerml-mode)))

(use-package sysml-lsp
  :load-path "~/src/OpenSysML/editors/emacs"
  :after lsp-mode
  :demand t
  :hook ((sysml-mode kerml-mode) . lsp-deferred))

(use-package sysml-diagram
  :load-path "~/src/OpenSysML/editors/emacs"
  :bind (:map sysml-base-mode-map ("C-c C-v" . sysml-diagram-show)))
```

With Eglot instead of lsp-mode, replace the `sysml-lsp` block with:

```elisp
(use-package sysml-eglot
  :load-path "~/src/OpenSysML/editors/emacs"
  :after eglot
  :demand t
  :hook ((sysml-mode kerml-mode) . eglot-ensure))
```

If your `use-package` installs packages by default (`use-package-always-ensure`,
or elpaca's `elpaca-use-package-mode`), add `:ensure nil` to each block: they are
loaded from the checkout, not installed.

Without `use-package`:

```elisp
(add-to-list 'load-path "~/src/OpenSysML/editors/emacs")
(require 'sysml-mode)
(require 'sysml-diagram)
(with-eval-after-load 'lsp-mode
  (require 'sysml-lsp))
(add-hook 'sysml-base-mode-hook #'lsp-deferred)
```

or, with Eglot, the last two forms are:

```elisp
(with-eval-after-load 'eglot
  (require 'sysml-eglot))
(add-hook 'sysml-base-mode-hook #'eglot-ensure)
```

The server is found in this order, as the VS Code extension finds it:

1. `sysml-lsp-server-path`, if set;
2. `bin/sysml-lsp` in the project root (a checkout that ran `make build`);
3. `sysml-lsp` on `exec-path`.

Both clients look in that order and pass `sysml-lsp-server-args`.

A checkout's own build is run only with your say. The first time a project holds a
`bin/sysml-lsp` or `bin/sysml` that would be used, Emacs asks whether to run what is
built there, so each checkout is asked about once, whichever client you use. A batch
Emacs, which cannot ask, runs neither, and a checkout reached over TRAMP is asked about
separately, under its remote name.

- **Where answers are kept.** In `sysml-project-builds-file`
  (`sysml-project-builds.eld` in your Emacs directory), a file of its own: your Custom
  file is never written. Saving an answer rereads the file and changes that checkout's
  entry alone, holding a lock file beside it (the same name with `.lock` added) meanwhile,
  so answers another running Emacs saved stay, also when two save at the same moment. A
  lock left by an Emacs that died is taken over after three seconds; an answer that
  cannot be saved holds for the session and is asked again in the next. The file is read
  each time a build is looked for, so an answer given or changed elsewhere holds at once.
- **Deciding yourself.** List a root in `sysml-project-builds` (in your init file or
  through Customize) with `t` or `nil`; it stands before any saved answer, and a root
  matches with or without its trailing slash. To be asked again, delete the checkout's
  entry from the file.
- **After a refusal.** The lookup goes on to `exec-path`, with a message naming the build
  it passed over; when nothing is found there either, the error names that build and
  `sysml-project-builds` rather than telling you to build one.
- **A server you name is yours.** The question is only about a build found by looking
  in the project. `sysml-lsp-server-path`, the `sysml` beside it, and a server entered at
  the prompt of `C-u M-x eglot` are run as named, even when they are a checkout's own
  `bin/` build that you refused or were never asked about.
- **Taking an answer back.** Both clients check again each time they start the server,
  so a restart or reconnect does not run a build you no longer allow.

After rebuilding
the server, `M-x lsp-workspace-restart` picks the new binary up, or
`M-x eglot-reconnect` under Eglot.

Code lenses are lsp-mode's only: Eglot does not show them, and
[`M-x sysml-eglot-run-element`](#code-lenses) runs what a Run or Evaluate lens
would. Under Eglot the server's settings go through Eglot's own
`eglot-workspace-configuration`; see [Settings](#settings).

`M-.` on a standard library name, such as `Integer` after `import ScalarValues::*`,
shows its declaration in a read-only buffer whose text the server serves
(`opensysml/stdlibContent`), under either client. A reference found in the
library is listed and visited the same way.

## Code lenses

A server that offers code lenses (`sysml-lsp` 0.10 and later) shows a reference
count on each definition and **Run**/**Evaluate** on each executable action, state,
calc, constraint and requirement, when `lsp-lens-enable` is on. Both are client
commands, carried out here rather than sent back to the server:

- **N references** lists the references through xref (`consult-xref` if you use
  it).
- **Run X** / **Evaluate X** saves the model buffers and runs the matching
  `sysml -action`/`-state`/`-calc`/`-constraint`/`-requirement` check over every
  workspace folder of the session (the file alone when none holds it), in a
  compilation buffer. Nothing runs while a model buffer is left unsaved. `sysml` is looked for beside the server, then
  in the project's `bin/` if you allowed its build, then on `exec-path`.

Eglot shows no code lenses. `M-x xref-find-references` lists a definition's
references, and `M-x sysml-eglot-run-element` runs or evaluates the element whose
name point is on, the same way: it asks the server for the buffer's Run and
Evaluate lenses, so it offers exactly the elements lsp-mode shows one on. Away
from such a name, or with a prefix argument, it reads the element from the
minibuffer by its qualified name. `sysml` is looked for beside the server, then in
the project's `bin/` if you allowed its build, then on `exec-path`.

With either client, a model opened over TRAMP is run on its own host: the server and
`sysml` are looked for there, `sysml-lsp-server-path` names a file of that host, and
the command is given the host's own file names. They are looked for as `sysml-lsp` and
`sysml` there, without the `.exe` of an Emacs on Windows. With Eglot, `sysml` is looked
for beside a server entered at the `C-u M-x eglot` prompt, which may be a `~/...` or
`~account/...` name of that host.

Bind `sysml-eglot-run-element` if you like:

```elisp
(with-eval-after-load 'sysml-eglot
  (define-key sysml-base-mode-map (kbd "C-c C-r") #'sysml-eglot-run-element))
```

## Highlighting

Every reserved word is highlighted, grouped by what it introduces. Each group has
its own face, inheriting a standard one, so a theme colours it without
configuration and `M-x customize-group RET sysml-faces` recolours one group alone:

| Face | Words |
| --- | --- |
| `sysml-declaration-keyword-face` | `part`, `def`, `action`, `package`, … |
| `sysml-control-keyword-face` | `then`, `accept`, `transition`, `if`, … |
| `sysml-modifier-keyword-face` | `abstract`, `in`, `private`, `ref`, … |
| `sysml-relationship-keyword-face` | `specializes`, `import`, `redefines`, … |
| `sysml-operator-keyword-face` | `and`, `implies`, `istype`, … |
| `sysml-constant-face` | `true`, `false`, `null` |
| `sysml-other-keyword-face` | reserved words outside those groups |
| `sysml-contextual-keyword-face` | words that are syntax in one place only: `chain`, `done`, `var` (KerML), … |
| `sysml-declaration-name-face` | the name after `def`, `package`, `namespace` or `alias` |
| `sysml-type-reference-face` | the type after `:`, `:>`, `:>>` or `::>` |
| `sysml-namespace-face` | `ScalarValues` in `ScalarValues::Real` |
| `sysml-quoted-name-face` | `'left wheel'` |

`//` notes, `//* */` multi-line notes and `/* */` comments are comments; strings
and quoted names are never read as code.

With the server attached, `sysml-lsp` adds its semantic tokens, which colour
names by what they resolve to: a feature's name differently from a definition's.
The server's keyword, comment, string and number tokens are left out, so the
keyword groups above keep their faces. Turn the tokens off with
`(setq sysml-lsp-semantic-tokens nil)`, or under Eglot by adding
`:semanticTokensProvider` to `eglot-ignored-server-capabilities`.

## Indentation

`TAB` and `indent-region` indent as the server's formatter does: one
`sysml-indent-offset` (default 4) per open brace, and one more for a line that
continues the statement above it — a line starting with an infix operator or a
clause keyword such as `subsets`, `from` or `and`, or following one or an open
bracket. The lines continuing a clause whose keyword starts its own line go one
level deeper again, under that keyword. The text of a multi-line comment is left
as written. `M-x lsp-format-buffer` (`M-x eglot-format-buffer`) asks the server to
reformat the whole file with the same rule.

`M-x fill-paragraph` fills the paragraph of the comment at point, or of the comment
on its line, to `fill-column`. In a `/* */` comment or `//* */` note, a paragraph
ends at a blank line, a line holding only its `*` prefix, or a list item (`-`, `+`
or `1.`). Wrapped lines take the `*` prefix of the comment's next line (or the
hanging indent of the list item), and a `/*` or `*/` on a line of its own stays
there. `//` notes are filled as notes, where a list item begins a paragraph too,
and wrapped lines take the note's `//` with a space after it (and the hanging
indent of the list item), aligned under that `//` when code or a `/* */` comment
comes before the note on its line; the notes alone on the lines below such a note
are its paragraph from any of their lines, and a `//` with no text separates
paragraphs there as on a line of its own. Code is never filled or respaced, also
when a prefix argument justifies the comment after it, nor is the body of a `rep`
(or of any `language "..."`), which is text in that language. Justifying a comment
(a prefix argument, or a `default-justification` of `full`, `right` or `center`)
moves only its text: the `//`, `/*` or `*` of each line, the space after it and a
list mark stay where they are, and the last line of a paragraph is not stretched.

On Emacs 31.1 and later, `M-x fill-paragraph` with an active region and
`M-x fill-region` fill each comment paragraph in the region the same way and
leave the code between them unchanged. Earlier versions fill a region as plain
text.

## Model views

`M-x sysml-diagram-show` shows the model in a buffer beside it. It draws the same
renderings the REPL's `%view` prints and the VS Code diagram panel shows:

- **What it shows.** The one view the document declares, or the document itself
  as a model tree. `C-u M-x sysml-diagram-show`, or `v` in the view buffer, picks
  another: a declared view, or the document as any rendering the server lists: a
  tree, interconnection diagram, state machine, action flow, message sequence,
  table or matrix among them. A view whose rendering is not supported
  (`geometry`, `textual`) is listed with the reason and refused.
- **Navigation.** `RET` or a click on an element visits its declaration, with its
  name selected. Moving point in the model highlights the innermost element
  declared around it. A standard library declaration opens read-only, its text
  fetched from the server (`opensysml/stdlibContent`). An element with no
  locatable declaration is not a link.
- **While typing.** The buffer redraws when the server reports the document
  changed, and only while it is visible. A rendering that fails keeps the last
  good one on screen, dimmed, with the error in the header line.
- **Pictures.** `i` draws the view with the Mermaid CLI (`mmdc`, installed with
  `npm install -g @mermaid-js/mermaid-cli`) and shows the SVG, in a graphical
  frame. A table or matrix is not drawn: it is already shown as one.

| Key | Command |
| --- | --- |
| `RET` | Visit the element's declaration |
| `n` / `p` | Next / previous element |
| `v` | Pick another view |
| `t` | Toggle the server's text rendering, its element tree highlighted as SysML |
| `i` | Draw it as a picture with `mmdc` |
| `g` | Render again |
| `q` | Quit the window |

The buffer is read-only: it renders the model, and does not edit it. The command
is refused when the server does not advertise the render methods
([LSP extensions](../../docs/reference/lsp.md)).

## Settings

| Setting | Default | Meaning |
| --- | --- | --- |
| `sysml-indent-offset` | `4` | Columns per nesting level, for indentation and formatting. |
| `sysml-lsp-server-path` | `nil` | Absolute path to `sysml-lsp`; `nil` falls back to the project build, then `exec-path`. |
| `sysml-lsp-server-args` | `nil` | Extra server arguments, e.g. `("-strict")`. |
| `sysml-project-builds` | `nil` | Project roots and whether the `sysml-lsp` and `sysml` in their `bin/` may be run; stands before the saved answers. |
| `sysml-project-builds-file` | `sysml-project-builds.eld` in your Emacs directory | Where the answers to that question are saved. |
| `sysml-lsp-strict-conformance` | `nil` | Report notation only OpenSysML accepts as errors. Takes effect at once, without a restart. |
| `sysml-lsp-semantic-tokens` | `t` | Add the server's semantic tokens to highlighting. |
| `sysml-diagram-mmdc-program` | `"mmdc"` | The Mermaid CLI pictures are drawn with. |
| `sysml-diagram-display-action` | right side window | How the view buffer is displayed. |

The `sysml-lsp-` settings are lsp-mode's. Under Eglot, the server's settings are
set where Eglot keeps every server's, in `eglot-workspace-configuration`, under
`:sysml`. Strict conformance, for every project:

```elisp
(setq-default eglot-workspace-configuration
              '(:sysml (:strictConformance t)))
```

or for one project, in its `.dir-locals.el`:

```elisp
((nil . ((eglot-workspace-configuration . (:sysml (:strictConformance t))))))
```

Eglot sends the value when the server starts. After changing it,
`M-x eglot-signal-didChangeConfiguration` sends it again, and the server
republishes every open document's diagnostics without a restart. Turning the
setting off again takes `:json-false`: Eglot sends `nil` as JSON `null`, which
the server does not read as a boolean. The
server's other settings ([LSP extensions](../../docs/reference/lsp.md)), such as
`:keepLineBreaks` and `:disabledLints`, go beside it under `:sysml`.

## Keyword generation

`sysml-mode-keywords.el` is generated — do not edit it by hand. Its lists come
from `internal/syntax/source.Keywords()` and `lexer.ContextualWords()`, grouped by
`editors/internal/keywords`, the same grouping the VS Code grammars are generated
from, so the two editors cannot disagree:

```bash
make emacs-keywords    # regenerate
go test ./editors/...  # fails if the committed file is stale
```

## Development

```bash
make emacs-compile   # byte-compile and checkdoc, warnings as errors
make emacs-test      # the ERT suites; the live ones need `make build` first
make emacs-test EMACS_CLIENT=eglot   # the same under Eglot
```

Both run under `emacs -Q` with one client, `EMACS_CLIENT` (`lsp-mode` by
default, or `eglot`), installing it into `build/emacs-deps` the first time: lsp-mode
from MELPA, Eglot from GNU ELPA when the one Emacs ships is older than 1.20. Your
own configuration plays no part, and the other client is not on `load-path`. The live suites start
`bin/sysml-lsp`; without it they skip, unless `OPENSYSML_REQUIRE_EMACS_LSP` is
set, as CI sets it. The indentation suite indents the formatter's own fixture,
`internal/syntax/format/testdata/continuation.sysml`, and compares it with the
formatter's golden.
