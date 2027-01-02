function answer = decodeElementProperties(raw)
%DECODEELEMENTPROPERTIES Decode a GetElementPropertiesResponse answered without error.
%   Each value is an element record (struct with id, qualifiedName, metaclass), a char,
%   a logical, an int64, a double, or the decimal text of a number beyond int64 and
%   double. A field the wire left at its default (false, empty) decodes as that default.
%   excludedDocuments is a cell of structs (document, error): the documents the model
%   was read without, empty when the whole model was read.

    answer = struct();
    answer.element = opensysml.internal.decodeElementRecord(fieldOr(raw, 'element', struct()));
    properties = fieldOr(raw, 'properties', {});
    if isstruct(properties), properties = num2cell(properties(:)'); end
    if ~iscell(properties), properties = {}; end
    answer.properties = cell(1, numel(properties));
    answer.byName = containers.Map('KeyType', 'char', 'ValueType', 'any');
    for i = 1:numel(properties)
        p = properties{i};
        record = struct();
        record.name = char(fieldOr(p, 'name', ''));
        record.definingClass = char(fieldOr(p, 'definingClass', ''));
        record.many = logical(fieldOr(p, 'many', false));
        record.derived = logical(fieldOr(p, 'derived', false));
        record.unsupported = char(fieldOr(p, 'unsupported', ''));
        values = fieldOr(p, 'values', {});
        if isstruct(values), values = num2cell(values(:)'); end
        if ~iscell(values), values = {}; end
        record.values = cell(1, numel(values));
        for j = 1:numel(values)
            record.values{j} = opensysml.internal.decodePropertyValue(values{j});
        end
        answer.properties{i} = record;
        answer.byName(record.name) = record;
    end
    answer.excludedDocuments = opensysml.internal.decodeExcludedDocuments(raw);
end

function value = fieldOr(record, name, default)
    if isstruct(record) && isfield(record, name) && ~isempty(record.(name))
        value = record.(name);
    else
        value = default;
    end
end
