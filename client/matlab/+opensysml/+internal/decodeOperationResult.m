function result = decodeOperationResult(raw)
%DECODEOPERATIONRESULT Decode an InvokeElementOperationResponse answered without error.
%   The result has element (id, qualifiedName, metaclass), name, definingClass, many,
%   values (a cell, each as decodePropertyValue decodes it), unsupported and
%   excludedDocuments. A field the wire left at its default decodes as that default.

    result = struct();
    result.element = opensysml.internal.decodeElementRecord(fieldOr(raw, 'element', struct()));
    answered = fieldOr(raw, 'result', struct());
    result.name = char(fieldOr(answered, 'name', ''));
    result.definingClass = char(fieldOr(answered, 'definingClass', ''));
    result.many = logical(fieldOr(answered, 'many', false));
    values = fieldOr(answered, 'values', {});
    if isstruct(values), values = num2cell(values(:)'); end
    if ~iscell(values), values = {}; end
    result.values = cell(1, numel(values));
    for i = 1:numel(values)
        result.values{i} = opensysml.internal.decodePropertyValue(values{i});
    end
    result.unsupported = char(fieldOr(answered, 'unsupported', ''));
    result.excludedDocuments = opensysml.internal.decodeExcludedDocuments(raw);
end

function value = fieldOr(record, name, default)
    if isstruct(record) && isfield(record, name) && ~isempty(record.(name))
        value = record.(name);
    else
        value = default;
    end
end
