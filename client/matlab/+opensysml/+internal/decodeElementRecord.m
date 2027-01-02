function record = decodeElementRecord(raw)
%DECODEELEMENTRECORD Decode an ElementRef as a struct with id, qualifiedName and metaclass.
%   A field the wire left empty decodes as ''.

    record = struct('id', char(fieldOr(raw, 'id', '')), ...
        'qualifiedName', char(fieldOr(raw, 'qualifiedName', '')), ...
        'metaclass', char(fieldOr(raw, 'metaclass', '')));
end

function value = fieldOr(record, name, default)
    if isstruct(record) && isfield(record, name) && ~isempty(record.(name))
        value = record.(name);
    else
        value = default;
    end
end
