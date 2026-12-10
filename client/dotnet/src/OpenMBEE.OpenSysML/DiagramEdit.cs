using System;

namespace OpenMBEE.OpenSysML;

/// <summary>One edit a draw.io import makes of the model.</summary>
public sealed record DiagramEdit
{
    /// <summary>Creates an edit.</summary>
    /// <param name="kind">What the edit sets.</param>
    /// <param name="target">The element or the connection the edit is about; empty for the page.</param>
    /// <param name="newName">The name a rename gives; null otherwise.</param>
    /// <param name="label">The label of the cell the edit was read from; null when it has none.</param>
    /// <param name="cell">The id of the draw.io cell the edit was read from.</param>
    /// <exception cref="ArgumentNullException"><paramref name="kind"/>, <paramref name="target"/> or <paramref name="cell"/> is null.</exception>
    /// <exception cref="ArgumentException"><paramref name="kind"/> is empty, or <paramref name="newName"/> or <paramref name="label"/> is empty rather than null.</exception>
    public DiagramEdit(string kind, string target, string? newName, string? label, string cell)
    {
        ArgumentException.ThrowIfNullOrEmpty(kind);
        ArgumentNullException.ThrowIfNull(target);
        ArgumentNullException.ThrowIfNull(cell);
        if (newName is { Length: 0 })
        {
            throw new ArgumentException("A new name is not empty; null answers none.", nameof(newName));
        }

        if (label is { Length: 0 })
        {
            throw new ArgumentException("A label is not empty; null answers none.", nameof(label));
        }

        Kind = kind;
        Target = target;
        NewName = newName;
        Label = label;
        Cell = cell;
    }

    /// <summary>What the edit sets: <c>Layout</c>, <c>Route</c>, <c>Style</c>, <c>Canvas</c>, <c>Note</c>, <c>Picture</c> or <c>Rename</c>; with <see cref="DiagramImportOptions.Structure"/> also what the file authors: <c>add</c>, <c>connect</c> or <c>delete</c>.</summary>
    public string Kind { get; }

    /// <summary>The element the edit is about, by qualified name, or the connection, by its ends; empty for the page.</summary>
    public string Target { get; }

    /// <summary>The name a <c>Rename</c> gives the element; null for every other kind.</summary>
    public string? NewName { get; }

    /// <summary>The label of the cell the edit was read from, which names an element no qualified name reaches; null when it has none.</summary>
    public string? Label { get; }

    /// <summary>The id of the draw.io cell the edit was read from.</summary>
    public string Cell { get; }
}
