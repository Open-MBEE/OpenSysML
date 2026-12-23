- **.NET in-process execution and diagnostics options.** The .NET in-process engine refuses explicit
  seeds, draw policies, clock steps and lint selections with `Unimplemented`, before sending them,
  unless the module's `GetServerInfo` advertises `run_lint_options`; older modules silently ignore them.
