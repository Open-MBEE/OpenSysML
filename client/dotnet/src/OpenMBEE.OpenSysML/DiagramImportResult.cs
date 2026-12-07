using System;
using System.Collections.Generic;

namespace OpenMBEE.OpenSysML;

/// <summary>
/// What <see cref="Model.ImportDiagramAsync"/> did: the edits a draw.io file made, what the file left alone, the
/// notation the edits went into, and the <see cref="Model"/> they made, which the service holds under a hash of its
/// own. The model imported into is left as it was; nothing is written to disk.
/// </summary>
public sealed record DiagramImportResult
{
    /// <summary>Creates a result, copying its collections.</summary>
    /// <exception cref="ArgumentNullException">A collection or <paramref name="view"/> is null.</exception>
    /// <exception cref="ArgumentException">A collection holds a null, or <paramref name="view"/> or <paramref name="content"/> is empty.</exception>
    internal DiagramImportResult(
        string view,
        IEnumerable<DiagramEdit> edits,
        IEnumerable<string> unmatched,
        IEnumerable<string> unknown,
        IEnumerable<string> deleted,
        IEnumerable<string> notices,
        string? content,
        IEnumerable<EditedDocument> documents,
        Model? model)
    {
        ArgumentException.ThrowIfNullOrEmpty(view);
        if (content is { Length: 0 })
        {
            throw new ArgumentException("Edited notation is not empty; null answers none.", nameof(content));
        }

        View = view;
        Edits = new ValueList<DiagramEdit>(edits);
        Unmatched = new ValueList<string>(unmatched);
        Unknown = new ValueList<string>(unknown);
        Deleted = new ValueList<string>(deleted);
        Notices = new ValueList<string>(notices);
        Content = content;
        Documents = new ValueList<EditedDocument>(documents);
        Model = model;
    }

    /// <summary>The qualified name of the view imported.</summary>
    public string View { get; }

    /// <summary>The edits, in the order they are written; empty when the file is the view as the model draws it.</summary>
    public ValueList<DiagramEdit> Edits { get; }

    /// <summary>The elements the view draws that the file's cells no longer name.</summary>
    public ValueList<string> Unmatched { get; }

    /// <summary>The ids of the cells that name nothing the view draws; the import leaves them out.</summary>
    public ValueList<string> Unknown { get; }

    /// <summary>The elements whose cells the file no longer holds. The import never deletes them from the model.</summary>
    public ValueList<string> Deleted { get; }

    /// <summary>What the import declined and why, such as a rename the model refused; the other edits are still made.</summary>
    public ValueList<string> Notices { get; }

    /// <summary>
    /// The edited notation of a single-document model, also answered by a dry run; null when the import made no edit
    /// and for a model of several documents, whose edited notation is in <see cref="Documents"/> alone.
    /// </summary>
    public string? Content { get; }

    /// <summary>The edited notation of every document the import changed, named as the parse named it.</summary>
    public ValueList<EditedDocument> Documents { get; }

    /// <summary>
    /// The imported model, which the service parsed and holds under its own hash: a new handle borrowing the connection
    /// the import was made over. An import that made no edit answers the model imported into, under its hash. Null on
    /// a dry run, which made no model.
    /// </summary>
    public Model? Model { get; }

    /// <summary>Whether the import only reported its edits: <see cref="Model"/> is then null.</summary>
    public bool IsDryRun => Model is null;
}
