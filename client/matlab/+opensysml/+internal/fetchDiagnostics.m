function diags = fetchDiagnostics(conn, request, capabilities, args, label)
%FETCHDIAGNOSTICS Send a model or library diagnostic request.

    options = opensysml.internal.nameValueOptions(struct( ...
        'disableLint', {{}}, 'enableLint', {{}}), args, label);
    request.disableLint = codes(options.disableLint, 'disableLint', label);
    request.enableLint = codes(options.enableLint, 'enableLint', label);
    conn.requireAll(capabilities);
    raw = opensysml.internal.checkError(opensysml.call(conn, ...
        'GetDiagnostics', request, capabilities), 'GetDiagnostics');
    diags = {};
    if isfield(raw, 'diagnostics')
        diags = opensysml.internal.decodeDiagnostics(raw.diagnostics);
    end
end

function values = codes(raw, name, label)
    if isempty(raw), values = {};
    elseif ischar(raw), values = {raw};
    elseif iscellstr(raw), values = reshape(raw, 1, []);
    elseif isstring(raw), values = cellstr(reshape(raw, 1, []));
    else
        opensysml.internal.raise('opensysml:argument', sprintf('%s %s must be lint codes', label, name));
    end
end
