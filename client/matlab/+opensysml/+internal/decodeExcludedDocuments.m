function values = decodeExcludedDocuments(raw)
%DECODEEXCLUDEDDOCUMENTS Decode each omitted document and its reason.

    values = {};
    if ~isfield(raw, 'excludedDocuments'), return; end
    excluded = raw.excludedDocuments;
    if isstruct(excluded), excluded = num2cell(excluded); end
    if ~iscell(excluded), return; end
    values = cell(1, numel(excluded));
    for i = 1:numel(excluded)
        item = excluded{i};
        values{i} = struct('document', '', 'error', '');
        if isfield(item, 'document'), values{i}.document = char(item.document); end
        if isfield(item, 'error'), values{i}.error = char(item.error); end
    end
end
