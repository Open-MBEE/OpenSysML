function counts = decodeOrderDependence(raw)
%DECODEORDERDEPENDENCE Decode exact feature names and conflict counts.

    counts = containers.Map('KeyType', 'char', 'ValueType', 'double');
    if ~isfield(raw, 'orderDependent'), return; end
    [names, values] = opensysml.internal.mapEntries(raw.orderDependent);
    for i = 1:numel(names), counts(names{i}) = double(values{i}); end
end
