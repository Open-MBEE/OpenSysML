namespace OpenMBEE.OpenSysML;

/// <summary>
/// How <see cref="Model.ImportDiagramAsync"/> imports a draw.io file: which page, where the annotations go, whether
/// the model is changed, and whether the documents of a model of several are accepted.
/// </summary>
public sealed class DiagramImportOptions
{
    /// <summary>The file's only page, written into the view's body, the model changed, its documents accepted.</summary>
    public static DiagramImportOptions Default { get; } = new();

    /// <summary>
    /// The page to import, by the qualified name of the view it was drawn from (<c>sysml -view</c>); null for the
    /// file's only page. Empty is refused before sending.
    /// </summary>
    public string? View { get; init; }

    /// <summary>
    /// Whether each annotation is written beside the element it is about (<c>sysml -import-inline</c>) rather than in
    /// the view's body.
    /// </summary>
    public bool Inline { get; init; }

    /// <summary>
    /// Whether the import only reports its edits and the notation they amount to (<c>sysml -import-dry-run</c>),
    /// changing nothing: the answer then has no model.
    /// </summary>
    public bool DryRun { get; init; }

    /// <summary>
    /// Whether the edited documents of a model of several are accepted. True by default, since this client reads them;
    /// false asks the service to refuse a model of several documents with <see cref="StatusCode.FailedPrecondition"/>.
    /// </summary>
    public bool AcceptDocuments { get; init; } = true;

    /// <summary>
    /// Whether the file authors the model as well (<c>sysml -import-structure</c>): a shape or line drawn in draw.io is
    /// declared and an element whose cells were deleted is deleted, where the default reports them and leaves the model
    /// alone. Needs <see cref="Capabilities.ImportDiagramStructure"/>.
    /// </summary>
    public bool Structure { get; init; }
}
