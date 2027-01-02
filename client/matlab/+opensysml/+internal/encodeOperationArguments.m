function arguments = encodeOperationArguments(pairs)
%ENCODEOPERATIONARGUMENTS Encode name-value operation arguments as ElementOperationArguments.
%   A value is an element record (a struct with id), a char (for an element parameter a
%   qualified name or an id), a logical, an integer (int64(1)), a double (a Real), a cell
%   of those for a collection parameter, or [] for none.

    if mod(numel(pairs), 2) ~= 0
        opensysml.internal.raise('opensysml:argument', ...
            'invokeOperation arguments must be name-value pairs');
    end
    arguments = cell(1, numel(pairs) / 2);
    for i = 1:2:numel(pairs)
        name = pairs{i};
        if ~ischar(name) || isempty(strtrim(name))
            opensysml.internal.raise('opensysml:argument', ...
                'invokeOperation argument names must be non-empty character vectors');
        end
        given = pairs{i + 1};
        if ischar(given) || (isstruct(given) && isscalar(given))
            given = {given};
        elseif isempty(given)
            given = {};
        elseif ~iscell(given)
            given = {given};
        end
        values = cell(1, numel(given));
        for j = 1:numel(given)
            values{j} = argumentValue(given{j}, name);
        end
        arguments{(i + 1) / 2} = struct('name', name, 'values', {values});
    end
end

function encoded = argumentValue(value, name)
    if isstruct(value) && isscalar(value) && isfield(value, 'id') && ischar(value.id) && ~isempty(value.id)
        encoded = struct('element', struct('id', value.id));
    elseif ischar(value)
        encoded = struct('stringValue', value);
    elseif islogical(value) && isscalar(value)
        encoded = struct('boolValue', value);
    elseif isinteger(value) && isscalar(value)
        % int64 travels as a decimal string in protobuf JSON.
        encoded = struct('intValue', sprintf('%d', value));
    elseif isfloat(value) && isscalar(value)
        encoded = struct('realValue', double(value));
    else
        opensysml.internal.raise('opensysml:argument', sprintf( ...
            'invokeOperation argument ''%s'' is an element record, a char, a logical, an integer or a double', name));
    end
end
