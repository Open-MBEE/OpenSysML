function step = decodePathStep(raw)
%DECODEPATHSTEP Decode one edge in a held-object traversal.

    step = struct('feature_name', '', 'feature_symbol_id', '', 'index', 0, ...
        'instance_id', opensysml.parseInt64(raw.instanceId));
    if isfield(raw, 'featureName'), step.feature_name = raw.featureName; end
    if isfield(raw, 'featureSymbolId'), step.feature_symbol_id = raw.featureSymbolId; end
    if isfield(raw, 'index'), step.index = double(raw.index); end
end
