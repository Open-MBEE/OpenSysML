function object = heldObject(model, ref)
%HELDOBJECT Encode an instance id, object path, or object reference.

    generation = int64(0);
    if ischar(ref) || (isstring(ref) && isscalar(ref))
        ref = opensysml.objectRef('path', ref);
    elseif isnumeric(ref)
        ref = opensysml.objectRef('id', ref);
    elseif isstruct(ref) && isscalar(ref) && isfield(ref, 'instanceRef')
        ref = opensysml.objectRef('id', ref.instanceRef);
    elseif isstruct(ref) && isscalar(ref) && isfield(ref, 'type_symbol_id')
        if ~isfield(ref, 'held_population') || isempty(ref.held_population)
            opensysml.internal.raise('opensysml:argument', ...
                'the decoded instance is not a confirmed held object; use an instance from instantiate or getInstance');
        end
        population = struct('modelHash', model.hash, 'endpoint', model.connection.base);
        if ~isequal(ref.held_population, population)
            opensysml.internal.raise('opensysml:argument', ...
                'the decoded instance is not held by this model on this service');
        end
        if isfield(ref, 'generation'), generation = int64(ref.generation); end
        ref = opensysml.objectRef('id', ref.id);
    end
    if ~isstruct(ref) || ~isscalar(ref) || ~isfield(ref, 'type') || ~strcmp(ref.type, 'object')
        opensysml.internal.raise('opensysml:argument', 'expected an object id, path, or reference');
    end
    bindings = opensysml.buildDocumentBindings(struct('object', ref));
    object = bindings{1}.values{1}.object;
    % The service refuses the reference once the population that answered it is gone.
    if generation ~= 0
        object.generation = sprintf('%d', generation);
    end
end
