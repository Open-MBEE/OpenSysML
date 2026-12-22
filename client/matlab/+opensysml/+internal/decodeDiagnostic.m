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
    if isfield(raw, 'span')
        if isfield(raw.span, 'file'), d.file = raw.span.file; end
        if isfield(raw.span, 'startLine'), d.line = raw.span.startLine; end
        if isfield(raw.span, 'startCol'), d.col = raw.span.startCol; end
        if isfield(raw.span, 'endLine'), d.endLine = raw.span.endLine; end
        if isfield(raw.span, 'endCol'), d.endCol = raw.span.endCol; end
    end
end
