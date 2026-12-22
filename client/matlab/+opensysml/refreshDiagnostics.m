function diags = refreshDiagnostics(model, varargin)
%REFRESHDIAGNOSTICS Ask the service for the model's diagnostics now, under a lint selection.
%   model.diagnostics is what the parse answered under the default selection;
%   refreshDiagnostics(model, 'disableLint', {'undeclared-signal'}) leaves those
%   lints out and 'enableLint' keeps opt-in ones in, as sysml -disable-lint and
%   -enable-lint select them. A code naming no lint is refused naming the
%   lints there are.

    diags = opensysml.internal.fetchDiagnostics(model.connection, ...
        struct('modelHash', model.hash), {}, varargin, 'refreshDiagnostics');
end
