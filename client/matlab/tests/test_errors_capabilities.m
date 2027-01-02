function test_errors_capabilities()
%TEST_ERRORS_CAPABILITIES Check typed errors and service capability handling.

    caps = opensysml.capabilities();
    assert_equal(caps.parseSources, 'parse_sources', 'parseSources capability');
    assert_equal(caps.verificationQuestions, 'verification_questions', 'question capability');
    assert_equal(caps.undeterminedValue, 'undetermined_value', 'undetermined capability');
    assert_equal(caps.coordinateFrameValues, 'coordinate_frame_values', 'coordinate frame capability');
    assert_equal(caps.convertCompact, 'convert_compact', 'compact convert capability');
    assert_equal(caps.convertCheckDiagnostics, 'convert_check_diagnostics', 'check diagnostics capability');
    assert_equal(caps.parseSourcesAffected, 'parse_sources_affected', 'affected documents capability');
    assert_equal(caps.parseSourcesKeep, 'parse_sources_keep', 'non-keeping parse capability');
    assert_equal(caps.parseGraphFormats, 'parse_graph_formats', 'graph formats capability');
    assert_equal(numel(fieldnames(caps)) >= 50, true, 'exhaustive capability list');

    conn = opensysml.external('127.0.0.1:1');
    conn.primeServerInfo(struct('version', 'v1', ...
        'capabilities', {{'query', 'parse_sources'}}));
    assert_equal(conn.hasCapability('query'), true, 'reported capability');
    assert_equal(conn.hasCapability('convert'), false, 'absent capability');
    text = conn.describe();
    assert_equal(~isempty(strfind(text, '127.0.0.1:1 (version v1, capabilities: parse_sources, query)')), ...
        true, 'sorted service description');

    graphless = opensysml.external('127.0.0.1:1');
    graphless.primeServerInfo(struct('version', 'v1', ...
        'capabilities', {{'parse_sources', 'inline_language'}}));
    graphs = { ...
        @() opensysml.parseSource(graphless, '[]', 'language', 'api-json'), ...
        @() opensysml.parseSource(graphless, '', 'language', 'ttl'), ...
        @() opensysml.parseFile(graphless, 'model.ttl'), ...
        @() opensysml.parseFile(graphless, 'MODEL.Turtle'), ...
        @() opensysml.parseSources(graphless, {'lib.sysml', 'model.ttl'}), ...
        @() opensysml.parseSources(graphless, ...
            {opensysml.SourceDocument.inline('lib', '[]', 'api-json')})};
    for i = 1:numel(graphs)
        expect_error(graphs{i}, 'opensysml:missingCapability');
        err = opensysml.lastError();
        assert_equal(err.details.capability, 'parse_graph_formats', ...
            sprintf('graph input %d needs parse_graph_formats', i));
    end
    assert_equal(opensysml.internal.isGraphPath('model.json'), false, ...
        'a .json path needs no capability');

    expect_error(@() conn.require('convert'), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.identifier, 'opensysml:missingCapability', 'lastError identifier');
    assert_equal(err.details.capability, 'convert', 'lastError capability');
    assert_equal(err.details.service, text, 'lastError service');
    assert_equal(~isempty(strfind(err.message, 'GetServerInfo reports ''convert''')), ...
        true, 'missing capability remedy');
    expect_error(@() opensysml.listEngines(conn), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'engines', 'RPC capability gate');
    assert_equal(caps.elementProperties, 'element_properties', 'elementProperties capability');
    queryOnly = opensysml.Model(conn, 'offline-hash', {}, {}, {}, '', {});
    expect_error(@() queryOnly.getInstance(int64(1)), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'instance_fetch', 'fetch capability gate');
    expect_error(@() queryOnly.instancePaths(int64(1)), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'instance_paths', 'paths capability gate');
    expect_error(@() opensysml.userLibraryDiagnostics(conn), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'user_library', 'user library capability gate');
    expect_error(@() queryOnly.elementProperties('Demo::Pair', 'inheritedFeature'), ...
        'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'element_properties', 'elementProperties capability gate');
    expect_error(@() opensysml.elementProperties(queryOnly, ''), 'opensysml:argument');
    assert_equal(caps.elementOperations, 'element_operations', 'elementOperations capability');
    expect_error(@() queryOnly.invokeOperation('Demo::Pair', 'allSupertypes'), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'element_operations', 'invokeOperation capability gate');
    expect_error(@() opensysml.invokeOperation(queryOnly, '', 'allSupertypes'), 'opensysml:argument');
    expect_error(@() opensysml.invokeOperation(queryOnly, 'Demo::Pair', ''), 'opensysml:argument');
    expect_error(@() opensysml.invokeOperation(queryOnly, 'Demo::Pair', 'specializes', 'supertype'), 'opensysml:argument');
    expect_error(@() opensysml.invokeOperation(queryOnly, 'Demo::Pair', 'specializes', 'supertype', @sin), 'opensysml:argument');
    expect_error(@() opensysml.invokeOperation(queryOnly, 'Demo::Pair', 'specializes', '', 'Demo::Unit'), 'opensysml:argument');
    assert_equal(caps.elementPropertiesImplied, 'element_properties_implied', 'implied relationships capability');
    written = opensysml.external('127.0.0.1:1');
    written.primeServerInfo(struct('version', 'v1', 'capabilities', {{'element_properties'}}));
    writtenOnly = opensysml.Model(written, 'offline-hash', {}, {}, {}, '', {});
    expect_error(@() writtenOnly.elementProperties('Demo::Pair', struct('includeImplied', true)), ...
        'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'element_properties_implied', 'implied relationships capability gate');
    expect_error(@() writtenOnly.elementProperties('Demo::Pair', struct('includeImplied', 'yes')), ...
        'opensysml:argument');
    assert_equal(caps.unitSystem, 'unit_system', 'unit system capability');
    unitless = opensysml.external('127.0.0.1:1');
    unitless.primeServerInfo(struct('version', 'v1', ...
        'capabilities', {{'verification', 'schedule', 'schedule_explore'}}));
    asComputed = opensysml.Model(unitless, 'offline-hash', {}, {}, {}, '', {});
    named = {'unitSystem', 'us-customary'};
    refusedCalls = { ...
        @() asComputed.evaluate('1 + 1', named{:}), ...
        @() asComputed.calc('U::Total', named{:}), ...
        @() asComputed.executeAction('U::Sum', named{:}), ...
        @() asComputed.exploreAction('U::Sum', named{:}), ...
        @() asComputed.runAnalysis('U::Reach', named{:}), ...
        @() asComputed.exploreAnalysis('U::Reach', named{:})};
    for i = 1:numel(refusedCalls)
        expect_error(refusedCalls{i}, 'opensysml:missingCapability');
        err = opensysml.lastError();
        assert_equal(err.details.capability, 'unit_system', sprintf('unit system capability gate %d', i));
    end
    expect_error(@() asComputed.calc('U::Total', 'unitSystem', 1), 'opensysml:argument');
    assert_equal(caps.importDiagramStructure, 'import_diagram_structure', 'diagram structure capability');
    layoutOnly = opensysml.external('127.0.0.1:1');
    layoutOnly.primeServerInfo(struct('version', 'v1', 'capabilities', {{'import_diagram'}}));
    drawnOn = opensysml.Model(layoutOnly, 'offline-hash', {}, {}, {}, '', {});
    expect_error(@() drawnOn.importDiagram('<mxfile/>', 'structure', true), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'import_diagram_structure', 'diagram structure capability gate');
    assert_equal(caps.symbolLookupKind, 'symbol_lookup_kind', 'lookup kind capability');
    asked = struct('symbolId', 'P::@2');
    assert_equal(isfield(opensysml.internal.lookupKind(conn, asked, 'element_id'), 'lookup'), false, ...
        'a service without symbol_lookup_kind is asked in the legacy form');
    stating = opensysml.external('127.0.0.1:1');
    stating.primeServerInfo(struct('version', 'v1', 'capabilities', {{'symbol_lookup_kind'}}));
    stated = opensysml.internal.lookupKind(stating, asked, 'element_id');
    assert_equal(stated.lookup, 'LOOKUP_KIND_ELEMENT_ID', 'element id kind');
    stated = opensysml.internal.lookupKind(stating, asked, 'qualified_name');
    assert_equal(stated.lookup, 'LOOKUP_KIND_QUALIFIED_NAME', 'qualified name kind');
    assert_equal(isfield(opensysml.internal.lookupKind(stating, asked, 'either'), 'lookup'), false, ...
        'either states no kind');
    expect_error(@() opensysml.internal.lookupKind(stating, asked, 'nonsense'), 'opensysml:argument');
    converting = opensysml.external('127.0.0.1:1');
    converting.primeServerInfo(struct('version', 'v1', ...
        'capabilities', {{'convert', 'parse_sources'}}));
    compactOptions = {{'compact', true}, {'omitDerived', true}, {'keepDerived', {'owner'}}};
    for i = 1:numel(compactOptions)
        pair = compactOptions{i};
        expect_error(@() opensysml.convert(converting, 'api-json', 'content', 'package P;', ...
            'fromFormat', 'sysml', pair{1}, pair{2}), 'opensysml:missingCapability');
        err = opensysml.lastError();
        assert_equal(err.details.capability, 'convert_compact', ...
            sprintf('%s needs convert_compact', pair{1}));
    end
    expect_error(@() opensysml.convert(converting, 'api-json', 'content', 'package P;', ...
        'fromFormat', 'sysml', 'includeCheckDiagnostics', true), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'convert_check_diagnostics', ...
        'includeCheckDiagnostics needs convert_check_diagnostics');
    expect_error(@() opensysml.parseSources(converting, {{'a.sysml', 'package A;'}}, ...
        'baseModelHash', 'base'), 'opensysml:missingCapability');
    err = opensysml.lastError();
    assert_equal(err.details.capability, 'parse_sources_affected', ...
        'baseModelHash needs parse_sources_affected');
    stated = {false, true};
    for i = 1:numel(stated)
        expect_error(@() opensysml.parseSources(converting, {{'a.sysml', 'package A;'}}, ...
            'keep', stated{i}), 'opensysml:missingCapability');
        err = opensysml.lastError();
        assert_equal(err.details.capability, 'parse_sources_keep', ...
            'a stated keep needs parse_sources_keep');
    end

    expect_error(@() opensysml.internal.connectError('invalid_argument', ...
        'bad request', 400, 'ParseSources', conn, {}, struct()), ...
        'opensysml:connect:invalidRequest');
    err = opensysml.lastError();
    assert_equal(err.details.code, 'invalid_argument', 'Connect code');
    assert_equal(err.details.httpStatus, 400, 'Connect status');

    expect_error(@() opensysml.internal.connectError('not_found', ...
        'symbol not found: Missing::Symbol', 404, 'GetSymbol', conn, {}, struct()), ...
        'opensysml:connect:symbolNotFound');
    expect_error(@() opensysml.internal.connectError('unauthenticated', ...
        'no bearer token', 401, 'ParseSources', conn, {}, struct()), ...
        'opensysml:connect:unauthenticated');
    err = opensysml.lastError();
    assert_equal(err.details.code, 'unauthenticated', 'Connect unauthenticated code');
    assert_equal(err.details.httpStatus, 401, 'Connect unauthenticated status');

    answer = struct('error', 'model execution failed', ...
        'diagnostics', struct('severity', 'error', 'message', 'bad expression'));
    expect_error(@() opensysml.internal.checkError(answer, 'Evaluate'), ...
        'opensysml:diagnostics:execution');
    err = opensysml.lastError();
    assert_equal(numel(err.diagnostics), 1, 'diagnostics side channel');

    traceEvent = opensysml.internal.decodeDocumentValue(struct('event', ...
        struct('kind', 'entry', 'time', struct('realValue', 1.5), ...
        'state', 'active', 'text', 'enter: active')));
    details = struct('trace', {{traceEvent}}, 'traceDropped', 2);
    expect_error(@() opensysml.internal.checkError( ...
        struct('error', 'state machine failed'), 'ExecuteState', details), ...
        'opensysml:diagnostics:execution');
    err = opensysml.lastError();
    assert_equal(err.details.trace{1}.kind, 'entry', 'failed state trace');
    assert_equal(err.details.trace{1}.state, 'active', 'failed state trace state');
    assert_equal(err.details.traceDropped, 2, 'failed state trace dropped count');

    old = opensysml.external('old.invalid:1');
    old.primeServerInfo(struct('answered', false));
    assert_equal(old.hasCapability('query'), false, 'old server has no capabilities');
    assert_equal(~isempty(strfind(old.describe(), 'too old to answer GetServerInfo')), ...
        true, 'old server description');

    mismatch = opensysml.external('mismatch.invalid:1');
    mismatch.primeServerInfo(struct('version', 'v1', 'capabilities', {{'query'}}));
    mismatch.expectedVersion = 'v2';
    expect_error(@() mismatch.primeServerInfo( ...
        struct('version', 'v1', 'capabilities', {{'query'}})), ...
        'opensysml:staleService');
    err = opensysml.lastError();
    assert_equal(isfield(err.details, 'service'), true, ...
        'stale service details');

    fprintf('errors and capabilities ok\n');
end

function expect_error(fn, identifier)
    try
        fn();
    catch e
        if strcmp(e.identifier, identifier), return; end
        error('assert:error', 'got %s, want %s', e.identifier, identifier);
    end
    error('assert:error', 'expected %s', identifier);
end
