function checkLanguage(language)
%CHECKLANGUAGE Refuse a language inline content cannot be declared in.

    if ~ischar(language) || ~any(strcmp(language, {'sysml', 'kerml', 'api-json', 'ttl'}))
        opensysml.internal.raise('opensysml:argument', ...
            'language must be ''sysml'', ''kerml'', ''api-json'' or ''ttl''');
    end
end
