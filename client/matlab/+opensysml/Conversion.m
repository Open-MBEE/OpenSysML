classdef Conversion
%CONVERSION A model converted to another representation.

    properties
        content = ''
        fromFormat = ''
        toFormat = ''
        diagnostics = {}
        experimental = false
        experimentalNotice = ''
        libraryReferences = {}
    end

    methods
        function obj = Conversion(content, fromFormat, toFormat, diagnostics, experimentalNotice, libraryReferences, stability, marked)
            if nargin < 1, content = ''; end
            if nargin < 2, fromFormat = ''; end
            if nargin < 3, toFormat = ''; end
            if nargin < 4, diagnostics = {}; end
            if nargin < 5, experimentalNotice = ''; end
            if nargin < 6, libraryReferences = {}; end
            if nargin < 7, stability = ''; end
            if nargin < 8, marked = false; end
            obj.content = content;
            obj.fromFormat = fromFormat;
            obj.toFormat = toFormat;
            obj.diagnostics = diagnostics;
            % The service's stated status decides; one too old to state it, or stating one
            % this client does not know, is believed on its older mark and then the formats.
            if strcmp(stability, 'STABILITY_STATUS_STABLE')
                obj.experimental = false;
            elseif strcmp(stability, 'STABILITY_STATUS_EXPERIMENTAL')
                obj.experimental = true;
            else
                obj.experimental = isequal(marked, true) || opensysml.isExperimental(fromFormat, toFormat);
            end
            obj.experimentalNotice = experimentalNotice;
            obj.libraryReferences = libraryReferences;
            if obj.experimental
                if isempty(obj.experimentalNotice)
                    dash = opensysml.internal.unicodeChar(8212);
                    section = opensysml.internal.unicodeChar(167);
                    obj.experimentalNotice = ['RDF conversion ' dash ' Turtle and the API''s JSON element form alike ' dash ' is ' ...
                        'experimental: the mapping covers model structure and the behavior its bodies state, ' ...
                        'refuses what it cannot write back, and its vocabulary may change without a ' ...
                        'compatibility path; see docs/reference/rdf-mapping.md ' section ' Status'];
                end
                warning('opensysml:experimental', '%s', obj.experimentalNotice);
            end
        end

        function text = char(obj)
            text = obj.content;
        end

        function n = length(obj)
            n = length(obj.content);
        end

        function path = write(obj, path)
            fid = fopen(path, 'wb');
            if fid < 0
                opensysml.internal.raise('opensysml:argument', ...
                    sprintf('cannot open %s for writing', path));
            end
            cleanup = onCleanup(@() fclose(fid));
            bytes = unicode2native(obj.content, 'UTF-8');
            fwrite(fid, uint8(bytes), 'uint8');
            clear cleanup;
        end
    end
end
