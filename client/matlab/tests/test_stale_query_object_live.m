function test_stale_query_object_live()
%TEST_STALE_QUERY_OBJECT_LIVE An object a query answered is refused once its model was reloaded.

    if isempty(getenv('OPENSYSML_SERVICE'))
        fprintf('stale query object: skipped (OPENSYSML_SERVICE unset)\n');
        return;
    end
    conn = opensysml.connect();
    here = fileparts(mfilename('fullpath'));
    source = fileread(fullfile(here, '..', '..', '..', 'tests', 'grpc', 'testdata', ...
        'conformance', 'document_query_object_by_path.sysml'));
    [~, tag] = fileparts(tempname);
    source = sprintf('%s\n// %s\n', source, tag);
    model = opensysml.parseSource(conn, source);
    car = model.instantiate('Garage::car');
    answered = model.runDocumentQuery('Garage::Drive', ...
        'bindings', struct('root', opensysml.objectRef('path', 'car')));
    kept = answered.rows{1}.object;
    assert(kept.generation ~= 0, 'a query answers the held population generation');
    assert(kept.generation == car.generation, 'the answered object is in the car''s population');

    % Parse other models until the service's bounded cache evicts this one.
    evicted = false;
    for batch = 1:8
        for i = 1:128
            opensysml.parseSource(conn, sprintf('package Filler_%s_%d_%d;', tag, batch, i));
        end
        try
            model.getInstance(car.id);
        catch e
            evicted = strcmp(e.identifier, 'opensysml:connect:modelNotFound');
            if ~evicted, rethrow(e); end
            break;
        end
    end
    assert(evicted, 'the service evicted the model');

    model = opensysml.parseSource(conn, source);
    model.instantiate('Garage::spare');
    assert_error(@() model.runDocumentQuery('Garage::Drive', 'bindings', struct('root', kept)), ...
        'opensysml:connect:staleInstance', 'stale query object binding');
    assert_error(@() model.getInstance(kept), 'opensysml:connect:staleInstance', 'stale query object fetch');
end
