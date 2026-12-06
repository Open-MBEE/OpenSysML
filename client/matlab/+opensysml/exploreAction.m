function result = exploreAction(model, actionId, varargin)
%EXPLOREACTION Explore every outcome admitted for an action.
%   Options: inputs, schedule, performer and unitSystem ('si' or 'us-customary'),
%   which reports computed quantities in that unit system.

    options = opensysml.internal.nameValueOptions(struct( ...
        'inputs', struct(), 'schedule', 'explore', 'performer', '', 'unitSystem', ''), ...
        varargin, 'exploreAction');
    schedule = char(options.schedule);
    requireExploreSchedule(schedule);
    capabilities = opensysml.internal.runCapabilities(model.connection, schedule, options.performer);
    request = struct('modelHash', model.hash, 'actionSymbolId', char(actionId), ...
        'inputs', encodeInputs(options.inputs, model.connection), 'schedule', schedule);
    if ~isempty(options.performer), request.performerSymbolId = char(options.performer); end
    [request, capabilities] = opensysml.internal.unitSystem(model.connection, request, ...
        capabilities, options.unitSystem);
    raw = opensysml.internal.checkError(opensysml.call(model.connection, ...
        'ExecuteAction', request, capabilities), 'ExecuteAction');
    result = opensysml.internal.decodeExplorationResponse(raw, model.connection);
end

function requireExploreSchedule(schedule)
    if ~(strcmp(schedule, 'explore') || strncmp(schedule, 'explore:', 8))
        opensysml.internal.raise('opensysml:argument', ...
            sprintf('schedule ''%s'' answers one run''s result, not every outcome: spell it ''explore'' or ''explore:runs=<n>,depth=<d>''', ...
            schedule));
    end
end

function encoded = encodeInputs(inputs, conn)
    encoded = opensysml.internal.encodeNamedArguments(inputs, conn, 'exploreAction inputs');
end
