- The in-process engine advertises support for execution seeds, draw policies, clock steps, and lint
  selection via `run_lint_options` in `GetServerInfo.capabilities`. Node, browser, and Rust clients
  fail closed before `GetServerInfo` and refuse these options on modules that do not advertise
  `run_lint_options` (including `<= v0.14.1` and earlier builds), allowing them on modules that do.
