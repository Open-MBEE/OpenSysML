function answer = elementProperties(model, element, varargin)
%ELEMENTPROPERTIES Read an element's metamodel properties by specification name.
%   answer = opensysml.elementProperties(model, 'Demo::Pair', 'inheritedFeature', 'isAbstract')
%   answers the KerML/SysML properties named, as the model's api-json export spells
%   them; with no names every property the element form carries. The element is a
%   qualified name, the positional id of an unnamed member ('Owner::@2') or the id an
%   earlier answer carried. The answer has 'element' (id, qualifiedName, metaclass),
%   'properties' (a cell, in the order asked for) and 'byName' (a containers.Map from
%   property name to its record: name, definingClass, many, derived, values, unsupported)
%   and 'excludedDocuments' (a cell of structs with document and error: the documents
%   the model was read without, empty when the whole model was read).
%   Requires the element_properties capability. A trailing struct states options:
%   'lookup', and 'includeImplied' (true reads the model with its implied relationships
%   included as elements, which requires element_properties_implied too).

    if nargin < 2 || isempty(element)
        opensysml.internal.raise('opensysml:argument', 'an element id or qualified name is required');
    end
    options = struct('lookup', 'either', 'includeImplied', false);
    if ~isempty(varargin) && isstruct(varargin{end})
        given = [fieldnames(varargin{end}), struct2cell(varargin{end})]';
        options = opensysml.internal.nameValueOptions(options, given(:)', 'elementProperties');
        varargin(end) = [];
    end
    properties = cell(1, numel(varargin));
    for i = 1:numel(varargin)
        properties{i} = char(varargin{i});
    end
    model.connection.require('element_properties');
    needed = {'element_properties'};
    if ~(islogical(options.includeImplied) && isscalar(options.includeImplied))
        opensysml.internal.raise('opensysml:argument', 'includeImplied is true or false');
    end
    if options.includeImplied
        model.connection.require('element_properties_implied');
        needed{end + 1} = 'element_properties_implied';
    end
    request = opensysml.internal.lookupKind(model.connection, ...
        struct('modelHash', model.hash, 'elementId', char(element)), options.lookup);
    if ~isempty(properties)
        request.properties = properties;
    end
    if options.includeImplied
        request.includeImplied = true;
    end
    raw = opensysml.internal.checkError(opensysml.call(model.connection, ...
        'GetElementProperties', request, needed), 'GetElementProperties');
    answer = opensysml.internal.decodeElementProperties(raw);
end
