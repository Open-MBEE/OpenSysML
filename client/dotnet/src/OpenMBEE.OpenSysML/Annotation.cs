using System;

namespace OpenMBEE.OpenSysML;

/// <summary>One comment, documentation or textual representation an element owns about itself, as its declaration writes it.</summary>
public sealed record Annotation
{
    internal Annotation(string id, string body, string locale, string language)
    {
        ArgumentNullException.ThrowIfNull(id);
        ArgumentNullException.ThrowIfNull(body);
        ArgumentNullException.ThrowIfNull(locale);
        ArgumentNullException.ThrowIfNull(language);
        Id = id;
        Body = body;
        Locale = locale;
        Language = language;
    }

    /// <summary>The annotating element's id, read with <see cref="Lookup.ElementId"/>.</summary>
    public string Id { get; }

    /// <summary>The body text.</summary>
    public string Body { get; }

    /// <summary>The locale of a comment or documentation; empty when none is written.</summary>
    public string Locale { get; }

    /// <summary>The language of a textual representation; empty for a comment or documentation.</summary>
    public string Language { get; }
}
