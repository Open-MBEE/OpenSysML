namespace OpenMBEE.OpenSysML;

/// <summary>How <see cref="Connection.ParseSourcesAsync"/> parses several documents as one model.</summary>
public sealed class SourcesOptions
{
    /// <summary>The service's defaults.</summary>
    public static SourcesOptions Default { get; } = new();

    /// <summary>
    /// Whether to judge every document as conforming SysML v2, as <see cref="ParseOptions.StrictConformance"/>
    /// does. Needs the <see cref="Capabilities.StrictConformance"/> capability.
    /// </summary>
    public bool StrictConformance { get; init; }

    /// <summary>
    /// The <see cref="Model.Hash"/> of a model of these documents whose results the caller holds,
    /// typically the previous parse's, or null. The answer's <see cref="Model.Affected"/> then names
    /// the documents whose results may differ from that model's. Needs the
    /// <see cref="Capabilities.ParseSourcesAffected"/> capability; an empty hash is refused.
    /// </summary>
    public string? BaseModelHash { get; init; }

    /// <summary>
    /// Whether the service keeps the model; null, the default, sends nothing and the model is kept. False answers a
    /// transient parse without evicting or promoting a cached model: the returned <see cref="Model"/> carries the
    /// answer, but the service does not hold it unless another parse kept the same documents, so a later call on it
    /// may raise <see cref="ModelNotFoundException"/>. Stating it either way needs the
    /// <see cref="Capabilities.ParseSourcesKeep"/> capability, since a service without it would keep the model.
    /// </summary>
    public bool? Keep { get; init; }
}
