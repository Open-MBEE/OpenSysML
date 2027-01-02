function value = decodePropertyValue(raw)
%DECODEPROPERTYVALUE Decode one ElementPropertyValue.
%   The value is an element record (struct with id, qualifiedName, metaclass), a char,
%   a logical, an int64, a double, or the decimal text of a number beyond int64 and double.

    if isfield(raw, 'element')
        value = opensysml.internal.decodeElementRecord(raw.element);
    elseif isfield(raw, 'stringValue')
        value = char(raw.stringValue);
    elseif isfield(raw, 'boolValue')
        value = logical(raw.boolValue);
    elseif isfield(raw, 'intValue')
        value = opensysml.parseInt64(valueText(raw.intValue));
    elseif isfield(raw, 'realValue')
        value = double(raw.realValue);
    elseif isfield(raw, 'number')
        value = char(raw.number);
    else
        opensysml.internal.raise('opensysml:transport', ...
            'an ElementPropertyValue carries no value', {}, struct());
    end
end

function text = valueText(value)
    if ischar(value)
        text = value;
    else
        text = sprintf('%d', value);
    end
end
