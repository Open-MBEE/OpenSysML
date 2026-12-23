using System;
using System.Collections.Generic;

namespace OpenMBEE.OpenSysML;

/// <summary>One suggested way to resolve a diagnostic.</summary>
public sealed record DiagnosticFix
{
    /// <summary>Creates a fix.</summary>
    /// <param name="title">The human-readable description.</param>
    /// <param name="preferred">Whether the service recommends this fix.</param>
    /// <param name="edits">The edits to apply together.</param>
    /// <exception cref="ArgumentNullException"><paramref name="title"/> or <paramref name="edits"/> is null.</exception>
    /// <exception cref="ArgumentException">An entry of <paramref name="edits"/> is null.</exception>
    internal DiagnosticFix(string title, bool preferred, IEnumerable<DiagnosticEdit> edits)
    {
        ArgumentNullException.ThrowIfNull(title);
        Title = title;
        Preferred = preferred;
        Edits = new ValueList<DiagnosticEdit>(edits);
    }

    /// <summary>The human-readable description of the fix.</summary>
    public string Title { get; }

    /// <summary>Whether the service recommends this fix.</summary>
    public bool Preferred { get; }

    /// <summary>The edits to apply together.</summary>
    public ValueList<DiagnosticEdit> Edits { get; }
}
