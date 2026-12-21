function inst = instantiate(model, typeId)
%INSTANTIATE Build an instance and its reachable feature-value graph.

    answer = opensysml.internal.checkError(opensysml.call(model.connection, 'Instantiate', ...
        struct('modelHash', model.hash, 'symbolId', char(typeId))), 'Instantiate');
    inst = opensysml.internal.decodeInstantiation(model.connection, answer, 'Instantiate');
end
