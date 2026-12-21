function object = heldObject(ref)
%HELDOBJECT Encode an instance id, object path, or object reference.

    if ischar(ref) || (isstring(ref) && isscalar(ref))
        ref = opensysml.objectRef('path', ref);
    elseif isnumeric(ref)
        ref = opensysml.objectRef('id', ref);
    elseif isstruct(ref) && isscalar(ref) && isfield(ref, 'instanceRef')
        ref = opensysml.objectRef('id', ref.instanceRef);
    elseif isstruct(ref) && isscalar(ref) && isfield(ref, 'type_symbol_id')
        ref = opensysml.objectRef('id', ref.id);
    end
    if ~isstruct(ref) || ~isscalar(ref) || ~isfield(ref, 'type') || ~strcmp(ref.type, 'object')
        opensysml.internal.raise('opensysml:argument', 'expected an object id, path, or reference');
    end
    bindings = opensysml.buildDocumentBindings(struct('object', ref));
    object = bindings{1}.values{1}.object;
end
