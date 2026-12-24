function test_diagnostic_fixes()
    raw = jsondecode(['{"fixes":[{"title":"Declare a type","preferred":true,"edits":[' ...
        '{"span":{"file":"a.sysml","startLine":2,"startCol":5,"endLine":2,"endCol":5},"newText":" : Vehicle"},' ...
        '{"newText":";"}]},{"title":"Alternative"}]}']);
    d = opensysml.internal.decodeDiagnostic(raw);
    assert(numel(d.fixes) == 2);
    fix = d.fixes{1};
    assert(strcmp(fix.title, 'Declare a type') && fix.preferred);
    assert(numel(fix.edits) == 2);
    edit = fix.edits{1};
    assert(strcmp(edit.span.file, 'a.sysml') && strcmp(edit.newText, ' : Vehicle'));
    assert(isequal([edit.span.startLine, edit.span.startCol, edit.span.endLine, edit.span.endCol], [2, 5, 2, 5]));
    assert(isempty(fix.edits{2}.span) && strcmp(fix.edits{2}.newText, ';'));
    assert(strcmp(d.fixes{2}.title, 'Alternative') && ~d.fixes{2}.preferred && isempty(d.fixes{2}.edits));
    d = opensysml.internal.decodeDiagnostic(struct());
    assert(isequal(d.fixes, {}));
    d = opensysml.internal.decodeDiagnostic(struct('fixes', struct('edits', struct('span', struct()))));
    assert(d.fixes{1}.edits{1}.span.startLine == 0);
    assert(strcmp(d.fixes{1}.edits{1}.newText, ''));
end
