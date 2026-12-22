function d = decodeDiagnostic(raw)
%DECODEDIAGNOSTIC One wire Diagnostic as a flat struct.

    d.severity = ''; d.message = ''; d.file = '';
    d.line = 0; d.col = 0; d.endLine = 0; d.endCol = 0; d.code = '';
    if isfield(raw, 'severity'), d.severity = raw.severity; end
    if isfield(raw, 'message'), d.message = raw.message; end
    if isfield(raw, 'code'), d.code = raw.code; end
    d.orderDependent = {};
    if isfield(raw, 'orderDependent'), d.orderDependent = cellstr(raw.orderDependent); end
    d.independent = isfield(raw, 'independent') && raw.independent;
    d.fixes = {};
    if isfield(raw, 'fixes'), d.fixes = decodeList(raw.fixes, @decodeFix); end
    if isfield(raw, 'span')
        if isfield(raw.span, 'file'), d.file = raw.span.file; end
        if isfield(raw.span, 'startLine'), d.line = raw.span.startLine; end
        if isfield(raw.span, 'startCol'), d.col = raw.span.startCol; end
        if isfield(raw.span, 'endLine'), d.endLine = raw.span.endLine; end
        if isfield(raw.span, 'endCol'), d.endCol = raw.span.endCol; end
    end
end

function fix = decodeFix(raw)
    fix.title = '';
    if isfield(raw, 'title'), fix.title = raw.title; end
    fix.preferred = isfield(raw, 'preferred') && raw.preferred;
    fix.edits = {};
    if isfield(raw, 'edits'), fix.edits = decodeList(raw.edits, @decodeEdit); end
end

function edit = decodeEdit(raw)
    edit.span = [];
    if isfield(raw, 'span') && isstruct(raw.span)
        edit.span = struct('file', '', 'startLine', 0, 'startCol', 0, 'endLine', 0, 'endCol', 0);
        fields = fieldnames(edit.span);
        for i = 1:numel(fields)
            name = fields{i};
            if isfield(raw.span, name), edit.span.(name) = raw.span.(name); end
        end
    end
    edit.newText = '';
    if isfield(raw, 'newText'), edit.newText = raw.newText; end
end

function values = decodeList(raw, decode)
    if isempty(raw), values = {};
    elseif iscell(raw), values = cellfun(decode, raw(:)', 'UniformOutput', false);
    elseif isstruct(raw), values = arrayfun(decode, raw(:)', 'UniformOutput', false);
    else, values = {};
    end
end
