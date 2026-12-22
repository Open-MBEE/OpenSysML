using System;

namespace OpenMBEE.OpenSysML;

/// <summary>One attribute a <c>QVTSView::QueryResult</c> view binds, as <see cref="RenderedView.Header"/> lists them.</summary>
public sealed record ViewHeaderField
{
    /// <summary>Creates a header field.</summary>
    /// <param name="name">The attribute's name: <c>query</c>, <c>source</c>, <c>outcome</c> or <c>provenance</c>.</param>
    /// <param name="value">Its value, as the view binds it.</param>
    /// <exception cref="ArgumentNullException">An argument is null.</exception>
    public ViewHeaderField(string name, string value)
    {
        ArgumentNullException.ThrowIfNull(name);
        ArgumentNullException.ThrowIfNull(value);
        Name = name;
        Value = value;
    }

    /// <summary>The attribute's name.</summary>
    public string Name { get; }

    /// <summary>Its value.</summary>
    public string Value { get; }
}
