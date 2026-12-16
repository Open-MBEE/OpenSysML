namespace OpenMBEE.OpenSysML;

/// <summary>What inline content is written in: a notation, or a graph of the model, which the service reads as its notation.</summary>
public enum SourceLanguage
{
    /// <summary>SysML v2 textual notation, sent as <c>sysml</c>.</summary>
    SysML,

    /// <summary>KerML textual notation, sent as <c>kerml</c>.</summary>
    KerML,

    /// <summary>
    /// The Systems Modeling API's JSON element form, a graph of the model, sent as <c>api-json</c>.
    /// Needs the <see cref="Capabilities.ParseGraphFormats"/> capability.
    /// </summary>
    ApiJson,

    /// <summary>
    /// RDF Turtle, a graph of the model, sent as <c>ttl</c>. Needs the
    /// <see cref="Capabilities.ParseGraphFormats"/> capability.
    /// </summary>
    Turtle,
}
