function graph = isGraphLanguage(language)
%ISGRAPHLANGUAGE Whether inline content in this language is a graph of the model.
%   'api-json' and 'ttl' are graphs, which need the parse_graph_formats capability.

    graph = ischar(language) && any(strcmp(language, {'api-json', 'ttl'}));
end
