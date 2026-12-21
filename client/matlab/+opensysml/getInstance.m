function inst = getInstance(model, ref)
%GETINSTANCE Fetch a held object and its reachable graph without instantiating.

    model.connection.require('instance_fetch');
    request = struct('modelHash', model.hash, 'object', opensysml.internal.heldObject(ref));
    answer = opensysml.internal.checkError(opensysml.call(model.connection, 'GetInstance', ...
        request, {'instance_fetch'}), 'GetInstance');
    inst = opensysml.internal.decodeInstantiation(model.connection, answer, 'GetInstance');
end
