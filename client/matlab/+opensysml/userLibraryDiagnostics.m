function diags = userLibraryDiagnostics(conn, varargin)
%USERLIBRARYDIAGNOSTICS Analyze the service's configured user library.

    options = opensysml.internal.nameValueOptions(struct('disableLint', {{}}, ...
        'enableLint', {{}}, 'strictConformance', false), varargin, 'userLibraryDiagnostics');
    capabilities = {'user_library'};
    request = struct('userLibrary', true);
    if options.strictConformance
        capabilities{end+1} = 'strict_conformance';
        request.strictConformance = true;
    end
    diags = opensysml.internal.fetchDiagnostics(conn, request, capabilities, ...
        {'disableLint', options.disableLint, 'enableLint', options.enableLint}, 'userLibraryDiagnostics');
end
