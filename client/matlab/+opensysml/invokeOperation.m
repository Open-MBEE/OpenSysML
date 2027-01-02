function result = invokeOperation(model, element, operation, varargin)
%INVOKEOPERATION Evaluate a metamodel operation on an element by its specification name.
%   result = opensysml.invokeOperation(model, 'Demo::Pair', 'specializes', 'supertype', 'Demo::Unit')
%   evaluates an operation the KerML or SysML metamodel declares (specializes,
%   allSupertypes, inheritedMemberships, resolve, directionOf, ...) by the body the
%   specification gives it, over the model with its implied relationships included.
%   The element is named as elementProperties names one. The arguments follow as
%   name-value pairs, each name a parameter's specification name and each value an
%   element record an earlier answer carried (a struct with id), a char (for an element
%   parameter a qualified name or an id), a logical, an integer (int64(1)), a double, a
%   cell of those for a collection parameter, or [] for none.
%   The result has 'element' (id, qualifiedName, metaclass), 'name', 'definingClass',
%   'many', 'values' (a cell), 'unsupported' and 'excludedDocuments'. An operation that
%   cannot be answered -- the element's metaclass declares none of that name, the
%   arguments do not fit its parameters, or OpenSysML cannot evaluate it for the element
%   -- says why in 'unsupported' and raises no error.
%   Requires the element_operations capability. A trailing struct after the pairs states
%   options: 'lookup'.

    if nargin < 2 || isempty(element)
        opensysml.internal.raise('opensysml:argument', 'an element id or qualified name is required');
    end
    if nargin < 3 || ~ischar(operation) || isempty(strtrim(operation))
        opensysml.internal.raise('opensysml:argument', 'an operation name is required');
    end
    options = struct('lookup', 'either');
    if mod(numel(varargin), 2) == 1 && isstruct(varargin{end})
        given = [fieldnames(varargin{end}), struct2cell(varargin{end})]';
        options = opensysml.internal.nameValueOptions(options, given(:)', 'invokeOperation');
        varargin(end) = [];
    end
    arguments = opensysml.internal.encodeOperationArguments(varargin);
    model.connection.require('element_operations');
    request = opensysml.internal.lookupKind(model.connection, ...
        struct('modelHash', model.hash, 'elementId', char(element), 'operation', operation), ...
        options.lookup);
    if ~isempty(arguments)
        request.arguments = arguments;
    end
    raw = opensysml.internal.checkError(opensysml.call(model.connection, ...
        'InvokeElementOperation', request, {'element_operations'}), 'InvokeElementOperation');
    result = opensysml.internal.decodeOperationResult(raw);
end
