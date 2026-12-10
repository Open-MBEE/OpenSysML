function result = importDiagram(model, drawio, varargin)
%IMPORTDIAGRAM Import an edited draw.io file of a view, as sysml -import-diagram does.
%   RESULT = IMPORTDIAGRAM(MODEL, DRAWIO, 'view', NAME, 'inline', true, 'dryRun', true,
%   'acceptDocuments', true) imports the draw.io text DRAWIO, a view the service drew
%   and a user then edited: a moved, resized, rerouted or restyled cell, a note or a
%   picture becomes a layout annotation, and a retyped label renames the element with
%   every reference to it. 'view' names the page by the view it was drawn from (the
%   file's only page when ''), 'inline' writes each annotation beside its element
%   rather than in the view's body, and 'dryRun' reports the edits and the notation
%   they amount to without making a model. 'structure' lets the file author the model
%   as well, as sysml -import-structure does: a shape or line drawn in it is declared
%   and an element whose cells were deleted is deleted, each an edit of kind add,
%   connect or delete; it needs the import_diagram_structure capability. The answer is a struct with view, edits
%   (kind, target, newName, label and cell), unmatched, unknown, deleted, notices,
%   documents (name and content), content and modelHash (the imported model's hash;
%   '' on a dry run). A rename the model refuses is a notice; edits that make the
%   model invalid raise an error and leave the model unchanged.
    options = opensysml.internal.nameValueOptions(struct('view', '', 'inline', false, ...
        'dryRun', false, 'acceptDocuments', false, 'structure', false), varargin, 'importDiagram');
    capabilities = {'import_diagram'};
    if logical(options.structure)
        capabilities{end + 1} = 'import_diagram_structure';
    end
    for c = capabilities
        model.connection.require(c{1});
    end
    request = struct('modelHash', model.hash, 'content', char(drawio), 'view', char(options.view), ...
        'inline', logical(options.inline), 'dryRun', logical(options.dryRun), ...
        'acceptDocuments', logical(options.acceptDocuments), 'structure', logical(options.structure));
    raw = opensysml.internal.checkError(opensysml.call(model.connection, 'ImportDiagram', ...
        request, capabilities), 'ImportDiagram');
    result = struct('view', fieldOr(raw, 'view', ''), 'edits', {{}}, ...
        'unmatched', {names(fieldOr(raw, 'unmatched', {}))}, ...
        'unknown', {names(fieldOr(raw, 'unknown', {}))}, ...
        'deleted', {names(fieldOr(raw, 'deleted', {}))}, ...
        'notices', {names(fieldOr(raw, 'notices', {}))}, 'documents', {{}}, ...
        'content', fieldOr(raw, 'content', ''), 'modelHash', fieldOr(raw, 'modelHash', ''));
    for e = cells(fieldOr(raw, 'edits', {}))
        result.edits{end + 1} = struct('kind', fieldOr(e{1}, 'kind', ''), ...
            'target', fieldOr(e{1}, 'target', ''), 'newName', fieldOr(e{1}, 'newName', ''), ...
            'label', fieldOr(e{1}, 'label', ''), 'cell', fieldOr(e{1}, 'cell', ''));
    end
    for d = cells(fieldOr(raw, 'documents', {}))
        result.documents{end + 1} = struct('name', fieldOr(d{1}, 'name', ''), ...
            'content', fieldOr(d{1}, 'content', ''));
    end
end

function out = names(list)
    % A row of char names: jsondecode gives one string as a char array rather than a cell.
    if ischar(list), out = {list}; else, out = cells(list); end
end

function out = cells(list)
    % A row of cells: jsondecode gives a column (struct array or cell) that a for loop would take whole.
    if iscell(list), out = list; elseif isempty(list), out = {}; else, out = num2cell(list); end
    out = reshape(out, 1, []);
end

function value = fieldOr(s, name, default)
    if isstruct(s) && isfield(s, name), value = s.(name); else, value = default; end
end
