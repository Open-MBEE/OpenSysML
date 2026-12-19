function [request, capabilities] = unitSystem(conn, request, capabilities, value)
%UNITSYSTEM Name the unit system a computing request reports in (sysml -unit-system).
%   A service that would ignore the field and answer in the default units is refused first.

    if ~(ischar(value) || (isstring(value) && isscalar(value)))
        opensysml.internal.raise('opensysml:argument', 'unitSystem is ''si'' or ''us-customary''');
    end
    value = char(value);
    if isempty(value), return; end
    conn.require('unit_system');
    request.unitSystem = value;
    capabilities{end + 1} = 'unit_system';
end
