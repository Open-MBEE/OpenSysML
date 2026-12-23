using System;

namespace OpenMBEE.OpenSysML;

/// <summary>A source replacement in a diagnostic quick fix.</summary>
public sealed record DiagnosticEdit
{
    /// <summary>Creates an edit.</summary>
    /// <param name="span">The range to replace, if supplied.</param>
    /// <param name="newText">The replacement text.</param>
    /// <exception cref="ArgumentNullException"><paramref name="newText"/> is null.</exception>
    internal DiagnosticEdit(SourceSpan? span, string newText)
    {
        ArgumentNullException.ThrowIfNull(newText);
        Span = span;
        NewText = newText;
    }

    /// <summary>The range to replace; a zero-length range is an insertion, and null means no range was supplied.</summary>
    public SourceSpan? Span { get; }

    /// <summary>The replacement text.</summary>
    public string NewText { get; }
}
