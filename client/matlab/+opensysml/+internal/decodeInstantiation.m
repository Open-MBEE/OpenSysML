function inst = decodeInstantiation(model, answer, method)
%DECODEINSTANTIATION Decode a root and its reachable objects.

    if ~isfield(answer, 'instance')
        opensysml.internal.raise('opensysml:diagnostics:execution', ...
            [method ' carried no instance']);
    end
    graph = {};
    if isfield(answer, 'instances') && ~isempty(answer.instances), graph = answer.instances; end
    if isstruct(graph), graph = num2cell(graph(:)'); end
    rootKey = sprintf('%d', opensysml.parseInt64(answer.instance.id));
    if ~any(cellfun(@(item) strcmp(sprintf('%d', opensysml.parseInt64(item.id)), rootKey), graph))
        graph{end+1} = answer.instance;
    end
    conn = model.connection;
    [~, instances] = opensysml.internal.decodeInstances(conn, graph, model.hash);
    inst = instances(rootKey);
    inst.instances = instances;
    inst.diagnostics = {};
    if isfield(answer, 'diagnostics')
        inst.diagnostics = opensysml.internal.decodeDiagnostics(answer.diagnostics);
    end
    cutoffCodes = {'graph-object-bound', 'graph-depth-bound', 'graph-recursive-type'};
    inst.cutoffs = inst.diagnostics(cellfun(@(d) any(strcmp(d.code, cutoffCodes)), inst.diagnostics));
    inst.complete = [];
    if ~isempty(inst.cutoffs)
        inst.complete = false;
    elseif conn.hasCapability('graph_cutoff_warnings')
        inst.complete = true;
    end
end
