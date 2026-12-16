function graph = isGraphPath(path)
%ISGRAPHPATH Whether the service reads the file at this path as a Turtle graph.
%   A .ttl or .turtle path needs the parse_graph_formats capability; a .json path is a
%   graph every service reads.

    [~, ~, ext] = fileparts(char(path));
    graph = any(strcmp(lower(ext), {'.ttl', '.turtle'}));
end
