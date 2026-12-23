function result = instancePaths(model, ref)
%INSTANCEPATHS List root-relative paths to a held object in traversal order.

    model.connection.require('instance_paths');
    request = struct('modelHash', model.hash, 'object', opensysml.internal.heldObject(model, ref));
    raw = opensysml.internal.checkError(opensysml.call(model.connection, 'InstancePaths', ...
        request, {'instance_paths'}), 'InstancePaths');
    paths = mapRepeated(raw, 'paths', @decodePath);
    generation = int64(0);
    if isfield(raw, 'generation'), generation = opensysml.parseInt64(raw.generation); end
    result = struct('paths', {paths}, 'truncated', isfield(raw, 'truncated') && raw.truncated, ...
        'generation', generation);
end

function path = decodePath(raw)
    root = raw.root;
    path = struct('root_instance_id', opensysml.parseInt64(root.instanceId), ...
        'root_symbol_id', textField(root, 'symbolId'), 'path', textField(raw, 'path'), ...
        'steps', {mapRepeated(raw, 'steps', @opensysml.internal.decodePathStep)});
end

function text = textField(raw, name)
    text = '';
    if isfield(raw, name), text = raw.(name); end
end

function values = mapRepeated(raw, name, decode)
    values = {};
    if ~isfield(raw, name) || isempty(raw.(name)), return; end
    items = raw.(name);
    if isstruct(items), items = num2cell(items); end
    values = cellfun(decode, items(:)', 'UniformOutput', false);
end
