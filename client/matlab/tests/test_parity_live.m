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
end
