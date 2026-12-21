function sym = getSymbol(model, id, varargin)
%GETSYMBOL The GetSymbol answer for a fully qualified name, as a plain record.
%   The name is resolved from the root namespace the way the notation resolves
%   one: through imports, an alias answered by the element it names, and a
%   member not visible from outside its namespace (private, protected) not found.

    options = opensysml.internal.nameValueOptions(struct('lookup', 'either', ...
        'includeLibraryMembers', false, 'memberOf', '', 'properties', {{}}, ...
        'includeImplied', false, 'allSupertypes', false), varargin, 'getSymbol');
    request = opensysml.internal.lookupKind(model.connection, ...
        struct('modelHash', model.hash, 'symbolId', char(id)), options.lookup);
    request.resolveName = ~strcmp(options.lookup, 'element_id') && ...
        model.connection.hasCapability('symbol_name_resolution');
    capabilities = {};
    if options.includeLibraryMembers
        capabilities{end+1} = 'symbol_members';
        request.includeLibraryMembers = true;
    end
    if ~isempty(options.memberOf)
        capabilities{end+1} = 'symbol_member_direction';
        request.memberOf = char(options.memberOf);
    end
    if ~isempty(options.properties) || options.allSupertypes
        capabilities{end+1} = 'symbol_derived_reads';
        if ischar(options.properties) || isstring(options.properties)
            request.properties = cellstr(options.properties);
        else
            request.properties = options.properties;
        end
        request.allSupertypes = logical(options.allSupertypes);
    end
    if options.includeImplied
        capabilities{end+1} = 'element_properties_implied';
        request.includeImplied = true;
    end
    model.connection.requireAll(capabilities);
    answer = opensysml.internal.checkError(opensysml.call(model.connection, 'GetSymbol', ...
        request, capabilities), 'GetSymbol');
    if isfield(answer, 'symbol')
        sym = answer.symbol;
        sym.excludedDocuments = opensysml.internal.decodeExcludedDocuments(answer);
    else
        sym = answer;
    end
end
