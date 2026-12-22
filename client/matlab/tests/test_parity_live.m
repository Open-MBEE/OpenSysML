function test_parity_live()
%TEST_PARITY_LIVE Exercise capability-gated symbol, conversion and query options.

    if isempty(getenv('OPENSYSML_SERVICE'))
        fprintf('parity live: skipped (OPENSYSML_SERVICE unset)\n');
        return;
    end
    conn = opensysml.connect();
    model = opensysml.parseSources(conn, { ...
        opensysml.SourceDocument.inline('lib.sysml', 'package Lib { part def Engine; }'), ...
        opensysml.SourceDocument.inline('app.sysml', ['package App { private import Lib::*; ' ...
        'part def Base { attribute speed : ScalarValues::Real; } ' ...
        'part def Derived :> Base; part engine : Engine; }'])});
    assert(model.ok());
    symbol = model.symbol('App::Derived', 'includeLibraryMembers', true, ...
        'properties', {'ownedMember'}, 'allSupertypes', true);
    assert(any(cellfun(@(member) strcmp(member.name, 'speed') && member.inherited, symbol.members)));
    assert(any(cellfun(@(type) strcmp(type.id, 'App::Base'), symbol.allSupertypes)));
    assert_equal(symbol.withheldLibraryMembers, 0, 'library members included');
    assert_equal(symbol.writtenFacts.metaclass, 'PartDefinition', 'written metaclass');
    assert_equal(numel(symbol.properties), 1, 'derived property');
    conversion = model.convert('api-json', 'documents', {'app.sysml'});
    assert(~isempty(strfind(conversion.content, 'App__engine')));
    assert(isempty(strfind(conversion.content, '"@id":"Lib__Engine","@type":"PartDefinition"')));
    [selection, resultView] = model.query('oslc.where=sysml:name="engine"');
    assert_equal(numel(selection.elements), 1, 'OSLC elements');
    if iscell(selection.elements), element = selection.elements{1};
    else, element = selection.elements(1);
    end
    assert_equal(element.id, 'App::engine', 'OSLC result identity');
    assert(~isempty(strfind(resultView, 'expose App::engine;')));
    noMatches = model.query('oslc.where=sysml:name="NoSuchParityTestElement"');
    assert(isstruct(noMatches) && ~isfield(noMatches, 'elements'), ...
        'zero-match OSLC responses omit elements');
    rows = model.runDocumentQuery('', 'inlineQuery', ...
        'Project(Named("App::engine"), ("name"))', 'asView', true);
    assert_equal(numel(rows.rows), 1, 'view query rows');
    assert(~isempty(strfind(rows.resultView, 'expose App::engine;')));
    try
        [~, unused] = model.query('oslc.where=sysml:nme="engine"');
        error('test_parity_live:expectedRefusal', 'the service accepted the invalid query');
    catch e
        assert_equal(e.identifier, 'opensysml:connect:invalidRequest', 'invalid OSLC property');
        info = opensysml.lastError();
        assert(~isempty(strfind(info.details.resultView, 'Outcome::pathError')));
    end
    counts = opensysml.internal.decodeOrderDependence(struct('orderDependent', ...
        opensysml.internal.decodeJson('{"this.level":2}')));
    assert_equal(counts('this.level'), 2, 'order dependency preserves the key');
    diagnostic = opensysml.internal.decodeDiagnostic(struct('code', 'choice-point', ...
        'orderDependent', {{'this.level'}}));
    assert_equal(diagnostic.orderDependent, {'this.level'}, 'diagnostic names affected features');

    partial = opensysml.parseSources(conn, { ...
        opensysml.SourceDocument.inline('a.sysml', ...
            'package A { part x; action def Flow { action w while true { action step; } } }'), ...
        opensysml.SourceDocument.inline('c.sysml', 'package C { part y }')});
    assert(~partial.ok());
    request = struct('modelHash', partial.hash, 'symbolId', 'A::x', 'properties', {{'name'}});
    wire = opensysml.call(conn, 'GetSymbol', request);
    assert(isfield(wire, 'excludedDocuments'), 'the service must report the excluded document');
    read = partial.symbol('A::x', 'properties', {'name'});
    assert_equal(numel(read.properties), 1, 'the valid document is still read');
    assert_equal(numel(read.excludedDocuments), 1, 'one excluded document');
    assert_equal(read.excludedDocuments{1}.document, 'c.sysml', 'excluded document name');
    assert(~isempty(strfind(read.excludedDocuments{1}.error, 'syntax error')));
    id = 'A__Flow__w_loopBody';
    generated = partial.symbol(id);
    assert_equal(generated.excludedDocuments, read.excludedDocuments, 'generated ID uses a derived read');
    viaGet = partial.get(id);
    assert_equal(viaGet.id, id, 'get resolves the generated ID');
    assert_equal(viaGet.excludedDocuments, generated.excludedDocuments, 'get preserves exclusions');
    viaFind = partial.find(id);
    assert_equal(viaFind.id, id, 'find resolves the generated ID');
    assert_equal(viaFind.excludedDocuments, generated.excludedDocuments, 'find preserves exclusions');
    full = model.symbol('App::Derived', 'properties', {'name'});
    assert(isempty(full.excludedDocuments));
end
